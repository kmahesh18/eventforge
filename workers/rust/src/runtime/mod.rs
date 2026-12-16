use crate::broker::{run_consumer_loop, IncomingDelivery};
use crate::config::WorkerConfig;
use crate::contracts::RetryPolicy;
use crate::database::{ArtifactRecord, ClaimedJob, Database};
use crate::error::{FailureClass, HandlerError};
use crate::handlers::{execute_sync, supported_job_types_vec, HandlerContext};
use crate::storage::LocalStore;
use crate::telemetry::current_rss_bytes;
use chrono::{Duration as ChronoDuration, Utc};
use std::sync::atomic::{AtomicBool, AtomicI32, Ordering};
use std::sync::Arc;
use std::time::{Duration, Instant};
use tokio::sync::{mpsc, oneshot, watch, Semaphore};
use tracing::{error, info, warn};
use uuid::Uuid;

pub struct WorkerRuntime {
    cfg: WorkerConfig,
    db: Database,
    store: LocalStore,
    rayon_pool: Arc<rayon::ThreadPool>,
    active_jobs: Arc<AtomicI32>,
}

impl WorkerRuntime {
    pub async fn new(cfg: WorkerConfig) -> anyhow::Result<Self> {
        let db = Database::connect(&cfg.database_url, (cfg.concurrency as u32 * 2).max(8)).await?;
        let store = LocalStore::new(cfg.storage_dir.clone())?;
        let rayon_pool = Arc::new(
            rayon::ThreadPoolBuilder::new()
                .num_threads(cfg.rayon_threads)
                .thread_name(|idx| format!("eventforge-rayon-{idx}"))
                .build()?,
        );

        Ok(Self {
            cfg,
            db,
            store,
            rayon_pool,
            active_jobs: Arc::new(AtomicI32::new(0)),
        })
    }

    pub async fn run(self, mut shutdown: watch::Receiver<bool>) -> anyhow::Result<()> {
        let hostname = std::env::var("HOSTNAME").unwrap_or_else(|_| "localhost".to_string());
        let supported = supported_job_types_vec();
        self.db
            .upsert_worker(
                &self.cfg.worker_id,
                &hostname,
                self.cfg.concurrency as i32,
                &supported,
                &self.cfg.version,
                current_rss_bytes(),
            )
            .await?;

        info!(
            worker_id = %self.cfg.worker_id,
            concurrency = self.cfg.concurrency,
            rayon_threads = self.cfg.rayon_threads,
            supported_job_types = ?supported,
            "rust worker registered in postgresql"
        );

        // Heartbeat task
        let hb_db = self.db.clone();
        let hb_id = self.cfg.worker_id.clone();
        let hb_active = self.active_jobs.clone();
        let hb_interval = self.cfg.heartbeat_interval;
        let mut hb_sd = shutdown.clone();
        let hb_handle = tokio::spawn(async move {
            let mut ticker = tokio::time::interval(hb_interval);
            loop {
                tokio::select! {
                    _ = ticker.tick() => {
                        let active = hb_active.load(Ordering::Relaxed);
                        let status = if active > 0 { "busy" } else { "online" };
                        if let Err(e) = hb_db.heartbeat_worker(&hb_id, status, active, current_rss_bytes()).await {
                            warn!(error = %e, "rust worker heartbeat failed");
                        }
                    }
                    _ = hb_sd.changed() => {
                        if *hb_sd.borrow() {
                            break;
                        }
                    }
                }
            }
        });

        // Expired-lease reaper task
        let reap_db = self.db.clone();
        let reap_interval = self.cfg.reaper_interval;
        let mut reap_sd = shutdown.clone();
        let reap_handle = tokio::spawn(async move {
            let mut ticker = tokio::time::interval(reap_interval);
            loop {
                tokio::select! {
                    _ = ticker.tick() => {
                        match reap_db.reap_expired_leases(25).await {
                            Ok(n) if n > 0 => info!(reclaimed = n, "reaped expired job leases"),
                            Ok(_) => {}
                            Err(e) => warn!(error = %e, "expired lease reaper error"),
                        }
                    }
                    _ = reap_sd.changed() => {
                        if *reap_sd.borrow() {
                            break;
                        }
                    }
                }
            }
        });

        // Bounded channel connecting RabbitMQ consumer to the worker dispatcher
        let (tx, mut rx) = mpsc::channel::<IncomingDelivery>((self.cfg.concurrency * 2).max(4));
        let broker_cfg = self.cfg.clone();
        let broker_sd = shutdown.clone();
        let broker_handle = tokio::spawn(async move {
            run_consumer_loop(broker_cfg, tx, broker_sd).await;
        });

        let semaphore = Arc::new(Semaphore::new(self.cfg.concurrency));
        let mut in_flight = tokio::task::JoinSet::new();

        loop {
            tokio::select! {
                biased;
                _ = shutdown.changed() => {
                    if *shutdown.borrow() {
                        info!("rust worker received shutdown signal; draining in-flight jobs");
                        break;
                    }
                }
                maybe_delivery = rx.recv() => {
                    let Some(delivery) = maybe_delivery else {
                        break;
                    };

                    let permit = match semaphore.clone().acquire_owned().await {
                        Ok(p) => p,
                        Err(_) => break,
                    };

                    let db = self.db.clone();
                    let store = self.store.clone();
                    let rayon_pool = self.rayon_pool.clone();
                    let cfg = self.cfg.clone();
                    let active_jobs = self.active_jobs.clone();

                    in_flight.spawn(async move {
                        let _permit = permit;
                        active_jobs.fetch_add(1, Ordering::Relaxed);
                        process_delivery(cfg, db, store, rayon_pool, delivery).await;
                        active_jobs.fetch_sub(1, Ordering::Relaxed);
                    });
                }
            }
        }

        // Wait for in-flight jobs to drain gracefully (up to 15s)
        let drain_deadline = tokio::time::sleep(Duration::from_secs(15));
        tokio::pin!(drain_deadline);
        loop {
            tokio::select! {
                res = in_flight.join_next() => {
                    if res.is_none() {
                        break;
                    }
                }
                _ = &mut drain_deadline => {
                    warn!("shutdown drain deadline reached; aborting remaining tasks");
                    in_flight.abort_all();
                    break;
                }
            }
        }

        hb_handle.abort();
        reap_handle.abort();
        broker_handle.abort();

        let _ = self.db.mark_worker_offline(&self.cfg.worker_id).await;
        info!(worker_id = %self.cfg.worker_id, "rust worker offline");
        Ok(())
    }
}

