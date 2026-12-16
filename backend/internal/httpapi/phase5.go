package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kmahesh18/eventforge/backend/internal/cache"
	"github.com/kmahesh18/eventforge/backend/internal/observability"
	"github.com/kmahesh18/eventforge/backend/internal/streaming"
)

func (s *Server) registerPhase5Routes(r chi.Router) {
	r.Get("/infrastructure/status", s.handleInfrastructureStatus)
	r.Get("/infrastructure/cache/stats", s.handleCacheStats)
	r.Post("/infrastructure/cache/invalidate", s.handleCacheInvalidate)
	r.Get("/infrastructure/analytics", s.handleInfrastructureAnalytics)
	r.Get("/jobs/{id}/observability", s.handleJobObservability)
}

type infraServiceStatus struct {
	Name    string `json:"name"`
	Role    string `json:"role"`
	Status  string `json:"status"` // healthy | degraded | unavailable | disabled | not_configured
	Detail  string `json:"detail"`
	URL     string `json:"url,omitempty"`
	Profile string `json:"profile,omitempty"`
}

func probeHTTPHealth(ctx context.Context, url string) bool {
	if strings.TrimSpace(url) == "" {
		return false
	}
	cctx, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 400
}

func (s *Server) handleInfrastructureStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	services := make([]infraServiceStatus, 0, 11)

	// 1. PostgreSQL
	pgStatus := "unavailable"
	pgDetail := "Database unreachable"
	if s.pool != nil {
		if err := s.pool.Ping(ctx); err == nil {
			stat := s.pool.Stat()
			pgStatus = "healthy"
			pgDetail = "Authoritative state store (PostgreSQL 17)"
			observability.DefaultMetrics().DBPoolAcquired.WithLabelValues("api").Set(float64(stat.AcquiredConns()))
			observability.DefaultMetrics().DBPoolMax.WithLabelValues("api").Set(float64(stat.MaxConns()))
		}
	}
	services = append(services, infraServiceStatus{
		Name: "PostgreSQL", Role: "Authoritative DB & Outbox", Status: pgStatus, Detail: pgDetail, Profile: "core",
	})

	// 2. RabbitMQ
	rmqStatus := "unavailable"
	rmqDetail := "Broker unreachable"
	if probeHTTPHealth(ctx, strings.TrimRight(s.cfg.RabbitMgmt, "/")+"/api/overview") {
		rmqStatus = "healthy"
		rmqDetail = "12 runtime+priority queues + DLX"
	}
	services = append(services, infraServiceStatus{
		Name: "RabbitMQ", Role: "Primary Work Broker", Status: rmqStatus, Detail: rmqDetail, URL: "http://127.0.0.1:15672", Profile: "core",
	})

	// 3 & 4. Go & Rust Workers
	var goWorkers, rustWorkers int
	if s.pool != nil {
		_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM workers WHERE runtime = 'go' AND last_heartbeat_at > NOW() - INTERVAL '30 seconds'`).Scan(&goWorkers)
		_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM workers WHERE runtime = 'rust' AND last_heartbeat_at > NOW() - INTERVAL '30 seconds'`).Scan(&rustWorkers)
		observability.DefaultMetrics().WorkersOnline.WithLabelValues("go").Set(float64(goWorkers))
		observability.DefaultMetrics().WorkersOnline.WithLabelValues("rust").Set(float64(rustWorkers))
	}
	goStatus := "unavailable"
	if goWorkers > 0 {
		goStatus = "healthy"
	}
	rustStatus := "unavailable"
	if rustWorkers > 0 {
		rustStatus = "healthy"
	}
	services = append(services,
		infraServiceStatus{Name: "Go Workers", Role: "Orchestration & General Handlers", Status: goStatus, Detail: pluralWorkers(goWorkers), Profile: "core"},
		infraServiceStatus{Name: "Rust Workers", Role: "Tokio + Rayon CPU Handlers", Status: rustStatus, Detail: pluralWorkers(rustWorkers), Profile: "core"},
	)

	// 5. Valkey Cache
	valkeyStatus := "disabled"
	valkeyDetail := "Optional cache profile not enabled (using PostgreSQL directly)"
	if s.cacheStore != nil && s.cacheStore.Enabled() {
		if err := s.cacheStore.Ping(ctx); err == nil {
			valkeyStatus = "healthy"
			valkeyDetail = "Cache-aside + distributed Lua rate limiting active"
		} else {
			valkeyStatus = "degraded"
			valkeyDetail = "Configured but unreachable; safely falling back to local limiter & DB"
		}
	}
	services = append(services, infraServiceStatus{
		Name: "Valkey", Role: "Distributed Cache & Rate Limiter", Status: valkeyStatus, Detail: valkeyDetail, Profile: "cache",
	})

	// 6. Apache Kafka
	kafkaStatus := "disabled"
	kafkaDetail := "Optional streaming profile not enabled"
	if len(s.cfg.KafkaBrokers) > 0 {
		svc, err := streaming.NewService(s.pool, s.cfg.KafkaBrokers, s.cfg.KafkaTopic, s.logger)
		if err == nil && svc != nil {
			if pErr := svc.Ping(ctx); pErr == nil {
				kafkaStatus = "healthy"
				kafkaDetail = "KRaft event streaming & replayable analytics active"
			} else {
				kafkaStatus = "degraded"
				kafkaDetail = "Configured but unreachable; events queued safely in kafka_outbox_events"
			}
			svc.Close()
		} else {
			kafkaStatus = "unavailable"
			kafkaDetail = "Kafka client initialization failed"
		}
	}
	services = append(services, infraServiceStatus{
		Name: "Apache Kafka", Role: "Event Streaming & Analytics", Status: kafkaStatus, Detail: kafkaDetail, Profile: "streaming",
	})

	// 7. Prometheus
	promStatus := "not_configured"
	promDetail := "Start monitoring profile (`make monitoring-up`) to scrape /metrics"
	if probeHTTPHealth(ctx, strings.TrimRight(s.cfg.PrometheusURL, "/")+"/-/healthy") {
		promStatus = "healthy"
		promDetail = "Scraping Go & Rust /metrics with reliability alert rules"
	}
	services = append(services, infraServiceStatus{
		Name: "Prometheus", Role: "Metrics & Alert Rules", Status: promStatus, Detail: promDetail, URL: s.cfg.PrometheusURL, Profile: "monitoring",
	})

	// 8. Grafana
	grafStatus := "not_configured"
	grafDetail := "Start monitoring profile (`make monitoring-up`) for 5 provisioned dashboards"
	if probeHTTPHealth(ctx, strings.TrimRight(s.cfg.GrafanaURL, "/")+"/api/health") {
		grafStatus = "healthy"
		grafDetail = "5 provisioned dashboards (Overview, Workers, Reliability, Infra, Workflows)"
	}
	services = append(services, infraServiceStatus{
		Name: "Grafana", Role: "Dashboards & Exploration", Status: grafStatus, Detail: grafDetail, URL: s.cfg.GrafanaURL, Profile: "monitoring",
	})

	// 9. Loki
	lokiStatus := "not_configured"
	lokiDetail := "Start monitoring profile for centralized log aggregation"
	if probeHTTPHealth(ctx, strings.TrimRight(s.cfg.LokiURL, "/")+"/ready") {
		lokiStatus = "healthy"
		lokiDetail = "Centralized structured log storage"
	}
	services = append(services, infraServiceStatus{
		Name: "Loki", Role: "Centralized Logging", Status: lokiStatus, Detail: lokiDetail, Profile: "monitoring",
	})

	// 10. Tempo / OpenTelemetry
	tempoStatus := "not_configured"
	tempoDetail := "Start tracing profile (`make tracing-up`) for distributed traces"
	if probeHTTPHealth(ctx, strings.TrimRight(s.cfg.TempoURL, "/")+"/ready") {
		tempoStatus = "healthy"
		tempoDetail = "W3C TraceContext spans from Go API -> RabbitMQ -> Rust Worker"
	}
	services = append(services, infraServiceStatus{
		Name: "Tempo & OTEL", Role: "Distributed Tracing", Status: tempoStatus, Detail: tempoDetail, URL: s.cfg.TempoURL, Profile: "tracing",
	})

	// 11. Local AWS Emulator
	awsStatus := "disabled"
	awsDetail := "Optional AWS profile not enabled (using local storage + RabbitMQ)"
	if probeHTTPHealth(ctx, strings.TrimRight(s.cfg.S3Endpoint, "/")+"/_localstack/health") {
		awsStatus = "healthy"
		awsDetail = "Local S3 + SQS emulator reachable (dummy local credentials only)"
	} else if s.cfg.StorageProvider == "s3" || s.cfg.QueueProvider == "sqs" {
		awsStatus = "unavailable"
		awsDetail = "Configured as active provider but local emulator is unreachable"
	}
	services = append(services, infraServiceStatus{
		Name: "Local AWS Emulator", Role: "S3 Object Storage & SQS", Status: awsStatus, Detail: awsDetail, Profile: "aws",
	})

	var cacheStats cache.Stats
	if s.cacheStore != nil {
		cacheStats = s.cacheStore.Stats(ctx)
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"storage_provider": s.cfg.StorageProvider,
		"queue_provider":   s.cfg.QueueProvider,
		"valkey_enabled":   s.cacheStore != nil && s.cacheStore.Enabled(),
		"kafka_enabled":    len(s.cfg.KafkaBrokers) > 0,
		"tracing_enabled":  strings.TrimSpace(s.cfg.OTELCollectorEndpoint) != "",
		"grafana_url":      s.cfg.GrafanaURL,
		"prometheus_url":   s.cfg.PrometheusURL,
		"cache_stats":      cacheStats,
		"services":         services,
	})
}

