package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"mime/multipart"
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
	"github.com/kmahesh18/eventforge/backend/internal/storage"
	"github.com/kmahesh18/eventforge/backend/internal/worker"
)

func testPNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 234, G: 87, B: 44, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func TestEndToEndLifecycleIdempotencyDuplicatesAndRecovery(t *testing.T) {
	if os.Getenv("DATABASE_URL") == "" || os.Getenv("RABBITMQ_URL") == "" {
		t.Skip("skipping integration test: DATABASE_URL and RABBITMQ_URL must be set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)

	cfg := config.Load()
	// Use isolated test queue so integration tests never collide with dev queue traffic.
	cfg.RabbitQueueName = fmt.Sprintf("eventforge.test.%s", uuid.New().String()[:8])
	cfg.RabbitExchangeName = fmt.Sprintf("eventforge.test.ex.%s", uuid.New().String()[:8])
	cfg.StorageDir = t.TempDir()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	pool, err := database.Connect(ctx, cfg.DatabaseURL, logger)
	if err != nil {
		cancel()
		t.Fatalf("connect postgres: %v", err)
	}
	defer pool.Close()
	defer cancel()

	if err := database.RunMigrations(ctx, cfg.DatabaseURL, "up"); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	store, err := storage.NewLocalStore(cfg.StorageDir)
	if err != nil {
		t.Fatalf("local store: %v", err)
	}

	reg, err := handlers.NewDefaultRegistry(handlers.Limits{MaxImagePixels: 40_000_000, MaxImageDimension: 10000})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}

	svc := jobs.NewService(pool, store, reg, 24, logger)
	hub := events.NewHub(pool, logger)
	go hub.Run(ctx)

	apiSrv := httpapi.NewServer(cfg, pool, svc, reg, hub, logger)
	ts := httptest.NewServer(apiSrv.Router())
	defer ts.Close()

	topo := queue.Topology{
		Exchange:   cfg.RabbitExchangeName,
		Queue:      cfg.RabbitQueueName,
		RoutingKey: queue.RoutingKeyDispatch,
	}
	pub := queue.NewRabbitPublisher(cfg.RabbitMQURL, topo, logger)
	defer pub.Close()

	outboxRelay := worker.NewOutboxPublisher(pool, pub, 50*time.Millisecond, 20, logger)
	relayCtx, stopRelay := context.WithCancel(ctx)
	defer stopRelay()
	go func() { _ = outboxRelay.Run(relayCtx) }()

	consumer := queue.NewRabbitConsumer(cfg.RabbitMQURL, topo, "test-worker-1", 4, logger)
	defer consumer.Close()

	w := worker.NewWorker(worker.Config{
		WorkerID:          "test-worker-" + uuid.New().String()[:6],
		Concurrency:       4,
		LeaseDuration:     30 * time.Second,
		HeartbeatInterval: 1 * time.Second,
		ReaperInterval:    500 * time.Millisecond,
		MaxUploadBytes:    cfg.MaxUploadBytes,
		RetentionHours:    24,
	}, pool, consumer, store, reg, logger)

	workerCtx, stopWorker := context.WithCancel(ctx)
	defer stopWorker()
	go func() { _ = w.Run(workerCtx) }()

	// 1. Upload PNG artifact via multipart HTTP
	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	fw, _ := mw.CreateFormFile("file", "sample.png")
	_, _ = fw.Write(testPNG(320, 160))
	_ = mw.Close()

	upResp, err := http.Post(ts.URL+"/api/v1/artifacts", mw.FormDataContentType(), &mp)
	if err != nil {
		t.Fatalf("upload artifact: %v", err)
	}
	defer upResp.Body.Close()
	if upResp.StatusCode != http.StatusCreated {
		t.Fatalf("upload status = %d, want 201", upResp.StatusCode)
	}
	var uploaded jobs.ArtifactDTO
	if err := json.NewDecoder(upResp.Body).Decode(&uploaded); err != nil {
		t.Fatalf("decode uploaded artifact: %v", err)
	}

	// 2. Submit job with Idempotency-Key -> 202 Accepted
	idemKey := "idem-" + uuid.New().String()
	body := fmt.Sprintf(`{"type":"image.resize","input_artifact_id":"%s","payload":{"width":160,"preserve_aspect_ratio":true}}`, uploaded.ID)
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/jobs", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", idemKey)

	createResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	defer createResp.Body.Close()
	if createResp.StatusCode != http.StatusAccepted {
		t.Fatalf("create job status = %d, want 202", createResp.StatusCode)
	}
	var created jobs.JobDTO
	_ = json.NewDecoder(createResp.Body).Decode(&created)

	// 3. Repeat same idempotency key + same payload -> 200 OK with Idempotency-Replayed: true
	req2, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/jobs", strings.NewReader(body))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("Idempotency-Key", idemKey)
	replayResp, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatalf("replay job: %v", err)
	}
	defer replayResp.Body.Close()
	if replayResp.StatusCode != http.StatusOK || replayResp.Header.Get("Idempotency-Replayed") != "true" {
		t.Fatalf("expected 200 + Idempotency-Replayed=true, got %d (%q)", replayResp.StatusCode, replayResp.Header.Get("Idempotency-Replayed"))
	}

	// 4. Repeat same idempotency key + DIFFERENT payload -> 409 Conflict
	diffBody := fmt.Sprintf(`{"type":"image.resize","input_artifact_id":"%s","payload":{"width":99,"preserve_aspect_ratio":true}}`, uploaded.ID)
	req3, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/jobs", strings.NewReader(diffBody))
	req3.Header.Set("Content-Type", "application/json")
	req3.Header.Set("Idempotency-Key", idemKey)
	conflictResp, err := http.DefaultClient.Do(req3)
	if err != nil {
		t.Fatalf("conflict job: %v", err)
	}
	defer conflictResp.Body.Close()
	if conflictResp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 Conflict, got %d", conflictResp.StatusCode)
	}

	// 5. Wait for worker to complete the job
	var finalJob jobs.JobDTO
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		j, err := svc.GetJob(ctx, created.ID)
		if err != nil {
			t.Fatalf("GetJob: %v", err)
		}
		finalJob = j
		if j.Status == string(jobs.StatusSucceeded) {
			break
		}
		if j.Status == string(jobs.StatusFailed) {
			t.Fatalf("job unexpectedly failed: %v", j.ErrorMessage)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if finalJob.Status != string(jobs.StatusSucceeded) || finalJob.OutputArtifactID == nil {
		t.Fatalf("job did not succeed in time: status=%s", finalJob.Status)
	}

	// 6. Verify downloaded resized output image dimensions (160x80)
	dlResp, err := http.Get(ts.URL + "/api/v1/artifacts/" + finalJob.OutputArtifactID.String() + "/download")
	if err != nil {
		t.Fatalf("download output: %v", err)
	}
	defer dlResp.Body.Close()
	imgCfg, format, err := image.DecodeConfig(dlResp.Body)
	if err != nil {
		t.Fatalf("decode downloaded image: %v", err)
	}
	if format != "png" || imgCfg.Width != 160 || imgCfg.Height != 80 {
		t.Fatalf("unexpected output image: %s %dx%d", format, imgCfg.Width, imgCfg.Height)
	}

	// 7. Duplicate delivery test: republish same JobID directly to RabbitMQ; attempt_count must stay 1.
	dupMsg, _ := json.Marshal(queue.JobMessage{
		SchemaVersion: 1,
		JobID:         created.ID.String(),
		JobType:       created.Type,
		EnqueuedAt:    time.Now().UTC(),
	})
	if err := pub.Publish(ctx, queue.RoutingKeyDispatch, dupMsg, "dup-test"); err != nil {
		t.Fatalf("publish duplicate: %v", err)
	}
	time.Sleep(400 * time.Millisecond)
	afterDup, _ := svc.GetJob(ctx, created.ID)
	if afterDup.AttemptCount != 1 || afterDup.Status != string(jobs.StatusSucceeded) {
		t.Fatalf("duplicate delivery mutated completed job: attempts=%d status=%s", afterDup.AttemptCount, afterDup.Status)
	}

	// 8. Abandoned lease recovery test: create a job, simulate a crashed worker with expired lease,
	// and verify ReapExpiredLeases reclaims it and the healthy worker completes it!
	artID := uploaded.ID
	abandonedJob, _, err := svc.CreateJob(ctx, jobs.CreateJobInput{
		Type:            handlers.JobTypeFileChecksum,
		InputArtifactID: &artID,
		Payload:         json.RawMessage(`{"algorithm":"sha256"}`),
	})
	if err != nil {
		t.Fatalf("create checksum job: %v", err)
	}
	// Force job into running state with an already-expired lease and a fake dead lease_token.
	deadLease := uuid.New()
	_, err = pool.Exec(ctx, `
		UPDATE jobs
		SET status = 'running',
		    lease_token = $2,
		    lease_expires_at = NOW() - INTERVAL '10 seconds',
		    attempt_count = 1,
		    started_at = NOW() - INTERVAL '70 seconds'
		WHERE id = $1`, abandonedJob.ID, deadLease)
	if err != nil {
		t.Fatalf("simulate expired lease: %v", err)
	}

	reclaimed, err := w.ReapExpiredLeases(ctx)
	if err != nil {
		t.Fatalf("ReapExpiredLeases: %v", err)
	}
	if reclaimed < 1 {
		t.Fatalf("expected at least 1 reclaimed job, got %d", reclaimed)
	}

	// Healthy worker should pick up the reclaimed job from outbox -> RabbitMQ and succeed!
	deadline = time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		j, err := svc.GetJob(ctx, abandonedJob.ID)
		if err != nil {
			t.Fatalf("GetJob reclaimed: %v", err)
		}
		if j.Status == string(jobs.StatusSucceeded) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	recovered, _ := svc.GetJob(ctx, abandonedJob.ID)
	if recovered.Status != string(jobs.StatusSucceeded) {
		t.Fatalf("abandoned job was not recovered to succeeded; got %s", recovered.Status)
	}
}
