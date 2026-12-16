use crate::contracts::{resolve_effective_runtime, routing_key_for_runtime_and_priority};
use crate::error::FailureClass;
use chrono::{DateTime, Utc};
use serde_json::Value;
use sqlx::postgres::PgPoolOptions;
use sqlx::{FromRow, PgPool};
use std::time::Duration;
use uuid::Uuid;

#[derive(Debug, Clone, FromRow)]
pub struct ClaimedJob {
    pub id: Uuid,
    pub r#type: String,
    pub status: String,
    pub priority: i32,
    pub payload: Value,
    pub input_artifact_id: Option<Uuid>,
    pub attempt_count: i32,
    pub max_attempts: i32,
    pub attempt_generation: i32,
    pub retry_policy: Value,
    pub timeout_seconds: i32,
    pub requested_runtime: String,
    pub batch_id: Option<Uuid>,
}

#[derive(Debug, Clone, FromRow)]
pub struct ArtifactRecord {
    pub id: Uuid,
    pub kind: String,
    pub original_filename: String,
    pub content_type: String,
    #[sqlx(rename = "byte_size")]
    pub size_bytes: i64,
    pub sha256: String,
    pub storage_key: String,
    pub metadata: Value,
}

#[derive(Debug, Clone)]
pub struct NewArtifact {
    pub id: Uuid,
    pub kind: String,
    pub original_filename: String,
    pub content_type: String,
    pub size_bytes: i64,
    pub sha256: String,
    pub storage_key: String,
    pub metadata: Value,
    pub expires_at: DateTime<Utc>,
}

#[derive(Clone)]
pub struct Database {
    pool: PgPool,
}

impl Database {
    pub async fn connect(url: &str, max_conns: u32) -> anyhow::Result<Self> {
        let pool = PgPoolOptions::new()
            .max_connections(max_conns.max(4))
            .min_connections(2)
            .acquire_timeout(Duration::from_secs(10))
            .connect(url)
            .await?;
        Ok(Self { pool })
    }

    pub fn pool(&self) -> &PgPool {
        &self.pool
    }

    pub async fn upsert_worker(
        &self,
        worker_id: &str,
        hostname: &str,
        concurrency: i32,
        supported_types: &[String],
        version: &str,
        rss_bytes: i64,
    ) -> sqlx::Result<()> {
        sqlx::query(
            r#"
            INSERT INTO workers (
                id, hostname, runtime, version, concurrency, supported_types,
                status, current_jobs, memory_rss_bytes, cpu_percent,
                started_at, last_heartbeat_at, updated_at
            )
            VALUES ($1, $2, 'rust', $5, $3, $4, 'online', 0, $6, 0, NOW(), NOW(), NOW())
            ON CONFLICT (id) DO UPDATE SET
                hostname = EXCLUDED.hostname,
                runtime = 'rust',
                version = EXCLUDED.version,
                concurrency = EXCLUDED.concurrency,
                supported_types = EXCLUDED.supported_types,
                status = 'online',
                current_jobs = 0,
                memory_rss_bytes = EXCLUDED.memory_rss_bytes,
                last_heartbeat_at = NOW(),
                updated_at = NOW()
            "#,
        )
        .bind(worker_id)
        .bind(hostname)
        .bind(concurrency)
        .bind(supported_types)
        .bind(version)
        .bind(rss_bytes)
        .execute(&self.pool)
        .await?;
        Ok(())
    }

    pub async fn heartbeat_worker(
        &self,
        worker_id: &str,
        status: &str,
        current_jobs: i32,
        rss_bytes: i64,
    ) -> sqlx::Result<()> {
        sqlx::query(
            r#"
            UPDATE workers
            SET status = $2,
                current_jobs = $3,
                memory_rss_bytes = $4,
                last_heartbeat_at = NOW(),
                updated_at = NOW()
            WHERE id = $1
            "#,
        )
        .bind(worker_id)
        .bind(status)
        .bind(current_jobs)
        .bind(rss_bytes)
        .execute(&self.pool)
        .await?;
        Ok(())
    }

    pub async fn mark_worker_offline(&self, worker_id: &str) -> sqlx::Result<()> {
        sqlx::query(
            "UPDATE workers SET status = 'offline', current_jobs = 0, updated_at = NOW() WHERE id = $1",
        )
        .bind(worker_id)
        .execute(&self.pool)
        .await?;
        Ok(())
    }

