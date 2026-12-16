package webhooks

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kmahesh18/eventforge/backend/internal/auth"
)

var SupportedEvents = []string{
	"job.succeeded",
	"job.failed",
	"job.dead_lettered",
	"batch.completed",
	"workflow.succeeded",
	"workflow.failed",
	"schedule.triggered",
}

type Webhook struct {
	ID        uuid.UUID `json:"id"`
	ProjectID uuid.UUID `json:"project_id"`
	Name      string    `json:"name"`
	URL       string    `json:"url"`
	Events    []string  `json:"events"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Delivery struct {
	ID             uuid.UUID       `json:"id"`
	WebhookID      uuid.UUID       `json:"webhook_id"`
	ProjectID      uuid.UUID       `json:"project_id"`
	EventType      string          `json:"event_type"`
	EventID        string          `json:"event_id"`
	Payload        json.RawMessage `json:"payload"`
	Status         string          `json:"status"`
	AttemptCount   int32           `json:"attempt_count"`
	MaxAttempts    int32           `json:"max_attempts"`
	NextAttemptAt  time.Time       `json:"next_attempt_at"`
	ResponseStatus *int32          `json:"response_status,omitempty"`
	ResponseBody   *string         `json:"response_body,omitempty"`
	ErrorMessage   *string         `json:"error_message,omitempty"`
	DeliveredAt    *time.Time      `json:"delivered_at,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
}

// SignPayload computes EventForge's timestamped HMAC-SHA256 signature header value:
// X-EventForge-Signature: t=<unix_ts>,v1=<hex_hmac_sha256>
func SignPayload(secret string, ts int64, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(fmt.Sprintf("%d.", ts)))
	mac.Write(body)
	return fmt.Sprintf("t=%d,v1=%s", ts, hex.EncodeToString(mac.Sum(nil)))
}

// VerifySignature validates a webhook signature header against the secret and payload.
func VerifySignature(secret, header string, body []byte) bool {
	var ts int64
	var sig string
	for _, part := range strings.Split(header, ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		if kv[0] == "t" {
			_, _ = fmt.Sscanf(kv[1], "%d", &ts)
		} else if kv[0] == "v1" {
			sig = kv[1]
		}
	}
	if ts == 0 || sig == "" {
		return false
	}
	expected := SignPayload(secret, ts, body)
	return hmac.Equal([]byte(expected), []byte(fmt.Sprintf("t=%d,v1=%s", ts, sig)))
}

// ValidateWebhookURL prevents SSRF against cloud metadata services (169.254.169.254),
// private RFC1918 networks, and loopback addresses unless explicitly allowed via
// WEBHOOK_ALLOW_LOCAL_DEMO_URL for local development testing.
func ValidateWebhookURL(rawURL string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("invalid webhook URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("webhook URL must use http or https")
	}
	host := u.Hostname()
	if host == "" {
		return errors.New("webhook URL missing host")
	}

	// Explicit local development demo receiver opt-in (strictly matching configured prefix)
	if allowed := strings.TrimSpace(os.Getenv("WEBHOOK_ALLOW_LOCAL_DEMO_URL")); allowed != "" {
		if strings.HasPrefix(rawURL, allowed) {
			return nil
		}
	}

	ips, err := net.LookupIP(host)
	if err != nil {
		// If DNS cannot resolve, still reject raw IP literals in forbidden ranges
		if ip := net.ParseIP(host); ip != nil {
			if isBlockedIP(ip) {
				return errors.New("webhook destination IP is blocked by SSRF protection")
			}
			return nil
		}
		return fmt.Errorf("cannot resolve webhook host %q", host)
	}
	for _, ip := range ips {
		if isBlockedIP(ip) {
			return fmt.Errorf("webhook host %q resolves to blocked private/local IP %s", host, ip.String())
		}
	}
	return nil
}

func isBlockedIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()
}

