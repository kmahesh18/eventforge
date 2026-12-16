use std::sync::atomic::{AtomicI64, AtomicU64, Ordering};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::TcpListener;
use tracing::{info, warn};
use tracing_subscriber::EnvFilter;

pub static RUST_ACTIVE_JOBS: AtomicI64 = AtomicI64::new(0);
pub static RUST_JOBS_SUCCEEDED: AtomicU64 = AtomicU64::new(0);
pub static RUST_JOBS_FAILED: AtomicU64 = AtomicU64::new(0);

pub fn init_tracing() {
    let filter = EnvFilter::try_from_default_env().unwrap_or_else(|_| EnvFilter::new("info"));
    let _ = tracing_subscriber::fmt()
        .with_env_filter(filter)
        .json()
        .with_current_span(false)
        .try_init();
}

/// Reads current process resident set size (RSS) in bytes from /proc/self/statm on Linux.
/// Returns 0 on non-Linux systems or if /proc is unavailable.
pub fn current_rss_bytes() -> i64 {
    #[cfg(target_os = "linux")]
    {
        if let Ok(statm) = std::fs::read_to_string("/proc/self/statm") {
            let mut parts = statm.split_whitespace();
            let _total = parts.next();
            if let Some(resident_pages_str) = parts.next() {
                if let Ok(resident_pages) = resident_pages_str.parse::<i64>() {
                    return resident_pages * 4096;
                }
            }
        }
    }
    0
}

/// Formats low-cardinality Prometheus metrics for the Rust worker runtime.
pub fn render_prometheus_metrics() -> String {
    let active = RUST_ACTIVE_JOBS.load(Ordering::Relaxed);
    let succeeded = RUST_JOBS_SUCCEEDED.load(Ordering::Relaxed);
    let failed = RUST_JOBS_FAILED.load(Ordering::Relaxed);
    let rss = current_rss_bytes();

    format!(
        "# HELP eventforge_worker_active_jobs Currently executing jobs per runtime.\n\
         # TYPE eventforge_worker_active_jobs gauge\n\
         eventforge_worker_active_jobs{{runtime=\"rust\"}} {active}\n\
         # HELP eventforge_jobs_completed_total Total jobs completed by runtime and status.\n\
         # TYPE eventforge_jobs_completed_total counter\n\
         eventforge_jobs_completed_total{{job_type=\"all\",runtime=\"rust\",status=\"succeeded\"}} {succeeded}\n\
         eventforge_jobs_completed_total{{job_type=\"all\",runtime=\"rust\",status=\"failed\"}} {failed}\n\
         # HELP process_resident_memory_bytes Resident memory size in bytes.\n\
         # TYPE process_resident_memory_bytes gauge\n\
         process_resident_memory_bytes {rss}\n"
    )
}

/// Spawns a lightweight localhost-only Prometheus `/metrics` HTTP endpoint.
pub fn spawn_metrics_server(addr: String) {
    tokio::spawn(async move {
        let listener = match TcpListener::bind(&addr).await {
            Ok(l) => {
                info!(metrics_addr = %addr, "rust worker prometheus metrics listening");
                l
            }
            Err(err) => {
                warn!(metrics_addr = %addr, error = %err, "metrics server bind skipped");
                return;
            }
        };

        loop {
            let Ok((mut stream, _)) = listener.accept().await else {
                continue;
            };
            tokio::spawn(async move {
                let mut buf = [0u8; 512];
                let _ = stream.read(&mut buf).await;
                let body = render_prometheus_metrics();
                let resp = format!(
                    "HTTP/1.1 200 OK\r\nContent-Type: text/plain; version=0.0.4\r\nContent-Length: {}\r\nConnection: close\r\n\r\n{}",
                    body.len(),
                    body
                );
                let _ = stream.write_all(resp.as_bytes()).await;
            });
        }
    });
}
