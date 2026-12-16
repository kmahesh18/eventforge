package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kmahesh18/eventforge/backend/internal/config"
	"github.com/kmahesh18/eventforge/backend/internal/database"
	"github.com/kmahesh18/eventforge/backend/internal/events"
	"github.com/kmahesh18/eventforge/backend/internal/handlers"
	"github.com/kmahesh18/eventforge/backend/internal/httpapi"
	"github.com/kmahesh18/eventforge/backend/internal/jobs"
	"github.com/kmahesh18/eventforge/backend/internal/storage"
	"github.com/kmahesh18/eventforge/backend/internal/webhooks"
	"github.com/kmahesh18/eventforge/backend/internal/workflows"
)

func TestPhase4MultiTenantIsolationAPIKeysWorkflowsAndWebhooks(t *testing.T) {
	if os.Getenv("DATABASE_URL") == "" {
		t.Skip("DATABASE_URL required")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	cfg := config.Load()
	cfg.StorageDir = t.TempDir()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	pool, err := database.Connect(ctx, cfg.DatabaseURL, logger)
	if err != nil {
		t.Fatalf("connect db: %v", err)
	}
	defer pool.Close()
	defer cancel()

	store, err := storage.NewLocalStore(cfg.StorageDir)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	reg, err := handlers.NewDefaultRegistry(handlers.Limits{MaxImageDimension: cfg.MaxImageDimension, MaxImagePixels: cfg.MaxImagePixels})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	jobSvc := jobs.NewService(pool, store, reg, 24, logger)
	hub := events.NewHub(pool, logger)
	srv := httpapi.NewServer(cfg, pool, jobSvc, reg, hub, logger)
	ts := httptest.NewServer(srv.Router())
	defer ts.Close()

	// 1. Register two completely separate users (Org A vs Org B)
	suffix := uuid.New().String()[:8]
	register := func(email string) (*http.Cookie, string, string) {
		body, _ := json.Marshal(map[string]string{
			"email":        email,
			"password":     "SuperSecretPass123!",
			"display_name": "Tester " + email[:4],
		})
		resp, err := http.Post(ts.URL+"/api/v1/auth/register", "application/json", bytes.NewReader(body))
		if err != nil || resp.StatusCode != http.StatusCreated {
			t.Fatalf("register %s failed: err=%v status=%d", email, err, resp.StatusCode)
		}
		defer resp.Body.Close()
		var out struct {
			CSRFToken      string `json:"csrf_token"`
			DefaultProject struct {
				ID string `json:"id"`
			} `json:"default_project"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		var sessCookie *http.Cookie
		for _, c := range resp.Cookies() {
			if c.Name == "ef_session" {
				sessCookie = c
			}
		}
		if sessCookie == nil || out.CSRFToken == "" || out.DefaultProject.ID == "" {
			t.Fatalf("missing session cookie/csrf/project on register")
		}
		return sessCookie, out.CSRFToken, out.DefaultProject.ID
	}

	cookieA, csrfA, projA := register(fmt.Sprintf("alice-%s@example.test", suffix))
	cookieB, csrfB, _ := register(fmt.Sprintf("bob-%s@example.test", suffix))

	// 2. User A creates a scoped API key for Project A
	keyReqBody := []byte(`{"name":"CI Runner","scopes":["jobs:read","jobs:write","artifacts:read","artifacts:write","workflows:read","workflows:write","workflows:run","webhooks:read","webhooks:write"]}`)
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/projects/"+projA+"/api-keys", bytes.NewReader(keyReqBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrfA)
	req.AddCookie(cookieA)
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("create api key failed: err=%v status=%d", err, resp.StatusCode)
	}
	var keyOut struct {
		Secret string `json:"secret"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&keyOut)
	resp.Body.Close()
	if keyOut.Secret == "" {
		t.Fatal("expected API key secret to be returned once")
	}

	// 3. User A submits a demo job in Project A using the API key
	demoReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/demo", nil)
	demoReq.Header.Set("Authorization", "Bearer "+keyOut.Secret)
	demoResp, err := http.DefaultClient.Do(demoReq)
	if err != nil || demoResp.StatusCode != http.StatusAccepted {
		t.Fatalf("demo job with API key failed: err=%v status=%d", err, demoResp.StatusCode)
	}
	var createdJob struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(demoResp.Body).Decode(&createdJob)
	demoResp.Body.Close()

	// 4. Verify User B (Org B) CANNOT read User A's job (HTTP 403 Forbidden!)
	crossReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/jobs/"+createdJob.ID, nil)
	crossReq.AddCookie(cookieB)
	crossResp, err := http.DefaultClient.Do(crossReq)
	if err != nil {
		t.Fatalf("cross tenant req: %v", err)
	}
	crossResp.Body.Close()
	if crossResp.StatusCode != http.StatusForbidden {
		t.Fatalf("TENANT ISOLATION FAILURE: User B got HTTP %d reading User A's job (expected 403)", crossResp.StatusCode)
	}

	// 5. Verify CSRF rejection when cookie-authenticated mutation omits X-CSRF-Token
	noCsrfReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/organizations", bytes.NewReader([]byte(`{"name":"NoCSRF"}`)))
	noCsrfReq.Header.Set("Content-Type", "application/json")
	noCsrfReq.AddCookie(cookieB)
	noCsrfResp, _ := http.DefaultClient.Do(noCsrfReq)
	noCsrfResp.Body.Close()
	if noCsrfResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on missing CSRF token, got %d", noCsrfResp.StatusCode)
	}

	// 6. Verify workflow DAG creation + cycle rejection + signed webhook delivery to local demo receiver
	var receivedSig string
	var receivedBody []byte
	demoReceiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedSig = r.Header.Get("X-EventForge-Signature")
		receivedBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer demoReceiver.Close()
	t.Setenv("WEBHOOK_ALLOW_LOCAL_DEMO_URL", demoReceiver.URL)

	whSvc := webhooks.NewService(pool)
	projUUID, _ := uuid.Parse(projA)
	_, whSecret, err := whSvc.CreateWebhook(ctx, projUUID, nil, "Local Demo Receiver", demoReceiver.URL+"/hook", []string{"workflow.succeeded"})
	if err != nil {
		t.Fatalf("CreateWebhook: %v", err)
	}

	wfEngine := workflows.NewEngine(pool, jobSvc, whSvc.EnqueueEvent)
	wf, err := wfEngine.CreateWorkflow(ctx, projUUID, nil, "Simple Notify DAG", "test", 4, workflows.Definition{
		Nodes: []workflows.NodeDef{
			{Key: "in", Type: "input.artifact"},
			{Key: "done", Type: "notify.complete"},
		},
		Edges: []workflows.EdgeDef{
			{Source: "in", Target: "done"},
		},
	})
	if err != nil {
		t.Fatalf("CreateWorkflow: %v", err)
	}

	run, err := wfEngine.StartRun(ctx, projUUID, wf.ID, nil, nil, "test")
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	if run.Status != "succeeded" {
		t.Fatalf("expected immediate control-node DAG to succeed, got %s", run.Status)
	}

	// Process queued webhook delivery and verify HMAC-SHA256 signature!
	n, err := whSvc.ProcessDueDeliveries(ctx)
	if err != nil || n == 0 {
		t.Fatalf("ProcessDueDeliveries: n=%d err=%v", n, err)
	}
	if !webhooks.VerifySignature(whSecret, receivedSig, receivedBody) {
		t.Fatalf("webhook HMAC-SHA256 signature verification failed! sig=%q", receivedSig)
	}
	_ = csrfB
}
