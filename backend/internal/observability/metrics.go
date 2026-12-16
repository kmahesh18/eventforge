package observability

import (
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Metrics exposes low-cardinality Prometheus metrics for EventForge services.
// Individual job IDs, user IDs, API keys, and trace IDs are NEVER used as labels.
type Metrics struct {
	HTTPRequestsTotal      *prometheus.CounterVec
	HTTPRequestDuration    *prometheus.HistogramVec
	JobsSubmittedTotal     *prometheus.CounterVec
	JobsCompletedTotal     *prometheus.CounterVec
	JobExecutionDuration   *prometheus.HistogramVec
	JobQueueWaitDuration   *prometheus.HistogramVec
	JobRetriesTotal        *prometheus.CounterVec
	JobDeadLettersTotal    *prometheus.CounterVec
	WorkersOnline          *prometheus.GaugeVec
	WorkerActiveJobs       *prometheus.GaugeVec
	WorkerExpiredLeases    prometheus.Counter
	QueueBacklog           prometheus.Gauge
	OutboxPendingEvents    prometheus.Gauge
	DBPoolAcquired         *prometheus.GaugeVec
	DBPoolMax              *prometheus.GaugeVec
	CacheHitsTotal         prometheus.Counter
	CacheMissesTotal       prometheus.Counter
	CacheInvalidations     prometheus.Counter
	KafkaOutboxPending     prometheus.Gauge
	KafkaConsumerLag       *prometheus.GaugeVec
	WorkflowRunsTotal      *prometheus.CounterVec
	WorkflowNodesTotal     *prometheus.CounterVec
	ScheduleRunsTotal      *prometheus.CounterVec
	WebhookDeliveriesTotal *prometheus.CounterVec
}

var (
	defaultMetricsOnce sync.Once
	defaultMetrics     *Metrics
)

// DefaultMetrics returns the process-wide Prometheus metrics singleton.
func DefaultMetrics() *Metrics {
	defaultMetricsOnce.Do(func() {
		m := &Metrics{
			HTTPRequestsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
				Name: "eventforge_http_requests_total",
				Help: "Total HTTP requests handled by EventForge API.",
			}, []string{"method", "status"}),
			HTTPRequestDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
				Name:    "eventforge_http_request_duration_seconds",
				Help:    "HTTP request latency distribution in seconds.",
				Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5},
			}, []string{"method"}),
			JobsSubmittedTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
				Name: "eventforge_jobs_submitted_total",
				Help: "Total jobs submitted by job_type and requested runtime.",
			}, []string{"job_type", "runtime"}),
			JobsCompletedTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
				Name: "eventforge_jobs_completed_total",
				Help: "Total jobs reaching a terminal state by job_type, runtime, and status.",
			}, []string{"job_type", "runtime", "status"}),
			JobExecutionDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
				Name:    "eventforge_job_execution_duration_seconds",
				Help:    "Job execution duration in seconds.",
				Buckets: []float64{0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60},
			}, []string{"job_type", "runtime"}),
			JobQueueWaitDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
				Name:    "eventforge_job_queue_wait_duration_seconds",
				Help:    "Time jobs spent waiting in queue before worker claim.",
				Buckets: []float64{0.01, 0.05, 0.1, 0.5, 1, 5, 15, 60},
			}, []string{"priority"}),
			JobRetriesTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
				Name: "eventforge_job_retries_total",
				Help: "Total automatic and manual job retries.",
			}, []string{"job_type"}),
			JobDeadLettersTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
				Name: "eventforge_job_dead_letters_total",
				Help: "Total jobs moved to dead-letter queue.",
			}, []string{"job_type"}),
			WorkersOnline: prometheus.NewGaugeVec(prometheus.GaugeOpts{
				Name: "eventforge_workers_online",
				Help: "Number of active workers by runtime.",
			}, []string{"runtime"}),
			WorkerActiveJobs: prometheus.NewGaugeVec(prometheus.GaugeOpts{
				Name: "eventforge_worker_active_jobs",
				Help: "Currently executing jobs per runtime.",
			}, []string{"runtime"}),
			WorkerExpiredLeases: prometheus.NewCounter(prometheus.CounterOpts{
				Name: "eventforge_worker_expired_leases_total",
				Help: "Total abandoned worker leases reclaimed.",
			}),
			QueueBacklog: prometheus.NewGauge(prometheus.GaugeOpts{
				Name: "eventforge_queue_backlog",
				Help: "Current number of pending/queued/retry_wait jobs.",
			}),
			OutboxPendingEvents: prometheus.NewGauge(prometheus.GaugeOpts{
				Name: "eventforge_outbox_pending_events",
				Help: "Number of unpublished RabbitMQ outbox events.",
			}),
			DBPoolAcquired: prometheus.NewGaugeVec(prometheus.GaugeOpts{
				Name: "eventforge_db_pool_acquired_connections",
				Help: "Currently acquired PostgreSQL pool connections.",
			}, []string{"service"}),
			DBPoolMax: prometheus.NewGaugeVec(prometheus.GaugeOpts{
				Name: "eventforge_db_pool_max_connections",
				Help: "Configured max PostgreSQL pool connections.",
			}, []string{"service"}),
			CacheHitsTotal: prometheus.NewCounter(prometheus.CounterOpts{
				Name: "eventforge_cache_hits_total",
				Help: "Total Valkey cache hits.",
			}),
			CacheMissesTotal: prometheus.NewCounter(prometheus.CounterOpts{
				Name: "eventforge_cache_misses_total",
				Help: "Total Valkey cache misses.",
			}),
			CacheInvalidations: prometheus.NewCounter(prometheus.CounterOpts{
				Name: "eventforge_cache_invalidations_total",
				Help: "Total Valkey cache invalidations.",
			}),
			KafkaOutboxPending: prometheus.NewGauge(prometheus.GaugeOpts{
				Name: "eventforge_kafka_outbox_pending",
				Help: "Number of unpublished Kafka analytics outbox events.",
			}),
			KafkaConsumerLag: prometheus.NewGaugeVec(prometheus.GaugeOpts{
				Name: "eventforge_kafka_consumer_lag",
				Help: "Estimated Kafka consumer lag by consumer_group.",
			}, []string{"consumer_group"}),
			WorkflowRunsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
				Name: "eventforge_workflow_runs_total",
				Help: "Total workflow runs by status.",
			}, []string{"status"}),
			WorkflowNodesTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
				Name: "eventforge_workflow_nodes_total",
				Help: "Total workflow node transitions by node_type and status.",
			}, []string{"node_type", "status"}),
			ScheduleRunsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
				Name: "eventforge_schedule_runs_total",
				Help: "Total scheduled executions by status.",
			}, []string{"status"}),
			WebhookDeliveriesTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
				Name: "eventforge_webhook_deliveries_total",
				Help: "Total outbound webhook deliveries by status.",
			}, []string{"status"}),
		}

		prometheus.MustRegister(
			m.HTTPRequestsTotal,
			m.HTTPRequestDuration,
			m.JobsSubmittedTotal,
			m.JobsCompletedTotal,
			m.JobExecutionDuration,
			m.JobQueueWaitDuration,
			m.JobRetriesTotal,
			m.JobDeadLettersTotal,
			m.WorkersOnline,
			m.WorkerActiveJobs,
			m.WorkerExpiredLeases,
			m.QueueBacklog,
			m.OutboxPendingEvents,
			m.DBPoolAcquired,
			m.DBPoolMax,
			m.CacheHitsTotal,
			m.CacheMissesTotal,
			m.CacheInvalidations,
			m.KafkaOutboxPending,
			m.KafkaConsumerLag,
			m.WorkflowRunsTotal,
			m.WorkflowNodesTotal,
			m.ScheduleRunsTotal,
			m.WebhookDeliveriesTotal,
		)
		defaultMetrics = m
	})
	return defaultMetrics
}

// MetricsHandler returns the standard Prometheus /metrics HTTP handler.
func MetricsHandler() http.Handler {
	_ = DefaultMetrics()
	return promhttp.Handler()
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// HTTPMetricsMiddleware records low-cardinality request counts and latency histograms.
func HTTPMetricsMiddleware(next http.Handler) http.Handler {
	m := DefaultMetrics()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/metrics" {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		m.HTTPRequestsTotal.WithLabelValues(r.Method, strconv.Itoa(rec.status)).Inc()
		m.HTTPRequestDuration.WithLabelValues(r.Method).Observe(time.Since(start).Seconds())
	})
}