type Service struct {
	pool   *pgxpool.Pool
	client *http.Client
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{
		pool: pool,
		client: &http.Client{
			Timeout: 10 * time.Second,
			// Prevent redirect-based SSRF bypasses
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (s *Service) CreateWebhook(ctx context.Context, projectID uuid.UUID, createdBy *uuid.UUID, name, targetURL string, events []string) (Webhook, string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Webhook{}, "", errors.New("webhook name is required")
	}
	if err := ValidateWebhookURL(targetURL); err != nil {
		return Webhook{}, "", err
	}
	if len(events) == 0 {
		events = []string{"job.succeeded", "job.failed"}
	}
	secretRand, err := auth.GenerateRandomToken(24)
	if err != nil {
		return Webhook{}, "", err
	}
	secret := "whsec_" + secretRand

	var wh Webhook
	err = s.pool.QueryRow(ctx, `
		INSERT INTO webhooks (project_id, name, url, secret, events, created_by)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, project_id, name, url, events, active, created_at, updated_at
	`, projectID, name, targetURL, secret, events, createdBy).Scan(
		&wh.ID, &wh.ProjectID, &wh.Name, &wh.URL, &wh.Events, &wh.Active, &wh.CreatedAt, &wh.UpdatedAt,
	)
	return wh, secret, err
}

func (s *Service) ListWebhooks(ctx context.Context, projectID uuid.UUID) ([]Webhook, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, project_id, name, url, events, active, created_at, updated_at
		FROM webhooks
		WHERE project_id = $1
		ORDER BY created_at DESC
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Webhook, 0)
	for rows.Next() {
		var wh Webhook
		if err := rows.Scan(&wh.ID, &wh.ProjectID, &wh.Name, &wh.URL, &wh.Events, &wh.Active, &wh.CreatedAt, &wh.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, wh)
	}
	return out, rows.Err()
}

func (s *Service) RotateSecret(ctx context.Context, projectID, webhookID uuid.UUID) (string, error) {
	secretRand, err := auth.GenerateRandomToken(24)
	if err != nil {
		return "", err
	}
	secret := "whsec_" + secretRand
	res, err := s.pool.Exec(ctx, `UPDATE webhooks SET secret = $3, updated_at = NOW() WHERE id = $1 AND project_id = $2`, webhookID, projectID, secret)
	if err != nil {
		return "", err
	}
	if res.RowsAffected() == 0 {
		return "", errors.New("webhook not found")
	}
	return secret, nil
}

func (s *Service) DeleteWebhook(ctx context.Context, projectID, webhookID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM webhooks WHERE id = $1 AND project_id = $2`, webhookID, projectID)
	return err
}

func (s *Service) ListDeliveries(ctx context.Context, projectID, webhookID uuid.UUID, limit int) ([]Delivery, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, webhook_id, project_id, event_type, event_id, payload, status, attempt_count, max_attempts,
			next_attempt_at, response_status, response_body, error_message, delivered_at, created_at
		FROM webhook_deliveries
		WHERE webhook_id = $1 AND project_id = $2
		ORDER BY created_at DESC
		LIMIT $3
	`, webhookID, projectID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Delivery, 0)
	for rows.Next() {
		var d Delivery
		if err := rows.Scan(
			&d.ID, &d.WebhookID, &d.ProjectID, &d.EventType, &d.EventID, &d.Payload, &d.Status,
			&d.AttemptCount, &d.MaxAttempts, &d.NextAttemptAt, &d.ResponseStatus, &d.ResponseBody,
			&d.ErrorMessage, &d.DeliveredAt, &d.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Service) Redeliver(ctx context.Context, projectID, deliveryID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE webhook_deliveries
		SET status = 'retrying', next_attempt_at = NOW(), updated_at = NOW()
		WHERE id = $1 AND project_id = $2
	`, deliveryID, projectID)
	return err
}

func (s *Service) EnqueueEvent(ctx context.Context, projectID uuid.UUID, eventType, eventID string, payload map[string]any) {
	body, _ := json.Marshal(map[string]any{
		"id":         eventID,
		"event":      eventType,
		"project_id": projectID.String(),
		"timestamp":  time.Now().UTC().Format(time.RFC3339),
		"data":       payload,
	})
	rows, err := s.pool.Query(ctx, `
		SELECT id FROM webhooks
		WHERE project_id = $1 AND active = TRUE AND $2 = ANY(events)
	`, projectID, eventType)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var whID uuid.UUID
		if err := rows.Scan(&whID); err == nil {
			_, _ = s.pool.Exec(ctx, `
				INSERT INTO webhook_deliveries (webhook_id, project_id, event_type, event_id, payload)
				VALUES ($1, $2, $3, $4, $5)
			`, whID, projectID, eventType, eventID, body)
		}
	}
}

func (s *Service) ProcessDueDeliveries(ctx context.Context) (int, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT d.id, d.event_type, d.event_id, d.payload, d.attempt_count, d.max_attempts, w.url, w.secret
		FROM webhook_deliveries d
		JOIN webhooks w ON w.id = d.webhook_id
		WHERE d.status IN ('pending', 'retrying')
		  AND d.next_attempt_at <= NOW()
		  AND w.active = TRUE
		ORDER BY d.next_attempt_at ASC
		LIMIT 20
	`)
	if err != nil {
		return 0, err
	}
	type item struct {
		id           uuid.UUID
		eventType    string
		eventID      string
		payload      []byte
		attemptCount int32
		maxAttempts  int32
		url          string
		secret       string
	}
	var due []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.eventType, &it.eventID, &it.payload, &it.attemptCount, &it.maxAttempts, &it.url, &it.secret); err == nil {
			due = append(due, it)
		}
	}
	rows.Close()

	processed := 0
	for _, it := range due {
		processed++
		if err := ValidateWebhookURL(it.url); err != nil {
			_, _ = s.pool.Exec(ctx, `
				UPDATE webhook_deliveries
				SET status = 'failed', attempt_count = attempt_count + 1, error_message = $2, updated_at = NOW()
				WHERE id = $1
			`, it.id, err.Error())
			continue
		}

		ts := time.Now().UTC().Unix()
		sig := SignPayload(it.secret, ts, it.payload)

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, it.url, bytes.NewReader(it.payload))
		if err != nil {
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "EventForge-Webhooks/0.4")
		req.Header.Set("X-EventForge-Delivery", it.id.String())
		req.Header.Set("X-EventForge-Event", it.eventType)
		req.Header.Set("X-EventForge-Signature", sig)

		resp, err := s.client.Do(req)
		nextAttempt := it.attemptCount + 1
		if err != nil {
			s.markFailure(ctx, it.id, nextAttempt, it.maxAttempts, nil, "", err.Error())
			continue
		}
		respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		_ = resp.Body.Close()
		code := int32(resp.StatusCode)
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			_, _ = s.pool.Exec(ctx, `
				UPDATE webhook_deliveries
				SET status = 'delivered', attempt_count = $2, response_status = $3,
				    response_body = $4, delivered_at = NOW(), error_message = NULL, updated_at = NOW()
				WHERE id = $1
			`, it.id, nextAttempt, code, string(respBytes))
		} else {
			s.markFailure(ctx, it.id, nextAttempt, it.maxAttempts, &code, string(respBytes), fmt.Sprintf("HTTP %d", resp.StatusCode))
		}
	}
	return processed, nil
}

func (s *Service) markFailure(ctx context.Context, id uuid.UUID, attempt, maxAttempts int32, status *int32, body, errMsg string) {
	if attempt >= maxAttempts {
		_, _ = s.pool.Exec(ctx, `
			UPDATE webhook_deliveries
			SET status = 'failed', attempt_count = $2, response_status = $3, response_body = $4, error_message = $5, updated_at = NOW()
			WHERE id = $1
		`, id, attempt, status, body, errMsg)
		return
	}
	backoff := time.Duration(1<<uint(attempt)) * 5 * time.Second
	if backoff > 5*time.Minute {
		backoff = 5 * time.Minute
	}
	_, _ = s.pool.Exec(ctx, `
		UPDATE webhook_deliveries
		SET status = 'retrying', attempt_count = $2, response_status = $3, response_body = $4,
		    error_message = $5, next_attempt_at = $6, updated_at = NOW()
		WHERE id = $1
	`, id, attempt, status, body, errMsg, time.Now().UTC().Add(backoff))
}