func pluralWorkers(n int) string {
	if n == 0 {
		return "0 online"
	}
	if n == 1 {
		return "1 online"
	}
	return string(rune('0'+n)) + " online"
}

func (s *Server) handleCacheStats(w http.ResponseWriter, r *http.Request) {
	if s.cacheStore == nil {
		s.writeJSON(w, http.StatusOK, cache.Stats{Enabled: false})
		return
	}
	s.writeJSON(w, http.StatusOK, s.cacheStore.Stats(r.Context()))
}

func (s *Server) handleCacheInvalidate(w http.ResponseWriter, r *http.Request) {
	p, ok := s.enforceTenantPermission(w, r, "jobs:write")
	if !ok {
		return
	}
	if s.cacheStore == nil || !s.cacheStore.Enabled() {
		s.writeJSON(w, http.StatusOK, map[string]any{"invalidated": false, "reason": "valkey disabled"})
		return
	}
	scope := "global"
	if p != nil && p.ProjectID != uuid.Nil {
		scope = p.ProjectID.String()
	}
	prefix := cache.ProjectKey(scope, "")
	if err := s.cacheStore.DeletePrefix(r.Context(), prefix); err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "cache_error", err.Error())
		return
	}
	observability.DefaultMetrics().CacheInvalidations.Inc()
	s.writeJSON(w, http.StatusOK, map[string]any{"invalidated": true, "prefix": prefix})
}