    /// Atomically claims a job if it is in pending/queued state and matches attempt_generation.
    /// Stamps executed_runtime = 'rust' and creates a job_attempts row + job.claimed event.
    pub async fn claim_job(
        &self,
        job_id: Uuid,
        worker_id: &str,
        lease_token: Uuid,
        lease_expires_at: DateTime<Utc>,
        expected_generation: i32,
    ) -> sqlx::Result<Option<(ClaimedJob, Uuid)>> {
        let mut tx = self.pool.begin().await?;

        let claimed = sqlx::query_as::<_, ClaimedJob>(
            r#"
            UPDATE jobs
            SET status = 'running',
                assigned_worker = $2,
                lease_token = $3,
                lease_expires_at = $4,
                started_at = COALESCE(started_at, NOW()),
                attempt_count = attempt_count + 1,
                executed_runtime = 'rust',
                updated_at = NOW()
            WHERE id = $1
              AND status IN ('pending', 'queued')
              AND ($5 = 0 OR attempt_generation = $5)
            RETURNING
                id, type, status, priority, payload, input_artifact_id,
                attempt_count, max_attempts, attempt_generation, retry_policy,
                timeout_seconds, requested_runtime, batch_id
            "#,
        )
        .bind(job_id)
        .bind(worker_id)
        .bind(lease_token)
        .bind(lease_expires_at)
        .bind(expected_generation)
        .fetch_optional(&mut *tx)
        .await?;

        let Some(job) = claimed else {
            tx.rollback().await?;
            return Ok(None);
        };

        let attempt_id = Uuid::new_v4();
        sqlx::query(
            r#"
            INSERT INTO job_attempts (id, job_id, attempt_number, worker_id, lease_token, status, started_at)
            VALUES ($1, $2, $3, $4, $5, 'running', NOW())
            "#,
        )
        .bind(attempt_id)
        .bind(job.id)
        .bind(job.attempt_count)
        .bind(worker_id)
        .bind(lease_token)
        .execute(&mut *tx)
        .await?;

        let ev_data = serde_json::json!({
            "worker_id": worker_id,
            "runtime": "rust",
            "attempt": job.attempt_count,
            "attempt_generation": job.attempt_generation
        });
        sqlx::query(
            r#"
            INSERT INTO job_events (job_id, event_type, status, message, data)
            VALUES ($1, 'job.claimed', 'running', $2, $3)
            "#,
        )
        .bind(job.id)
        .bind(format!(
            "Claimed by Rust worker {} (attempt {}/{})",
            worker_id, job.attempt_count, job.max_attempts
        ))
        .bind(ev_data)
        .execute(&mut *tx)
        .await?;

        tx.commit().await?;
        Ok(Some((job, attempt_id)))
    }

    /// Renews the active lease. Returns false if the job was cancelled or stolen by another worker.
    pub async fn renew_lease(
        &self,
        job_id: Uuid,
        lease_token: Uuid,
        new_expiry: DateTime<Utc>,
    ) -> sqlx::Result<bool> {
        let res = sqlx::query(
            r#"
            UPDATE jobs
            SET lease_expires_at = $3, updated_at = NOW()
            WHERE id = $1 AND status = 'running' AND lease_token = $2
            "#,
        )
        .bind(job_id)
        .bind(lease_token)
        .bind(new_expiry)
        .execute(&self.pool)
        .await?;
        Ok(res.rows_affected() > 0)
    }

    pub async fn insert_progress_event(
        &self,
        job_id: Uuid,
        message: &str,
        data: Value,
    ) -> sqlx::Result<()> {
        sqlx::query(
            r#"
            INSERT INTO job_events (job_id, event_type, status, message, data)
            VALUES ($1, 'job.progress', 'running', $2, $3)
            "#,
        )
        .bind(job_id)
        .bind(message)
        .bind(data)
        .execute(&self.pool)
        .await?;
        Ok(())
    }

    pub async fn get_artifact(&self, id: Uuid) -> sqlx::Result<Option<ArtifactRecord>> {
        sqlx::query_as::<_, ArtifactRecord>(
            r#"
            SELECT id, kind, original_filename, content_type, byte_size, sha256, storage_key, metadata
            FROM artifacts
            WHERE id = $1
            "#,
        )
        .bind(id)
        .fetch_optional(&self.pool)
        .await
    }

