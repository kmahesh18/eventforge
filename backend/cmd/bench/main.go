package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"math"
	"os"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/kmahesh18/eventforge/backend/internal/config"
	"github.com/kmahesh18/eventforge/backend/internal/database"
	"github.com/kmahesh18/eventforge/backend/internal/handlers"
	"github.com/kmahesh18/eventforge/backend/internal/jobs"
	"github.com/kmahesh18/eventforge/backend/internal/queue"
	"github.com/kmahesh18/eventforge/backend/internal/storage"
	"github.com/kmahesh18/eventforge/backend/internal/worker"
)

func generateFixturePNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x * 255) / w),
				G: uint8((y * 255) / h),
				B: 120,
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Ceil((p/100.0)*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

func main() {
	workersCount := flag.Int("workers", 1, "number of worker instances")
	concurrency := flag.Int("concurrency", 2, "concurrency per worker")
	jobCount := flag.Int("jobs", 100, "total measured jobs to submit")
	warmupCount := flag.Int("warmup", 10, "warm-up jobs before measurement")
	jobType := flag.String("type", handlers.JobTypeImageResize, "job type (image.resize, image.convert, image.compress, file.checksum)")
	flag.Parse()

	cfg := config.Load()
	cfg.RabbitQueueName = fmt.Sprintf("eventforge.bench.%s", uuid.New().String()[:8])
	cfg.RabbitExchangeName = fmt.Sprintf("eventforge.bench.ex.%s", uuid.New().String()[:8])
	tmpDir, err := os.MkdirTemp("", "eventforge-bench-*")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(tmpDir)
	cfg.StorageDir = tmpDir

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	pool, err := database.Connect(ctx, cfg.DatabaseURL, logger)
	if err != nil {
		fmt.Fprintf(os.Stderr, "connect postgres: %v\n", err)
		os.Exit(1)
	}
	defer pool.Close()

	store, err := storage.NewLocalStore(cfg.StorageDir)
	if err != nil {
		panic(err)
	}
	reg, err := handlers.NewDefaultRegistry(handlers.Limits{MaxImagePixels: 40_000_000, MaxImageDimension: 10000})
	if err != nil {
		panic(err)
	}
	svc := jobs.NewService(pool, store, reg, 1, logger)

	// Upload controlled 1024x768 PNG fixture once
	fixture := generateFixturePNG(1024, 768)
	art, err := svc.UploadArtifact(ctx, "bench-fixture-1024x768.png", "image/png", "input", bytes.NewReader(fixture), cfg.MaxUploadBytes)
	if err != nil {
		panic(err)
	}

	topo := queue.Topology{
		Exchange:   cfg.RabbitExchangeName,
		Queue:      cfg.RabbitQueueName,
		RoutingKey: queue.RoutingKeyDispatchNormal,
	}
	pub := queue.NewRabbitPublisher(cfg.RabbitMQURL, topo, logger)
	defer pub.Close()

	relayCtx, stopRelay := context.WithCancel(ctx)
	relay := worker.NewOutboxPublisher(pool, pub, 25*time.Millisecond, 100, logger)
	go func() { _ = relay.Run(relayCtx) }()

	workersCtx, stopWorkers := context.WithCancel(ctx)
	var workersWG sync.WaitGroup
	for i := 0; i < *workersCount; i++ {
		wID := fmt.Sprintf("bench-w%d-%s", i+1, uuid.New().String()[:6])
		consumer := queue.NewRabbitConsumer(cfg.RabbitMQURL, topo, wID, *concurrency, logger)
		w := worker.NewWorker(worker.Config{
			WorkerID:          wID,
			Concurrency:       *concurrency,
			LeaseDuration:     60 * time.Second,
			HeartbeatInterval: 10 * time.Second,
			ReaperInterval:    30 * time.Second,
			MaxUploadBytes:    cfg.MaxUploadBytes,
			RetentionHours:    1,
		}, pool, consumer, store, reg, logger)
		workersWG.Add(1)
		go func(c *queue.RabbitConsumer, wk *worker.Worker) {
			defer workersWG.Done()
			defer c.Close()
			_ = wk.Run(workersCtx)
		}(consumer, w)
	}

	time.Sleep(400 * time.Millisecond)

	var payload json.RawMessage
	switch *jobType {
	case handlers.JobTypeImageConvert:
		payload = json.RawMessage(`{"target_format":"jpeg","quality":85}`)
	case handlers.JobTypeImageCompress:
		payload = json.RawMessage(`{"quality":65}`)
	case handlers.JobTypeFileChecksum:
		payload = json.RawMessage(`{"algorithm":"sha256"}`)
	default:
		payload = json.RawMessage(`{"width":512,"preserve_aspect_ratio":true}`)
	}

	artID := art.ID

	// Warm-up phase (excluded from measured statistics)
	if *warmupCount > 0 {
		warmIDs := make(map[uuid.UUID]struct{}, *warmupCount)
		for i := 0; i < *warmupCount; i++ {
			if j, _, err := svc.CreateJob(ctx, jobs.CreateJobInput{Type: *jobType, InputArtifactID: &artID, Payload: payload}); err == nil {
				warmIDs[j.ID] = struct{}{}
			}
		}
		for len(warmIDs) > 0 && ctx.Err() == nil {
			for id := range warmIDs {
				if j, err := svc.GetJob(ctx, id); err == nil && jobs.Status(j.Status).IsTerminal() {
					delete(warmIDs, id)
				}
			}
			time.Sleep(30 * time.Millisecond)
		}
	}

	// Phase A: Submit measured jobs
	jobIDs := make([]uuid.UUID, *jobCount)
	submitLatMs := make([]float64, *jobCount)
	var submitFailures atomic.Int64

	startAll := time.Now()
	for i := 0; i < *jobCount; i++ {
		t0 := time.Now()
		j, _, err := svc.CreateJob(ctx, jobs.CreateJobInput{
			Type:            *jobType,
			InputArtifactID: &artID,
			Payload:         payload,
		})
		submitLatMs[i] = float64(time.Since(t0).Microseconds()) / 1000.0
		if err != nil {
			submitFailures.Add(1)
			continue
		}
		jobIDs[i] = j.ID
	}
	submitDuration := time.Since(startAll)

	// Phase B: Wait for all jobs to reach a terminal state.
	var succeeded, failed int
	queueWaitMs := make([]float64, 0, *jobCount)
	execMs := make([]float64, 0, *jobCount)
	e2eMs := make([]float64, 0, *jobCount)

	pendingSet := make(map[uuid.UUID]struct{}, *jobCount)
	for _, id := range jobIDs {
		if id != uuid.Nil {
			pendingSet[id] = struct{}{}
		}
	}

	for len(pendingSet) > 0 && ctx.Err() == nil {
		for id := range pendingSet {
			j, err := svc.GetJob(ctx, id)
			if err != nil {
				continue
			}
			if jobs.Status(j.Status).IsTerminal() {
				delete(pendingSet, id)
				if j.Status == string(jobs.StatusSucceeded) {
					succeeded++
				} else {
					failed++
				}
				if j.QueueWaitMs != nil {
					queueWaitMs = append(queueWaitMs, float64(*j.QueueWaitMs))
				}
				if j.ExecutionMs != nil {
					execMs = append(execMs, float64(*j.ExecutionMs))
				}
				if j.CompletedAt != nil {
					e2eMs = append(e2eMs, float64(j.CompletedAt.Sub(j.CreatedAt).Milliseconds()))
				}
			}
		}
		if len(pendingSet) > 0 {
			time.Sleep(40 * time.Millisecond)
		}
	}
	totalDuration := time.Since(startAll)

	stopRelay()
	stopWorkers()
	workersWG.Wait()

	sort.Float64s(submitLatMs)
	sort.Float64s(queueWaitMs)
	sort.Float64s(execMs)
	sort.Float64s(e2eMs)

	var memStats runtime.MemStats
	runtime.ReadMemStats(&memStats)

	result := map[string]any{
		"workers":              *workersCount,
		"concurrency_per_work": *concurrency,
		"total_slots":          (*workersCount) * (*concurrency),
		"warmup_jobs":          *warmupCount,
		"job_type":             *jobType,
		"fixture_bytes":        len(fixture),
		"jobs_submitted":       *jobCount,
		"jobs_succeeded":       succeeded,
		"jobs_failed":          failed + int(submitFailures.Load()),
		"submit_duration_ms":   submitDuration.Milliseconds(),
		"accept_throughput_ps": math.Round((float64(*jobCount)/submitDuration.Seconds())*100) / 100,
		"total_duration_ms":    totalDuration.Milliseconds(),
		"complete_jobs_per_s":  math.Round((float64(succeeded)/totalDuration.Seconds())*100) / 100,
		"submit_p50_ms":        math.Round(percentile(submitLatMs, 50)*100) / 100,
		"submit_p95_ms":        math.Round(percentile(submitLatMs, 95)*100) / 100,
		"submit_p99_ms":        math.Round(percentile(submitLatMs, 99)*100) / 100,
		"queue_wait_p50_ms":    math.Round(percentile(queueWaitMs, 50)*100) / 100,
		"queue_wait_p95_ms":    math.Round(percentile(queueWaitMs, 95)*100) / 100,
		"queue_wait_p99_ms":    math.Round(percentile(queueWaitMs, 99)*100) / 100,
		"exec_p50_ms":          math.Round(percentile(execMs, 50)*100) / 100,
		"exec_p95_ms":          math.Round(percentile(execMs, 95)*100) / 100,
		"exec_p99_ms":          math.Round(percentile(execMs, 99)*100) / 100,
		"e2e_p50_ms":           math.Round(percentile(e2eMs, 50)*100) / 100,
		"e2e_p95_ms":           math.Round(percentile(e2eMs, 95)*100) / 100,
		"e2e_p99_ms":           math.Round(percentile(e2eMs, 99)*100) / 100,
		"go_heap_alloc_mb":     math.Round((float64(memStats.HeapAlloc)/(1024*1024))*100) / 100,
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(result)
}
