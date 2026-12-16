use crate::error::HandlerError;
use crate::handlers::{HandlerContext, HandlerOutput};
use serde_json::json;
use sha2::{Digest, Sha256};
use std::io::Read;
use std::sync::atomic::Ordering;
use std::time::Instant;

const STREAM_BUF_SIZE: usize = 64 * 1024;

pub fn run_sha256(ctx: &HandlerContext) -> Result<HandlerOutput, HandlerError> {
    let art = ctx.input_artifact.as_ref().ok_or_else(|| {
        HandlerError::validation(
            "MISSING_INPUT_ARTIFACT",
            "file.checksum requires input_artifact_id",
        )
    })?;

    let start = Instant::now();
    let mut file = ctx.store.open(&art.storage_key)?;
    let mut hasher = Sha256::new();
    let mut buf = [0u8; STREAM_BUF_SIZE];
    let mut total_bytes: u64 = 0;

    loop {
        if ctx.cancelled.load(Ordering::Relaxed) {
            return Err(HandlerError::cancelled(
                "job cancelled during SHA-256 streaming",
            ));
        }
        let n = file.read(&mut buf)?;
        if n == 0 {
            break;
        }
        hasher.update(&buf[..n]);
        total_bytes += n as u64;
    }

    let digest = hex::encode(hasher.finalize());
    let elapsed_ms = start.elapsed().as_millis() as i64;

    Ok(HandlerOutput {
        result: json!({
            "algorithm": "sha256",
            "checksum": digest,
            "file_size_bytes": total_bytes,
            "filename": art.original_filename,
            "processing_ms": elapsed_ms,
            "runtime": "rust"
        }),
        primary_output: None,
        extra_outputs: Vec::new(),
    })
}

pub fn run_blake3(ctx: &HandlerContext) -> Result<HandlerOutput, HandlerError> {
    let art = ctx.input_artifact.as_ref().ok_or_else(|| {
        HandlerError::validation(
            "MISSING_INPUT_ARTIFACT",
            "file.blake3 requires input_artifact_id",
        )
    })?;

    let start = Instant::now();
    let mut file = ctx.store.open(&art.storage_key)?;
    let mut hasher = blake3::Hasher::new();
    let mut buf = [0u8; STREAM_BUF_SIZE];
    let mut total_bytes: u64 = 0;

    loop {
        if ctx.cancelled.load(Ordering::Relaxed) {
            return Err(HandlerError::cancelled(
                "job cancelled during BLAKE3 streaming",
            ));
        }
        let n = file.read(&mut buf)?;
        if n == 0 {
            break;
        }
        hasher.update(&buf[..n]);
        total_bytes += n as u64;
    }

    let digest = hasher.finalize().to_hex().to_string();
    let elapsed_ms = start.elapsed().as_millis() as i64;

    Ok(HandlerOutput {
        result: json!({
            "algorithm": "blake3",
            "checksum": digest,
            "file_size_bytes": total_bytes,
            "filename": art.original_filename,
            "processing_ms": elapsed_ms,
            "runtime": "rust"
        }),
        primary_output: None,
        extra_outputs: Vec::new(),
    })
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::database::ArtifactRecord;
    use crate::storage::LocalStore;
    use std::sync::atomic::AtomicBool;
    use std::sync::Arc;
    use uuid::Uuid;

    #[test]
    fn sha256_and_blake3_match_known_vectors() {
        let dir = tempfile::tempdir().unwrap();
        let store = LocalStore::new(dir.path().to_path_buf()).unwrap();
        let saved = store.save_bytes("txt", b"eventforge-polyglot").unwrap();

        let art = ArtifactRecord {
            id: Uuid::new_v4(),
            kind: "input".into(),
            original_filename: "sample.txt".into(),
            content_type: "text/plain".into(),
            size_bytes: saved.size_bytes,
            sha256: saved.sha256.clone(),
            storage_key: saved.storage_key.clone(),
            metadata: json!({}),
        };

        let ctx = HandlerContext {
            store: store.clone(),
            input_artifact: Some(art),
            extra_artifacts: Vec::new(),
            payload: json!({}),
            cancelled: Arc::new(AtomicBool::new(false)),
        };

        let sha_out = run_sha256(&ctx).unwrap();
        assert_eq!(sha_out.result["checksum"].as_str().unwrap(), saved.sha256);
        assert_eq!(sha_out.result["algorithm"].as_str().unwrap(), "sha256");

        let b3_out = run_blake3(&ctx).unwrap();
        let expected_b3 = blake3::hash(b"eventforge-polyglot").to_hex().to_string();
        assert_eq!(b3_out.result["checksum"].as_str().unwrap(), expected_b3);
        assert_eq!(b3_out.result["algorithm"].as_str().unwrap(), "blake3");
    }
}
