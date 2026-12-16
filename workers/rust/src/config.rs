use std::env;
use std::path::PathBuf;
use std::time::Duration;

#[derive(Debug, Clone)]
pub struct WorkerConfig {
    pub worker_id: String,
    pub database_url: String,
    pub rabbitmq_url: String,
    pub rabbitmq_exchange: String,
    pub rabbitmq_dlx: String,
    pub rabbitmq_queue_prefix: String,
    pub rabbitmq_dlq: String,
    pub storage_dir: PathBuf,
    pub concurrency: usize,
    pub prefetch: u16,
    pub rayon_threads: usize,
    pub lease_duration: Duration,
    pub heartbeat_interval: Duration,
    pub reaper_interval: Duration,
    pub default_timeout_secs: i32,
    pub version: String,
}

impl WorkerConfig {
    pub fn from_env() -> anyhow::Result<Self> {
        let host = env::var("HOSTNAME").unwrap_or_else(|_| "local".to_string());
        let worker_id = env::var("WORKER_ID")
            .ok()
            .filter(|s| !s.trim().is_empty())
            .unwrap_or_else(|| format!("rust-worker-{}-{}", host, std::process::id()));

        let database_url = env::var("DATABASE_URL").unwrap_or_else(|_| {
            "postgres://eventforge:eventforge_dev@127.0.0.1:5432/eventforge?sslmode=disable"
                .to_string()
        });
        let rabbitmq_url = env::var("RABBITMQ_URL")
            .unwrap_or_else(|_| "amqp://eventforge:eventforge_dev@127.0.0.1:5672/".to_string());

        let rabbitmq_exchange = env::var("RABBITMQ_EXCHANGE_NAME")
            .unwrap_or_else(|_| "eventforge.exchange".to_string());
        let rabbitmq_queue_prefix =
            env::var("RABBITMQ_QUEUE_NAME").unwrap_or_else(|_| "eventforge.jobs".to_string());
        let rabbitmq_dlx =
            env::var("RABBITMQ_DLX_NAME").unwrap_or_else(|_| format!("{rabbitmq_exchange}.dlx"));
        let rabbitmq_dlq = env::var("RABBITMQ_DLQ_NAME")
            .unwrap_or_else(|_| format!("{rabbitmq_queue_prefix}.dlq"));

        let storage_dir = PathBuf::from(
            env::var("STORAGE_DIR").unwrap_or_else(|_| ".data/artifacts".to_string()),
        );

        let concurrency = env_usize("WORKER_CONCURRENCY", 4).clamp(1, 64);
        let prefetch = env_usize("WORKER_PREFETCH", concurrency.max(2)) as u16;
        // Keep Rayon threads bounded to prevent CPU oversubscription alongside Tokio.
        let default_rayon = std::thread::available_parallelism()
            .map(|n| n.get().min(4))
            .unwrap_or(2);
        let rayon_threads = env_usize("RAYON_THREADS", default_rayon).clamp(1, 16);

        let lease_secs = env_u64("WORKER_LEASE_SECONDS", 30).clamp(5, 300);
        let heartbeat_secs = env_u64("WORKER_HEARTBEAT_SECONDS", 5).clamp(1, 60);
        let reaper_secs = env_u64("WORKER_REAPER_SECONDS", 10).clamp(2, 120);
        let default_timeout_secs = env_usize("JOB_DEFAULT_TIMEOUT_SECONDS", 120) as i32;

        Ok(Self {
            worker_id,
            database_url,
            rabbitmq_url,
            rabbitmq_exchange,
            rabbitmq_dlx,
            rabbitmq_queue_prefix,
            rabbitmq_dlq,
            storage_dir,
            concurrency,
            prefetch,
            rayon_threads,
            lease_duration: Duration::from_secs(lease_secs),
            heartbeat_interval: Duration::from_secs(heartbeat_secs),
            reaper_interval: Duration::from_secs(reaper_secs),
            default_timeout_secs,
            version: env!("CARGO_PKG_VERSION").to_string(),
        })
    }
}

fn env_usize(key: &str, default: usize) -> usize {
    env::var(key)
        .ok()
        .and_then(|v| v.trim().parse::<usize>().ok())
        .unwrap_or(default)
}

fn env_u64(key: &str, default: u64) -> u64 {
    env::var(key)
        .ok()
        .and_then(|v| v.trim().parse::<u64>().ok())
        .unwrap_or(default)
}