func (s *Server) handleInfrastructureAnalytics(w http.ResponseWriter, r *http.Request) {
	if s.pool == nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"daily_usage": []any{}, "recent_events": []any{}})
		return
	}
	ctx := r.Context()
	scope := "global"
	var projFilter *uuid.UUID
	if p := principalFromCtx(r.Context()); p != nil && p.ProjectID != uuid.Nil {
		scope = p.ProjectID.String()
		id := p.ProjectID
		projFilter = &id
	}

	type dailyRow struct {
		Date          string `json:"date"`
		Runtime       string `json:"runtime"`
		JobsSubmitted int64  `json:"jobs_submitted"`
		JobsSucceeded int64  `json:"jobs_succeeded"`
		JobsFailed    int64  `json:"jobs_failed"`
		JobsRetried   int64  `json:"jobs_retried"`
		TotalExecMs   int64  `json:"total_exec_ms"`
	}
	daily := make([]dailyRow, 0)
	rows, err := s.pool.Query(ctx, `
		SELECT usage_date::text, runtime, jobs_submitted, jobs_succeeded, jobs_failed, jobs_retried, total_exec_ms
		FROM project_usage_daily
		WHERE project_scope = $1
		ORDER BY usage_date DESC, runtime ASC
		LIMIT 30
	`, scope)
	if err == nil {
		for rows.Next() {
			var d dailyRow
			if rows.Scan(&d.Date, &d.Runtime, &d.JobsSubmitted, &d.JobsSucceeded, &d.JobsFailed, &d.JobsRetried, &d.TotalExecMs) == nil {
				daily = append(daily, d)
			}
		}
		rows.Close()
	}

	type eventRow struct {
		EventID     string    `json:"event_id"`
		JobID       string    `json:"job_id"`
		JobType     string    `json:"job_type"`
		EventType   string    `json:"event_type"`
		Runtime     string    `json:"runtime"`
		DurationMs  int64     `json:"duration_ms"`
		QueueWaitMs int64     `json:"queue_wait_ms"`
		TraceID     string    `json:"trace_id,omitempty"`
		OccurredAt  time.Time `json:"occurred_at"`
	}
	recent := make([]eventRow, 0)
	eRows, err := s.pool.Query(ctx, `
		SELECT event_id::text, job_id, job_type, event_type, runtime, duration_ms, queue_wait_ms, COALESCE(trace_id, ''), occurred_at
		FROM execution_analytics
		WHERE ($1::uuid IS NULL OR project_id = $1)
		ORDER BY occurred_at DESC
		LIMIT 25
	`, projFilter)
	if err == nil {
		for eRows.Next() {
			var er eventRow
			if eRows.Scan(&er.EventID, &er.JobID, &er.JobType, &er.EventType, &er.Runtime, &er.DurationMs, &er.QueueWaitMs, &er.TraceID, &er.OccurredAt) == nil {
				recent = append(recent, er)
			}
		}
		eRows.Close()
	}

	var outboxPending int64
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM kafka_outbox_events WHERE published_at IS NULL`).Scan(&outboxPending)

	s.writeJSON(w, http.StatusOK, map[string]any{
		"kafka_outbox_pending": outboxPending,
		"daily_usage":          daily,
		"recent_events":        recent,
	})
}

func (s *Server) handleJobObservability(w http.ResponseWriter, r *http.Request) {
	jobID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		s.writeError(w, r, http.StatusBadRequest, "invalid_id", "invalid job id")
		return
	}
	if p := principalFromCtx(r.Context()); p != nil && p.ProjectID != uuid.Nil {
		if !s.verifyResourceProject(r.Context(), "jobs", jobID, p.ProjectID) {
			s.writeError(w, r, http.StatusForbidden, "FORBIDDEN", "job does not belong to active project")
			return
		}
	}

	var (
		traceID          string
		status           string
		jobType          string
		requestedRuntime string
		executedRuntime  string
		attemptCount     int
		createdAt        time.Time
		startedAt        *time.Time
		completedAt      *time.Time
	)
	err = s.pool.QueryRow(r.Context(), `
		SELECT COALESCE(trace_id, ''), status, type, COALESCE(requested_runtime, 'auto'),
		       COALESCE(executed_runtime, ''), attempt_count, created_at, started_at, completed_at
		FROM jobs WHERE id = $1
	`, jobID).Scan(&traceID, &status, &jobType, &requestedRuntime, &executedRuntime, &attemptCount, &createdAt, &startedAt, &completedAt)
	if err != nil {
		s.writeError(w, r, http.StatusNotFound, "not_found", "job not found")
		return
	}

	var queueWaitMs, execMs int64
	if startedAt != nil {
		queueWaitMs = startedAt.Sub(createdAt).Milliseconds()
		if queueWaitMs < 0 {
			queueWaitMs = 0
		}
	}
	if startedAt != nil && completedAt != nil {
		execMs = completedAt.Sub(*startedAt).Milliseconds()
		if execMs < 0 {
			execMs = 0
		}
	}

	tempoExploreURL := ""
	if traceID != "" && s.cfg.GrafanaURL != "" {
		tempoExploreURL = strings.TrimRight(s.cfg.GrafanaURL, "/") + "/explore?left=%5B%22now-1h%22,%22now%22,%22Tempo%22,%7B%22query%22:%22" + traceID + "%22%7D%5D"
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"job_id":            jobID.String(),
		"trace_id":          traceID,
		"status":            status,
		"job_type":          jobType,
		"requested_runtime": requestedRuntime,
		"executed_runtime":  executedRuntime,
		"attempt_count":     attemptCount,
		"queue_wait_ms":     queueWaitMs,
		"execution_ms":      execMs,
		"tempo_explore_url": tempoExploreURL,
		"storage_provider":  s.cfg.StorageProvider,
		"queue_provider":    s.cfg.QueueProvider,
	})
}
