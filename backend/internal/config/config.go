package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds runtime settings shared across EventForge backend binaries.
type Config struct {
	DatabaseURL string
	RabbitMQURL string
	RabbitMgmt  string

	RabbitQueueName    string
	RabbitExchangeName string

	APIHost                 string
	APIPort                 int
	CORSAllowedOrigins      []string
	MaxUploadBytes          int64
	MaxImagePixels          int64
	MaxImageDimension       int
	ArtifactRetentionHr     int
	APIRateLimitRPS         float64
	APIRateLimitBurst       int
	JobSubmitRateLimitRPS   float64
	JobSubmitRateLimitBurst int
	MaxPendingJobs          int64
	MaxBatchFiles           int
	MaxBatchBytes           int64
	DefaultJobTimeoutSec    int

	StorageDir string

	OutboxPollInterval     time.Duration
	OutboxBatchSize        int32
	RetrySchedulerInterval time.Duration

	WorkerID                string
	WorkerConcurrency       int
	WorkerPrefetch          int
	WorkerLeaseDuration     time.Duration
	WorkerHeartbeatInterval time.Duration
	WorkerReaperInterval    time.Duration
	WorkerSupportedTypes    []string

	EnableFailureLab bool

	// Phase 5 optional infrastructure configuration
	ValkeyAddr     string
	ValkeyPassword string
	ValkeyDB       int
	CacheTTL       time.Duration

	KafkaBrokers []string
	KafkaTopic   string

	OTELCollectorEndpoint string
	OTELSampleRatio       float64
	MetricsAddr           string
	GrafanaURL            string
	PrometheusURL         string
	TempoURL              string
	LokiURL               string

	StorageProvider  string // "local" (default) or "s3"
	S3Endpoint       string
	S3Region         string
	S3Bucket         string
	S3AccessKeyID    string
	S3SecretKey      string
	S3ForcePathStyle bool

	QueueProvider string // "rabbitmq" (default) or "sqs"
	SQSEndpoint   string
	SQSRegion     string
	SQSQueueURL   string
	SQSDLQURL     string
	SQSAccessKey  string
	SQSSecretKey  string

	LogLevel  string
	LogFormat string
}

