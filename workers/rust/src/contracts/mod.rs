use chrono::{DateTime, Utc};
use rand::Rng;
use serde::{Deserialize, Serialize};
use std::time::Duration;
use uuid::Uuid;

/// Language-neutral RabbitMQ wire contract (contracts/job-message/v2.schema.json).
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct JobMessage {
    pub schema_version: i32,
    pub job_id: Uuid,
    pub job_type: String,
    #[serde(default = "default_priority")]
    pub priority: i32,
    #[serde(default = "default_runtime")]
    pub requested_runtime: String,
    #[serde(default = "default_attempt_generation")]
    pub attempt_generation: i32,
    #[serde(default)]
    pub outbox_id: i64,
    #[serde(default)]
    pub traceparent: Option<String>,
    pub enqueued_at: DateTime<Utc>,
}

impl JobMessage {
    /// Extracts the 32-hex W3C trace ID from a standard `00-<trace_id>-<span_id>-<flags>` traceparent.
    pub fn trace_id(&self) -> Option<&str> {
        let tp = self.traceparent.as_deref()?;
        let mut parts = tp.split('-');
        let _ver = parts.next()?;
        let tid = parts.next()?;
        if tid.len() == 32 && tid.chars().all(|c| c.is_ascii_hexdigit()) {
            Some(tid)
        } else {
            None
        }
    }
}

fn default_priority() -> i32 {
    1
}

fn default_runtime() -> String {
    "auto".to_string()
}

fn default_attempt_generation() -> i32 {
    1
}

/// Execution result payload stored in PostgreSQL jobs.result (contracts/execution-results/v1.schema.json).
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct ExecutionResultEnvelope {
    pub executed_runtime: String,
    pub processing_ms: i64,
    #[serde(flatten)]
    pub fields: serde_json::Map<String, serde_json::Value>,
}

/// Retry policy matching Go's backend/internal/retry/policy.go.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct RetryPolicy {
    #[serde(default = "default_max_attempts")]
    pub max_attempts: i32,
    #[serde(default = "default_initial_delay_ms")]
    pub initial_delay_ms: i64,
    #[serde(default = "default_max_delay_ms")]
    pub max_delay_ms: i64,
    #[serde(default = "default_backoff_multiplier")]
    pub backoff_multiplier: f64,
}

fn default_max_attempts() -> i32 {
    5
}
fn default_initial_delay_ms() -> i64 {
    2000
}
fn default_max_delay_ms() -> i64 {
    60000
}
fn default_backoff_multiplier() -> f64 {
    2.0
}

impl Default for RetryPolicy {
    fn default() -> Self {
        Self {
            max_attempts: default_max_attempts(),
            initial_delay_ms: default_initial_delay_ms(),
            max_delay_ms: default_max_delay_ms(),
            backoff_multiplier: default_backoff_multiplier(),
        }
    }
}

impl RetryPolicy {
    pub fn from_json_value(val: &serde_json::Value) -> Self {
        serde_json::from_value::<Self>(val.clone()).unwrap_or_default()
    }

    /// Full jitter exponential backoff: random in [0, min(max_delay, initial * mult^(attempt-1))].
    pub fn compute_full_jitter_delay<R: Rng>(&self, attempt_number: i32, rng: &mut R) -> Duration {
        let exp = (attempt_number.max(1) - 1).min(20);
        let raw = (self.initial_delay_ms as f64) * self.backoff_multiplier.powi(exp);
        let cap = raw.min(self.max_delay_ms as f64).max(100.0);
        let jittered = rng.gen_range(0.0..=cap);
        Duration::from_millis(jittered.round() as u64)
    }
}

pub fn priority_name(priority: i32) -> &'static str {
    match priority {
        0 => "low",
        2 => "high",
        3 => "critical",
        _ => "normal",
    }
}

pub fn routing_key_for_runtime_and_priority(effective_runtime: &str, priority: i32) -> String {
    let p = priority_name(priority);
    match effective_runtime {
        "go" => format!("jobs.dispatch.go.{p}"),
        "rust" => format!("jobs.dispatch.rust.{p}"),
        _ => format!("jobs.dispatch.{p}"),
    }
}

pub fn resolve_effective_runtime(job_type: &str, requested_runtime: &str) -> &'static str {
    match requested_runtime {
        "go" => "go",
        "rust" => "rust",
        _ => match job_type {
            "csv.analyze" | "archive.zip" | "debug.chaos" => "go",
            "image.thumbnail" | "image.transform" | "file.blake3" | "dataset.inspect" => "rust",
            _ => "auto",
        },
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use rand::rngs::StdRng;
    use rand::SeedableRng;
    use std::path::PathBuf;

    #[test]
    fn decodes_shared_job_message_v2_fixture() {
        let path = PathBuf::from(env!("CARGO_MANIFEST_DIR"))
            .join("../../contracts/examples/job_message_v2.json");
        let raw = std::fs::read_to_string(&path).expect("read shared job_message_v2.json");
        let msg: JobMessage = serde_json::from_str(&raw).expect("decode JobMessage");
        assert_eq!(msg.schema_version, 2);
        assert_eq!(msg.job_type, "image.resize");
        assert_eq!(msg.priority, 2);
        assert_eq!(msg.requested_runtime, "rust");
        assert_eq!(msg.attempt_generation, 1);

        // Round-trip
        let encoded = serde_json::to_string(&msg).expect("encode");
        let decoded: JobMessage = serde_json::from_str(&encoded).expect("re-decode");
        assert_eq!(decoded, msg);
    }

    #[test]
    fn decodes_shared_execution_result_v1_fixture() {
        let path = PathBuf::from(env!("CARGO_MANIFEST_DIR"))
            .join("../../contracts/examples/execution_result_v1.json");
        let raw = std::fs::read_to_string(&path).expect("read shared execution_result_v1.json");
        let env: ExecutionResultEnvelope =
            serde_json::from_str(&raw).expect("decode ExecutionResultEnvelope");
        assert_eq!(env.executed_runtime, "rust");
        assert!(env.processing_ms >= 0);
        assert_eq!(
            env.fields.get("algorithm").and_then(|v| v.as_str()),
            Some("sha256")
        );
    }

    #[test]
    fn full_jitter_stays_within_bounds() {
        let policy = RetryPolicy::default();
        let mut rng = StdRng::seed_from_u64(42);
        for attempt in 1..=6 {
            let d = policy.compute_full_jitter_delay(attempt, &mut rng);
            assert!(d.as_millis() <= policy.max_delay_ms as u128);
        }
    }
}