    /// Fenced finalization for a succeeded job. Returns Ok(false) if the lease was lost!
    #[allow(clippy::too_many_arguments)]
    pub async fn complete_job_success(
        &self,
        job_id: Uuid,
        attempt_id: Uuid,
        worker_id: &str,
        lease_token: Uuid,
        result: Value,
        primary_output: Option<NewArtifact>,
        extra_outputs: Vec<NewArtifact>,
        duration_ms: i64,
    ) -> sqlx::Result<bool> {
        let mut tx = self.pool.begin().await?;

        let mut output_artifact_id: Option<Uuid> = None;
        if let Some(ref art) = primary_output {
            insert_artifact_tx(&mut tx, art).await?;
            output_artifact_id = Some(art.id);
        }
        for art in &extra_outputs {
            insert_artifact_tx(&mut tx, art).await?;
        }

        let updated = sqlx::query(
            r#"
            UPDATE jobs
            SET status = 'succeeded',
                result = $3,
                output_artifact_id = $4,
                completed_at = NOW(),
                lease_token = NULL,
                lease_expires_at = NULL,
                next_retry_at = NULL,
                failure_class = NULL,
                error_code = NULL,
                error_message = NULL,
                updated_at = NOW()
            WHERE id = $1 AND status = 'running' AND lease_token = $2
            "#,
        )
        .bind(job_id)
        .bind(lease_token)
        .bind(&result)
        .bind(output_artifact_id)
        .execute(&mut *tx)
        .await?;

        if updated.rows_affected() == 0 {
            tx.rollback().await?;
            return Ok(false);
        }

        sqlx::query(
            r#"
            UPDATE job_attempts
            SET status = 'succeeded', finished_at = NOW(), duration_ms = $2
            WHERE id = $1
            "#,
        )
        .bind(attempt_id)
        .bind(duration_ms)
        .execute(&mut *tx)
        .await?;

        let ev_data = serde_json::json!({
            "worker_id": worker_id,
            "runtime": "rust",
            "duration_ms": duration_ms,
            "output_artifact_id": output_artifact_id
        });
        sqlx::query(
            r#"
            INSERT INTO job_events (job_id, event_type, status, message, data)
            VALUES ($1, 'job.succeeded', 'succeeded', $2, $3)
            "#,
        )
        .bind(job_id)
        .bind(format!(
            "Completed in {}ms on Rust worker {}",
            duration_ms, worker_id
        ))
        .bind(ev_data)
        .execute(&mut *tx)
        .await?;

        sqlx::query(
            "UPDATE workers SET jobs_completed = jobs_completed + 1, updated_at = NOW() WHERE id = $1",
        )
        .bind(worker_id)
        .execute(&mut *tx)
        .await?;

        tx.commit().await?;
        Ok(true)
    }

    /// Fenced transition into retry_wait with durable next_retry_at timestamp.
    #[allow(clippy::too_many_arguments)]
    pub async fn schedule_job_retry(
        &self,
        job_id: Uuid,
        attempt_id: Uuid,
        worker_id: &str,
        lease_token: Uuid,
        next_retry_at: DateTime<Utc>,
        failure_class: FailureClass,
        error_code: &str,
        error_message: &str,
        duration_ms: i64,
    ) -> sqlx::Result<bool> {
        let mut tx = self.pool.begin().await?;

        let updated = sqlx::query(
            r#"
            UPDATE jobs
            SET status = 'retry_wait',
                next_retry_at = $3,
                failure_class = $4,
                error_code = $5,
                error_message = $6,
                lease_token = NULL,
                lease_expires_at = NULL,
                updated_at = NOW()
            WHERE id = $1 AND status = 'running' AND lease_token = $2
            "#,
        )
        .bind(job_id)
        .bind(lease_token)
        .bind(next_retry_at)
        .bind(failure_class.as_str())
        .bind(error_code)
        .bind(error_message)
        .execute(&mut *tx)
        .await?;

        if updated.rows_affected() == 0 {
            tx.rollback().await?;
            return Ok(false);
        }

        sqlx::query(
            r#"
            UPDATE job_attempts
            SET status = 'failed', finished_at = NOW(), duration_ms = $2,
                error_code = $3, error_message = $4
            WHERE id = $1
            "#,
        )
        .bind(attempt_id)
        .bind(duration_ms)
        .bind(error_code)
        .bind(error_message)
        .execute(&mut *tx)
        .await?;

        let ev_data = serde_json::json!({
            "worker_id": worker_id,
            "runtime": "rust",
            "failure_class": failure_class.as_str(),
            "error_code": error_code,
            "next_retry_at": next_retry_at
        });
        sqlx::query(
            r#"
            INSERT INTO job_events (job_id, event_type, status, message, data)
            VALUES ($1, 'job.retry_scheduled', 'retry_wait', $2, $3)
            "#,
        )
        .bind(job_id)
        .bind(format!(
            "Retry scheduled ({}): {}",
            error_code, error_message
        ))
        .bind(ev_data)
        .execute(&mut *tx)
        .await?;

        sqlx::query(
            "UPDATE workers SET jobs_failed = jobs_failed + 1, updated_at = NOW() WHERE id = $1",
        )
        .bind(worker_id)
        .execute(&mut *tx)
        .await?;

        tx.commit().await?;
        Ok(true)
    }