// Load reads configuration from environment variables with safe local defaults.
func Load() Config {
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "localhost"
	}

	return Config{
		DatabaseURL:        getEnv("DATABASE_URL", "postgres://eventforge:eventforge@127.0.0.1:5432/eventforge?sslmode=disable"),
		RabbitMQURL:        getEnv("RABBITMQ_URL", "amqp://eventforge:eventforge@127.0.0.1:5672/"),
		RabbitMgmt:         getEnv("RABBITMQ_MGMT_URL", "http://eventforge:eventforge@127.0.0.1:15672"),
		RabbitQueueName:    getEnv("RABBITMQ_QUEUE_NAME", "eventforge.jobs"),
		RabbitExchangeName: getEnv("RABBITMQ_EXCHANGE_NAME", "eventforge.exchange"),

		APIHost:                 getEnv("API_HOST", "127.0.0.1"),
		APIPort:                 getEnvInt("API_PORT", 8080),
		CORSAllowedOrigins:      getEnvSlice("CORS_ALLOWED_ORIGINS", []string{"http://127.0.0.1:5173", "http://localhost:5173", "http://127.0.0.1:3000", "http://localhost:3000", "http://127.0.0.1:3001", "http://localhost:3001"}),
		MaxUploadBytes:          getEnvInt64("MAX_UPLOAD_BYTES", 25*1024*1024),
		MaxImagePixels:          getEnvInt64("MAX_IMAGE_PIXELS", 40_000_000),
		MaxImageDimension:       getEnvInt("MAX_IMAGE_DIMENSION", 10_000),
		ArtifactRetentionHr:     getEnvInt("ARTIFACT_RETENTION_HOURS", 168),
		APIRateLimitRPS:         getEnvFloat("API_RATE_LIMIT_RPS", 100),
		APIRateLimitBurst:       getEnvInt("API_RATE_LIMIT_BURST", 200),
		JobSubmitRateLimitRPS:   getEnvFloat("JOB_SUBMIT_RATE_LIMIT_RPS", 40),
		JobSubmitRateLimitBurst: getEnvInt("JOB_SUBMIT_RATE_LIMIT_BURST", 80),
		MaxPendingJobs:          getEnvInt64("MAX_PENDING_JOBS", 5000),
		MaxBatchFiles:           getEnvInt("MAX_BATCH_FILES", 100),
		MaxBatchBytes:           getEnvInt64("MAX_BATCH_BYTES", 250*1024*1024),
		DefaultJobTimeoutSec:    getEnvInt("DEFAULT_JOB_TIMEOUT_SECONDS", 120),

		StorageDir: getEnv("STORAGE_DIR", "./.data/artifacts"),

		OutboxPollInterval:     getEnvDuration("OUTBOX_POLL_INTERVAL", 150*time.Millisecond),
		OutboxBatchSize:        int32(getEnvInt("OUTBOX_BATCH_SIZE", 50)),
		RetrySchedulerInterval: getEnvDuration("RETRY_SCHEDULER_INTERVAL", 500*time.Millisecond),

		WorkerID:                getEnv("WORKER_ID", fmt.Sprintf("worker-%s-%d", hostname, os.Getpid())),
		WorkerConcurrency:       getEnvInt("WORKER_CONCURRENCY", 4),
		WorkerPrefetch:          getEnvInt("WORKER_PREFETCH", 4),
		WorkerLeaseDuration:     getEnvDuration("WORKER_LEASE_DURATION", 60*time.Second),
		WorkerHeartbeatInterval: getEnvDuration("WORKER_HEARTBEAT_INTERVAL", 5*time.Second),
		WorkerReaperInterval:    getEnvDuration("WORKER_REAPER_INTERVAL", 10*time.Second),
		WorkerSupportedTypes:    getEnvSlice("WORKER_SUPPORTED_TYPES", nil),

		EnableFailureLab: getEnvBool("ENABLE_FAILURE_LAB", false),

		ValkeyAddr:     getEnv("VALKEY_ADDR", ""),
		ValkeyPassword: getEnv("VALKEY_PASSWORD", ""),
		ValkeyDB:       getEnvInt("VALKEY_DB", 0),
		CacheTTL:       getEnvDuration("CACHE_TTL", 15*time.Second),

		KafkaBrokers: getEnvSlice("KAFKA_BROKERS", nil),
		KafkaTopic:   getEnv("KAFKA_TOPIC", "eventforge.events"),

		OTELCollectorEndpoint: getEnv("OTEL_EXPORTER_OTLP_ENDPOINT", ""),
		OTELSampleRatio:       getEnvFloat("OTEL_TRACES_SAMPLER_ARG", 1.0),
		MetricsAddr:           getEnv("METRICS_ADDR", ""),
		GrafanaURL:            getEnv("GRAFANA_URL", "http://127.0.0.1:3005"),
		PrometheusURL:         getEnv("PROMETHEUS_URL", "http://127.0.0.1:9090"),
		TempoURL:              getEnv("TEMPO_URL", "http://127.0.0.1:3200"),
		LokiURL:               getEnv("LOKI_URL", "http://127.0.0.1:3100"),

		StorageProvider:  strings.ToLower(getEnv("STORAGE_PROVIDER", "local")),
		S3Endpoint:       getEnv("S3_ENDPOINT", "http://127.0.0.1:4566"),
		S3Region:         getEnv("S3_REGION", "us-east-1"),
		S3Bucket:         getEnv("S3_BUCKET", "eventforge-artifacts"),
		S3AccessKeyID:    getEnv("S3_ACCESS_KEY_ID", "test"),
		S3SecretKey:      getEnv("S3_SECRET_ACCESS_KEY", "test"),
		S3ForcePathStyle: getEnvBool("S3_FORCE_PATH_STYLE", true),

		QueueProvider: strings.ToLower(getEnv("QUEUE_PROVIDER", "rabbitmq")),
		SQSEndpoint:   getEnv("SQS_ENDPOINT", "http://127.0.0.1:4566"),
		SQSRegion:     getEnv("SQS_REGION", "us-east-1"),
		SQSQueueURL:   getEnv("SQS_QUEUE_URL", "http://127.0.0.1:4566/000000000000/eventforge-jobs"),
		SQSDLQURL:     getEnv("SQS_DLQ_URL", "http://127.0.0.1:4566/000000000000/eventforge-jobs-dlq"),
		SQSAccessKey:  getEnv("SQS_ACCESS_KEY_ID", "test"),
		SQSSecretKey:  getEnv("SQS_SECRET_ACCESS_KEY", "test"),

		LogLevel:  getEnv("LOG_LEVEL", "info"),
		LogFormat: getEnv("LOG_FORMAT", "text"),
	}
}

func (c Config) APIAddr() string {
	return fmt.Sprintf("%s:%d", c.APIHost, c.APIPort)
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func getEnvInt64(key string, fallback int64) int64 {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return fallback
	}
	return n
}

func getEnvFloat(key string, fallback float64) float64 {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return fallback
	}
	return f
}

func getEnvBool(key string, fallback bool) bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv(key)))
	if v == "" {
		return fallback
	}
	return v == "1" || v == "true" || v == "yes"
}

func getEnvDuration(key string, fallback time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return fallback
	}
	return d
}

func getEnvSlice(key string, fallback []string) []string {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 {
		return fallback
	}
	return out
}