async fn process_delivery(
    cfg: WorkerConfig,
    db: Database,
    store: LocalStore,
    rayon_pool: Arc<rayon::ThreadPool>,
    delivery: IncomingDelivery,
) {
    let msg = &delivery.message;
    let lease_token = Uuid::new_v4();
    let lease_expires_at = Utc::now()
        + ChronoDuration::from_std(cfg.lease_duration)
            .unwrap_or_else(|_| ChronoDuration::seconds(30));

    let claimed = match db
        .claim_job(
            msg.job_id,
            &cfg.worker_id,
            lease_token,
            lease_expires_at,
            msg.attempt_generation,
        )
        .await
    {
        Ok(Some(c)) => c,
        Ok(None) => {
            // Already claimed, terminal, cancelled, or stale attempt_generation -> safe duplicate ack.
            let _ = delivery.ack().await;
            return;
        }
        Err(e) => {
            error!(job_id = %msg.job_id, error = %e, "claim_job database error; nacking with requeue");
            let _ = delivery.nack(true).await;
            return;
        }
    };

    let (job, attempt_id) = claimed;
    let started = Instant::now();
    let cancelled = Arc::new(AtomicBool::new(false));

    // Spawn lease renewal loop; if lease is lost (e.g. job cancelled), signal cancellation flag.
    let renew_db = db.clone();
    let renew_cancelled = cancelled.clone();
    let renew_job_id = job.id;
    let renew_dur = cfg.lease_duration;
    let renew_interval = (cfg.lease_duration / 3).max(Duration::from_secs(2));
    let renew_handle = tokio::spawn(async move {
        let mut ticker = tokio::time::interval(renew_interval);
        ticker.tick().await;
        loop {
            ticker.tick().await;
            let next_exp = Utc::now()
                + ChronoDuration::from_std(renew_dur)
                    .unwrap_or_else(|_| ChronoDuration::seconds(30));
            match renew_db
                .renew_lease(renew_job_id, lease_token, next_exp)
                .await
            {
                Ok(true) => {}
                Ok(false) => {
                    warn!(job_id = %renew_job_id, "lease lost or job cancelled; signaling handler stop");
                    renew_cancelled.store(true, Ordering::Relaxed);
                    break;
                }
                Err(e) => {
                    warn!(job_id = %renew_job_id, error = %e, "lease renewal db error");
                }
            }
        }
    });

    // Fetch input artifact(s) outside the CPU pool
    let exec_result =
        execute_job_with_timeout(&cfg, &db, &store, &rayon_pool, &job, cancelled.clone()).await;
    renew_handle.abort();

    let duration_ms = started.elapsed().as_millis() as i64;

    match exec_result {
        Ok(output) => {
            let primary_key = output
                .primary_output
                .as_ref()
                .map(|a| a.storage_key.clone());
            let extra_keys: Vec<String> = output
                .extra_outputs
                .iter()
                .map(|a| a.storage_key.clone())
                .collect();

            match db
                .complete_job_success(
                    job.id,
                    attempt_id,
                    &cfg.worker_id,
                    lease_token,
                    output.result,
                    output.primary_output,
                    output.extra_outputs,
                    duration_ms,
                )
                .await
            {
                Ok(true) => {
                    let _ = delivery.ack().await;
                }
                Ok(false) => {
                    // Fenced out! Delete newly created files so no orphaned outputs remain on disk.
                    warn!(job_id = %job.id, "stale rust worker fenced out at completion; cleaning up orphaned artifacts");
                    if let Some(k) = primary_key {
                        let _ = store.delete(&k);
                    }
                    for k in extra_keys {
                        let _ = store.delete(&k);
                    }
                    let _ = delivery.ack().await;
                }
                Err(e) => {
                    error!(job_id = %job.id, error = %e, "complete_job_success db error; nacking with requeue");
                    if let Some(k) = primary_key {
                        let _ = store.delete(&k);
                    }
                    for k in extra_keys {
                        let _ = store.delete(&k);
                    }
                    let _ = delivery.nack(true).await;
                }
            }
        }
        Err(err) => {
            let class = err.failure_class();
            let code = err.code().to_string();
            let message = err.to_string();

            if class == FailureClass::Cancelled {
                // Already cancelled in PostgreSQL; simply ack delivery.
                let _ = delivery.ack().await;
                return;
            }

            let policy = RetryPolicy::from_json_value(&job.retry_policy);
            let can_retry = class.is_retryable() && job.attempt_count < job.max_attempts;

            let db_res = if can_retry {
                let delay = {
                    let mut rng = rand::thread_rng();
                    policy.compute_full_jitter_delay(job.attempt_count, &mut rng)
                };
                let next_retry_at = Utc::now()
                    + ChronoDuration::from_std(delay)
                        .unwrap_or_else(|_| ChronoDuration::seconds(5));
                db.schedule_job_retry(
                    job.id,
                    attempt_id,
                    &cfg.worker_id,
                    lease_token,
                    next_retry_at,
                    class,
                    &code,
                    &message,
                    duration_ms,
                )
                .await
            } else {
                db.dead_letter_job(
                    &job,
                    attempt_id,
                    &cfg.worker_id,
                    lease_token,
                    class,
                    &code,
                    &message,
                    duration_ms,
                )
                .await
            };

            match db_res {
                Ok(_) => {
                    let _ = delivery.ack().await;
                }
                Err(e) => {
                    error!(job_id = %job.id, error = %e, "failed to persist failure state; nacking with requeue");
                    let _ = delivery.nack(true).await;
                }
            }
        }
    }
}

