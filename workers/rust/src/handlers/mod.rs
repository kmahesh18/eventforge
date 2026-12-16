pub mod checksum;
pub mod dataset;
pub mod image_ops;

use crate::database::{ArtifactRecord, NewArtifact};
use crate::error::HandlerError;
use crate::storage::LocalStore;
use serde_json::Value;
use std::sync::atomic::AtomicBool;
use std::sync::Arc;

pub const SUPPORTED_JOB_TYPES: &[&str] = &[
    "file.checksum",
    "file.blake3",
    "image.resize",
    "image.convert",
    "image.compress",
    "image.thumbnail",
    "image.transform",
    "dataset.inspect",
];

pub struct HandlerContext {
    pub store: LocalStore,
    pub input_artifact: Option<ArtifactRecord>,
    pub extra_artifacts: Vec<ArtifactRecord>,
    pub payload: Value,
    pub cancelled: Arc<AtomicBool>,
}

pub struct HandlerOutput {
    pub result: Value,
    pub primary_output: Option<NewArtifact>,
    pub extra_outputs: Vec<NewArtifact>,
}

pub fn supported_job_types_vec() -> Vec<String> {
    SUPPORTED_JOB_TYPES
        .iter()
        .map(|s| (*s).to_string())
        .collect()
}

pub fn execute_sync(job_type: &str, ctx: &HandlerContext) -> Result<HandlerOutput, HandlerError> {
    match job_type {
        "file.checksum" => checksum::run_sha256(ctx),
        "file.blake3" => checksum::run_blake3(ctx),
        "image.resize" => image_ops::run_resize(ctx),
        "image.convert" => image_ops::run_convert(ctx),
        "image.compress" => image_ops::run_compress(ctx),
        "image.thumbnail" => image_ops::run_thumbnail(ctx),
        "image.transform" => image_ops::run_transform(ctx),
        "dataset.inspect" => dataset::run_dataset_inspect(ctx),
        other => Err(HandlerError::permanent(
            "UNSUPPORTED_JOB_TYPE",
            format!("Rust worker does not support job type {other}"),
        )),
    }
}
