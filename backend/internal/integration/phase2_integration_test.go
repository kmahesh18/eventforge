package integration

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kmahesh18/eventforge/backend/internal/config"
	"github.com/kmahesh18/eventforge/backend/internal/database"
	"github.com/kmahesh18/eventforge/backend/internal/events"
	"github.com/kmahesh18/eventforge/backend/internal/handlers"
	"github.com/kmahesh18/eventforge/backend/internal/httpapi"
	"github.com/kmahesh18/eventforge/backend/internal/jobs"
	"github.com/kmahesh18/eventforge/backend/internal/queue"
	"github.com/kmahesh18/eventforge/backend/internal/retry"
	"github.com/kmahesh18/eventforge/backend/internal/storage"
	"github.com/kmahesh18/eventforge/backend/internal/worker"
)

// TestSSEConcurrentOutOfOrderCommitRegression proves that when Tx A allocates
// BIGSERIAL seq N and Tx B allocates seq N+1 and commits FIRST, the SSE stream
// delivers BOTH N+1 and N without dropping N.
func TestSSEConcurrentOutOfOrderCommitRegression(t *testing.T) {
	if os.Getenv("DATABASE_URL") == "" {
		t.Skip("DATABASE_URL not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	cfg := config.Load()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	pool, err := database.Connect(ctx, cfg.DatabaseURL, logger)
	if err != nil {
		cancel()
		t.Fatalf("connect postgres: %v", err)
	}
	defer pool.Close()
	defer cancel()

	store, _ := storage.NewLocalStore(t.TempDir())
	reg, _ := handlers.NewDefaultRegistry(handlers.Limits{})
	svc := jobs.NewService(pool, store, reg, 24, logger)
	hub := events.NewHub(pool, logger)
	go hub.Run(ctx)
	time.Sleep(150 * time.Millisecond)

	apiSrv := httpapi.NewServer(cfg, pool, svc, reg, hub, logger)
	ts := httptest.NewServer(apiSrv.Router())
	defer ts.Close()

	// Create a dummy job so foreign key on job_events is satisfied.
	jobID := uuid.New()
	_, err = pool.Exec(ctx, `INSERT INTO jobs (id, type, status) VALUES ($1, 'file.checksum', 'pending')`, jobID)
	if err != nil {
		t.Fatalf("insert job: %v", err)
	}

	// Open SSE stream filtered to this jobID.
	sseCtx, stopSSE := context.WithCancel(ctx)
	defer stopSSE()
	req, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, ts.URL+"/api/v1/events/stream?job_id="+jobID.String(), nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("open sse: %v", err)
	}
	defer resp.Body.Close()

	received := make(chan string, 10)
	go func() {
		scanner := bufio.NewScanner(resp.Body)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "event: ") {
				received <- strings.TrimPrefix(line, "event: ")
			}
		}
	}()
	// Verify Phase 3 initial stream.sync reconciliation event arrives on connect.
	select {
	case ev := <-received:
		if ev != "stream.sync" {
			t.Fatalf("expected initial stream.sync reconciliation event, got %s", ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for initial stream.sync event")
	}

	// Tx A allocates LOWER seq N first, but stays uncommitted!
	txA, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin txA: %v", err)
	}
	defer func() { _ = txA.Rollback(ctx) }()
	var seqA int64
	if err := txA.QueryRow(ctx,
		`INSERT INTO job_events (job_id, event_type, status, message) VALUES ($1, 'job.out_of_order_first', 'running', 'txA') RETURNING seq`,
		jobID,
	).Scan(&seqA); err != nil {
		t.Fatalf("insert txA: %v", err)
	}

	// Tx B allocates HIGHER seq N+1 and commits FIRST!
	txB, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin txB: %v", err)
	}
	defer func() { _ = txB.Rollback(ctx) }()
	var seqB int64
	if err := txB.QueryRow(ctx,
		`INSERT INTO job_events (job_id, event_type, status, message) VALUES ($1, 'job.out_of_order_second', 'running', 'txB') RETURNING seq`,
		jobID,
	).Scan(&seqB); err != nil {
		t.Fatalf("insert txB: %v", err)
	}
	if err := txB.Commit(ctx); err != nil {
		t.Fatalf("commit txB: %v", err)
	}

	if seqA >= seqB {
		t.Fatalf("expected seqA (%d) < seqB (%d)", seqA, seqB)
	}

	// Wait for SSE client to receive Tx B's higher seq first.
	select {
	case ev := <-received:
		if ev != "job.out_of_order_second" {
			t.Fatalf("expected job.out_of_order_second first, got %s", ev)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for txB SSE event")
	}

	// Now commit Tx A (lower seq A)! The SSE client MUST still receive it!
	if err := txA.Commit(ctx); err != nil {
		t.Fatalf("commit txA: %v", err)
	}

	select {
	case ev := <-received:
		if ev != "job.out_of_order_first" {
			t.Fatalf("expected job.out_of_order_first second, got %s", ev)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("REGRESSION: out-of-order lower BIGSERIAL seq was dropped by SSE stream!")
	}
}

func TestPhase2RetriesDeadLettersBatchesAndZipDownload(t *testing.T) {
	if os.Getenv("DATABASE_URL") == "" || os.Getenv("RABBITMQ_URL") == "" {
		t.Skip("DATABASE_URL and RABBITMQ_URL required")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	cfg := config.Load()
	cfg.RabbitQueueName = fmt.Sprintf("eventforge.p2test.%s", uuid.New().String()[:8])
	cfg.RabbitExchangeName = fmt.Sprintf("eventforge.p2test.ex.%s", uuid.New().String()[:8])
	cfg.StorageDir = t.TempDir()
	cfg.EnableFailureLab = true
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	pool, err := database.Connect(ctx, cfg.DatabaseURL, logger)
	if err != nil {
		cancel()
		t.Fatalf("connect postgres: %v", err)
	}
	defer pool.Close()
	defer cancel()

	if err := database.RunMigrations(ctx, cfg.DatabaseURL, "up"); err != nil {
		t.Fatalf("migrations: %v", err)
	}

	store, _ := storage.NewLocalStore(cfg.StorageDir)
	reg, _ := handlers.NewRegistryWithOptions(handlers.RegistryOptions{
		Limits:           handlers.Limits{MaxImagePixels: 40_000_000, MaxImageDimension: 10000},
		EnableFailureLab: true,
	})
	svc := jobs.NewService(pool, store, reg, 24, logger)
	hub := events.NewHub(pool, logger)
	go hub.Run(ctx)

	apiSrv := httpapi.NewServer(cfg, pool, svc, reg, hub, logger)
	ts := httptest.NewServer(apiSrv.Router())
	defer ts.Close()

	topo := queue.Topology{Exchange: cfg.RabbitExchangeName, Queue: cfg.RabbitQueueName}
	pub := queue.NewRabbitPublisher(cfg.RabbitMQURL, topo, logger)
	defer pub.Close()

	relay := worker.NewOutboxPublisher(pool, pub, 50*time.Millisecond, 50, logger)
	relay.SetRetryInterval(80 * time.Millisecond)
	relayCtx, stopRelay := context.WithCancel(ctx)
	defer stopRelay()
	go func() { _ = relay.Run(relayCtx) }()

	consumer := queue.NewRabbitConsumer(cfg.RabbitMQURL, topo, "p2-worker-1", 4, logger)
	defer consumer.Close()

	w := worker.NewWorker(worker.Config{
		WorkerID:          "p2-worker-" + uuid.New().String()[:6],
		Concurrency:       4,
		LeaseDuration:     30 * time.Second,
		HeartbeatInterval: 2 * time.Second,
		ReaperInterval:    2 * time.Second,
		MaxUploadBytes:    cfg.MaxUploadBytes,
		RetentionHours:    24,
	}, pool, consumer, store, reg, logger)
	workerCtx, stopWorker := context.WithCancel(ctx)
	defer stopWorker()
	go func() { _ = w.Run(workerCtx) }()

	waitForStatus := func(id uuid.UUID, want string) jobs.JobDTO {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			j, err := svc.GetJob(ctx, id)
			if err == nil && j.Status == want {
				return j
			}
			time.Sleep(80 * time.Millisecond)
		}
		j, _ := svc.GetJob(ctx, id)
		t.Fatalf("job %s stayed in status %q, wanted %q", id, j.Status, want)
		return j
	}

	// 1. Automatic retry with full jitter -> succeeds on 3rd attempt!
	fastPol := &retry.Policy{MaxAttempts: 5, InitialDelayMs: 60, MaxDelayMs: 200, BackoffMultiplier: 2.0}
	retryJob, _, err := svc.CreateJob(ctx, jobs.CreateJobInput{
		Type:        handlers.JobTypeDebugChaos,
		Payload:     json.RawMessage(`{"mode":"fail_first_n","fail_first_n":2}`),
		RetryPolicy: fastPol,
	})
	if err != nil {
		t.Fatalf("create retry job: %v", err)
	}
	doneRetry := waitForStatus(retryJob.ID, string(jobs.StatusSucceeded))
	if doneRetry.AttemptCount != 3 {
		t.Fatalf("expected attempt_count=3 after 2 transient failures, got %d", doneRetry.AttemptCount)
	}

	// 2. Permanent failure -> immediate dead_lettered (attempt_count == 1) + DLQ replay with lineage!
	permJob, _, err := svc.CreateJob(ctx, jobs.CreateJobInput{
		Type:        handlers.JobTypeDebugChaos,
		Payload:     json.RawMessage(`{"mode":"permanent_fail"}`),
		RetryPolicy: fastPol,
	})
	if err != nil {
		t.Fatalf("create permanent fail job: %v", err)
	}
	donePerm := waitForStatus(permJob.ID, string(jobs.StatusDeadLettered))
	if donePerm.AttemptCount != 1 {
		t.Fatalf("permanent failure should not retry; got attempts=%d", donePerm.AttemptCount)
	}

	dls, totalDL, err := svc.ListDeadLetters(ctx, jobs.ListDeadLettersFilter{JobType: handlers.JobTypeDebugChaos})
	if err != nil || totalDL == 0 {
		t.Fatalf("expected dead letter record, got total=%d err=%v", totalDL, err)
	}
	var targetDL uuid.UUID
	for _, d := range dls {
		if d.JobID == permJob.ID {
			targetDL = d.ID
			break
		}
	}
	if targetDL == uuid.Nil {
		t.Fatal("dead letter entry for permJob not found")
	}

	replayed, err := svc.ReplayDeadLetter(ctx, targetDL)
	if err != nil {
		t.Fatalf("ReplayDeadLetter: %v", err)
	}
	if replayed.ReplayedFromJobID == nil || *replayed.ReplayedFromJobID != permJob.ID {
		t.Fatalf("replay lineage mismatch: got %v, want %s", replayed.ReplayedFromJobID, permJob.ID)
	}

	// 3. Cooperative Execution Timeout (1s deadline, 1 max attempt -> dead_lettered with timeout class)
	toPol := &retry.Policy{MaxAttempts: 1, InitialDelayMs: 50, MaxDelayMs: 100, BackoffMultiplier: 2.0}
	toJob, _, err := svc.CreateJob(ctx, jobs.CreateJobInput{
		Type:           handlers.JobTypeDebugChaos,
		Payload:        json.RawMessage(`{"mode":"timeout_cooperative"}`),
		TimeoutSeconds: 1,
		RetryPolicy:    toPol,
	})
	if err != nil {
		t.Fatalf("create timeout job: %v", err)
	}
	doneTO := waitForStatus(toJob.ID, string(jobs.StatusDeadLettered))
	if doneTO.FailureClass == nil || *doneTO.FailureClass != string(retry.ClassTimeout) {
		t.Fatalf("expected failure_class=timeout, got %v", doneTO.FailureClass)
	}

	// 4. Batch Processing (3 PNGs resized in parallel -> verify progress & streaming ZIP download!)
	pngData := testPNG(200, 100)
	artIDs := make([]uuid.UUID, 3)
	for i := 0; i < 3; i++ {
		art, err := svc.UploadArtifact(ctx, "photo.png", "image/png", "input", bytes.NewReader(pngData), cfg.MaxUploadBytes)
		if err != nil {
			t.Fatalf("upload batch art %d: %v", i, err)
		}
		artIDs[i] = art.ID
	}

	batch, _, err := svc.CreateBatch(ctx, jobs.CreateBatchInput{
		Name:             "Test Resize Batch",
		Type:             handlers.JobTypeImageResize,
		Priority:         jobs.PriorityHigh,
		PrioritySet:      true,
		Payload:          json.RawMessage(`{"width":100,"preserve_aspect_ratio":true}`),
		InputArtifactIDs: artIDs,
	})
	if err != nil {
		t.Fatalf("CreateBatch: %v", err)
	}

	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		b, err := svc.GetBatch(ctx, batch.ID)
		if err == nil && b.Progress.Succeeded == 3 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	finalBatch, _ := svc.GetBatch(ctx, batch.ID)
	if finalBatch.Status != "completed" || finalBatch.Progress.Succeeded != 3 {
		t.Fatalf("batch did not complete: status=%s progress=%+v", finalBatch.Status, finalBatch.Progress)
	}

	// Download batch ZIP via HTTP and verify 3 unique collision-free entries!
	zipResp, err := http.Get(ts.URL + "/api/v1/batches/" + batch.ID.String() + "/download")
	if err != nil {
		t.Fatalf("download batch zip: %v", err)
	}
	zipBytes, _ := io.ReadAll(zipResp.Body)
	_ = zipResp.Body.Close()

	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("invalid batch zip: %v", err)
	}
	if len(zr.File) != 3 {
		t.Fatalf("expected 3 files in batch zip, got %d", len(zr.File))
	}
}