async fn execute_job_with_timeout(
    cfg: &WorkerConfig,
    db: &Database,
    store: &LocalStore,
    rayon_pool: &Arc<rayon::ThreadPool>,
    job: &ClaimedJob,
    cancelled: Arc<AtomicBool>,
) -> Result<crate::handlers::HandlerOutput, HandlerError> {
    let input_artifact = if let Some(art_id) = job.input_artifact_id {
        match db.get_artifact(art_id).await {
            Ok(Some(a)) => Some(a),
            Ok(None) => {
                return Err(HandlerError::permanent(
                    "INPUT_ARTIFACT_NOT_FOUND",
                    format!("input artifact {art_id} does not exist"),
                ))
            }
            Err(e) => {
                return Err(HandlerError::transient(
                    "ARTIFACT_LOOKUP_FAILED",
                    format!("failed to load artifact {art_id}: {e}"),
                ))
            }
        }
    } else {
        None
    };

    let mut extra_artifacts: Vec<ArtifactRecord> = Vec::new();
    if job.r#type == "dataset.inspect" {
        if let Some(arr) = job.payload.get("artifact_ids").and_then(|v| v.as_array()) {
            for v in arr {
                if let Some(id_str) = v.as_str() {
                    if let Ok(id) = Uuid::parse_str(id_str) {
                        if let Ok(Some(art)) = db.get_artifact(id).await {
                            extra_artifacts.push(art);
                        }
                    }
                }
            }
        }
    }

    let timeout_secs = if job.timeout_seconds > 0 {
        job.timeout_seconds as u64
    } else {
        cfg.default_timeout_secs.max(5) as u64
    };

    let job_type = job.r#type.clone();
    let payload = job.payload.clone();
    let store_clone = store.clone();
    let cancel_for_rayon = cancelled.clone();

    // Offload CPU-bound handler onto bounded Rayon thread pool so Tokio's async executor stays responsive.
    let (res_tx, res_rx) = oneshot::channel();
    rayon_pool.spawn(move || {
        let ctx = HandlerContext {
            store: store_clone,
            input_artifact,
            extra_artifacts,
            payload,
            cancelled: cancel_for_rayon,
        };
        let out = execute_sync(&job_type, &ctx);
        let _ = res_tx.send(out);
    });

    match tokio::time::timeout(Duration::from_secs(timeout_secs), res_rx).await {
        Ok(Ok(handler_res)) => handler_res,
        Ok(Err(_)) => Err(HandlerError::transient(
            "WORKER_POOL_DROPPED",
            "rayon execution channel closed",
        )),
        Err(_) => {
            cancelled.store(true, Ordering::Relaxed);
            Err(HandlerError::timeout(format!(
                "job exceeded execution deadline of {timeout_secs}s"
            )))
        }
    }
}