    /// Fenced transition into dead_lettered with durable dead_letters ledger entry.
    #[allow(clippy::too_many_arguments)]
    pub async fn dead_letter_job(
        &self,
        job: &ClaimedJob,
        attempt_id: Uuid,
        worker_id: &str,
        lease_token: Uuid,
        failure_class: FailureClass,
        error_code: &str,
        error_message: &str,
        duration_ms: i64,
    ) -> sqlx::Result<bool> {
        let mut tx = self.pool.begin().await?;

        let updated = sqlx::query(
            r#"
            UPDATE jobs
            SET status = 'dead_lettered',
                failure_class = $3,
                error_code = $4,
                error_message = $5,
                dead_lettered_at = NOW(),
                completed_at = NOW(),
                lease_token = NULL,
                lease_expires_at = NULL,
                next_retry_at = NULL,
                updated_at = NOW()
            WHERE id = $1 AND status = 'running' AND lease_token = $2
            "#,
        )
        .bind(job.id)
        .bind(lease_token)
        .bind(failure_class.as_str())
        .bind(error_code)
        .bind(error_message)
        .execute(&mut *tx)
        .await?;

        if updated.rows_affected() == 0 {
            tx.rollback().await?;
            return Ok(false);
        }

        sqlx::query(
            r#"
            UPDATE job_attempts
            SET status = 'failed', finished_at = NOW(), duration_ms = $2,
                error_code = $3, error_message = $4
            WHERE id = $1
            "#,
        )
        .bind(attempt_id)
        .bind(duration_ms)
        .bind(error_code)
        .bind(error_message)
        .execute(&mut *tx)
        .await?;

        sqlx::query(
            r#"
            INSERT INTO dead_letters (
                id, job_id, job_type, failure_class, error_code, error_message,
                attempt_count, payload, input_artifact_id
            )
            VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
            ON CONFLICT (job_id) DO NOTHING
            "#,
        )
        .bind(Uuid::new_v4())
        .bind(job.id)
        .bind(&job.r#type)
        .bind(failure_class.as_str())
        .bind(error_code)
        .bind(error_message)
        .bind(job.attempt_count)
        .bind(&job.payload)
        .bind(job.input_artifact_id)
        .execute(&mut *tx)
        .await?;

        let ev_data = serde_json::json!({
            "worker_id": worker_id,
            "runtime": "rust",
            "failure_class": failure_class.as_str(),
            "error_code": error_code
        });
        sqlx::query(
            r#"
            INSERT INTO job_events (job_id, event_type, status, message, data)
            VALUES ($1, 'job.dead_lettered', 'dead_lettered', $2, $3)
            "#,
        )
        .bind(job.id)
        .bind(format!("Dead-lettered ({}): {}", error_code, error_message))
        .bind(ev_data)
        .execute(&mut *tx)
        .await?;

        sqlx::query(
            "UPDATE workers SET jobs_failed = jobs_failed + 1, updated_at = NOW() WHERE id = $1",
        )
        .bind(worker_id)
        .execute(&mut *tx)
        .await?;

        tx.commit().await?;
        Ok(true)
    }

    /// Reaps abandoned running jobs whose leases expired, using atomic FOR UPDATE SKIP LOCKED.
    pub async fn reap_expired_leases(&self, batch_size: i64) -> sqlx::Result<usize> {
        let mut tx = self.pool.begin().await?;

        let expired = sqlx::query_as::<_, ClaimedJob>(
            r#"
            SELECT
                id, type, status, priority, payload, input_artifact_id,
                attempt_count, max_attempts, attempt_generation, retry_policy,
                timeout_seconds, requested_runtime, batch_id
            FROM jobs
            WHERE status = 'running' AND lease_expires_at < NOW()
            ORDER BY lease_expires_at ASC
            LIMIT $1
            FOR UPDATE SKIP LOCKED
            "#,
        )
        .bind(batch_size)
        .fetch_all(&mut *tx)
        .await?;

        if expired.is_empty() {
            tx.rollback().await?;
            return Ok(0);
        }

        let count = expired.len();
        for job in expired {
            if job.attempt_count < job.max_attempts {
                let next_gen = job.attempt_generation + 1;
                sqlx::query(
                    r#"
                    UPDATE jobs
                    SET status = 'pending',
                        assigned_worker = NULL,
                        lease_token = NULL,
                        lease_expires_at = NULL,
                        attempt_generation = $2,
                        failure_class = 'worker_lost',
                        updated_at = NOW()
                    WHERE id = $1
                    "#,
                )
                .bind(job.id)
                .bind(next_gen)
                .execute(&mut *tx)
                .await?;

                let effective_rt = resolve_effective_runtime(&job.r#type, &job.requested_runtime);
                let routing_key = routing_key_for_runtime_and_priority(effective_rt, job.priority);
                let wire = serde_json::json!({
                    "schema_version": 2,
                    "job_id": job.id,
                    "job_type": job.r#type,
                    "priority": job.priority,
                    "requested_runtime": job.requested_runtime,
                    "attempt_generation": next_gen,
                    "enqueued_at": Utc::now(),
                });

                sqlx::query(
                    r#"
                    INSERT INTO outbox_events (job_id, event_type, routing_key, payload)
                    VALUES ($1, 'job.dispatch', $2, $3)
                    "#,
                )
                .bind(job.id)
                .bind(routing_key)
                .bind(wire)
                .execute(&mut *tx)
                .await?;

                sqlx::query(
                    r#"
                    INSERT INTO job_events (job_id, event_type, status, message, data)
                    VALUES ($1, 'job.reclaimed', 'pending', 'Lease expired; reclaimed for redelivery', $2)
                    "#,
                )
                .bind(job.id)
                .bind(serde_json::json!({"attempt_generation": next_gen}))
                .execute(&mut *tx)
                .await?;
            } else {
                sqlx::query(
                    r#"
                    UPDATE jobs
                    SET status = 'dead_lettered',
                        failure_class = 'worker_lost',
                        error_code = 'WORKER_LEASE_EXPIRED',
                        error_message = 'Worker lease expired after max attempts',
                        dead_lettered_at = NOW(),
                        completed_at = NOW(),
                        lease_token = NULL,
                        lease_expires_at = NULL,
                        updated_at = NOW()
                    WHERE id = $1
                    "#,
                )
                .bind(job.id)
                .execute(&mut *tx)
                .await?;

                sqlx::query(
                    r#"
                    INSERT INTO dead_letters (
                        id, job_id, job_type, failure_class, error_code, error_message,
                        attempt_count, payload, input_artifact_id
                    )
                    VALUES ($1, $2, $3, 'worker_lost', 'WORKER_LEASE_EXPIRED', 'Worker lease expired after max attempts', $4, $5, $6)
                    ON CONFLICT (job_id) DO NOTHING
                    "#,
                )
                .bind(Uuid::new_v4())
                .bind(job.id)
                .bind(&job.r#type)
                .bind(job.attempt_count)
                .bind(&job.payload)
                .bind(job.input_artifact_id)
                .execute(&mut *tx)
                .await?;
            }
        }

        tx.commit().await?;
        Ok(count)
    }
}

async fn insert_artifact_tx(
    tx: &mut sqlx::Transaction<'_, sqlx::Postgres>,
    art: &NewArtifact,
) -> sqlx::Result<()> {
    sqlx::query(
        r#"
        INSERT INTO artifacts (
            id, kind, original_filename, content_type, byte_size,
            sha256, storage_key, metadata, expires_at
        )
        VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
        "#,
    )
    .bind(art.id)
    .bind(&art.kind)
    .bind(&art.original_filename)
    .bind(&art.content_type)
    .bind(art.size_bytes)
    .bind(&art.sha256)
    .bind(&art.storage_key)
    .bind(&art.metadata)
    .bind(art.expires_at)
    .execute(&mut **tx)
    .await?;
    Ok(())
}
