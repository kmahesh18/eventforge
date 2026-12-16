use eventforge_rust_worker::config::WorkerConfig;
use eventforge_rust_worker::runtime::WorkerRuntime;
use eventforge_rust_worker::telemetry::{init_tracing, spawn_metrics_server};
use tokio::sync::watch;
use tracing::{error, info};

#[tokio::main]
async fn main() -> anyhow::Result<()> {
    init_tracing();

    let metrics_addr =
        std::env::var("METRICS_ADDR").unwrap_or_else(|_| "127.0.0.1:9103".to_string());
    spawn_metrics_server(metrics_addr);

    let cfg = WorkerConfig::from_env()?;
    info!(
        worker_id = %cfg.worker_id,
        version = %cfg.version,
        concurrency = cfg.concurrency,
        rayon_threads = cfg.rayon_threads,
        "starting eventforge rust worker"
    );

    let (sd_tx, sd_rx) = watch::channel(false);

    // Listen for SIGINT / SIGTERM for graceful drain
    tokio::spawn(async move {
        let ctrl_c = async {
            let _ = tokio::signal::ctrl_c().await;
        };
        #[cfg(unix)]
        let terminate = async {
            if let Ok(mut sig) =
                tokio::signal::unix::signal(tokio::signal::unix::SignalKind::terminate())
            {
                sig.recv().await;
            }
        };
        #[cfg(not(unix))]
        let terminate = std::future::pending::<()>();

        tokio::select! {
            _ = ctrl_c => {}
            _ = terminate => {}
        }
        let _ = sd_tx.send(true);
    });

    let runtime = WorkerRuntime::new(cfg).await?;
    if let Err(err) = runtime.run(sd_rx).await {
        error!(error = %err, "rust worker exited with error");
        return Err(err);
    }

    Ok(())
}
