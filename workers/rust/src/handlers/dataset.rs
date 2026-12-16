use crate::database::NewArtifact;
use crate::error::HandlerError;
use crate::handlers::{HandlerContext, HandlerOutput};
use chrono::{Duration as ChronoDuration, Utc};
use image::{GenericImageView, ImageFormat, ImageReader};
use serde::{Deserialize, Serialize};
use serde_json::json;
use std::collections::BTreeMap;
use std::io::{BufReader, Read};
use std::sync::atomic::Ordering;
use std::time::Instant;
use uuid::Uuid;

#[derive(Deserialize)]
struct DatasetInspectPayload {
    #[serde(default)]
    compute_rgb_stats: bool,
}

#[derive(Serialize)]
struct InspectedFileRow {
    artifact_id: String,
    filename: String,
    size_bytes: i64,
    format: String,
    supported: bool,
    corrupted: bool,
    width: Option<u32>,
    height: Option<u32>,
    blake3: String,
    rgb_mean: Option<[f64; 3]>,
    error: Option<String>,
}

/// Bounded-memory dataset inspector: processes each image artifact one at a time,
/// never loading the whole dataset into RAM, and emits downloadable JSON + CSV manifests.
pub fn run_dataset_inspect(ctx: &HandlerContext) -> Result<HandlerOutput, HandlerError> {
    let cfg: DatasetInspectPayload =
        serde_json::from_value(ctx.payload.clone()).unwrap_or(DatasetInspectPayload {
            compute_rgb_stats: false,
        });

    if ctx.extra_artifacts.is_empty() {
        return Err(HandlerError::validation(
            "EMPTY_DATASET",
            "dataset.inspect requires at least one artifact_id in payload.artifact_ids",
        ));
    }

    let start = Instant::now();
    let mut rows: Vec<InspectedFileRow> = Vec::with_capacity(ctx.extra_artifacts.len());
    let mut format_counts: BTreeMap<String, usize> = BTreeMap::new();
    let mut dimension_buckets: BTreeMap<String, usize> = BTreeMap::new();
    let mut hash_groups: BTreeMap<String, Vec<String>> = BTreeMap::new();

    let mut supported_count: usize = 0;
    let mut unsupported_count: usize = 0;
    let mut corrupted_count: usize = 0;
    let mut total_bytes: i64 = 0;
    let mut min_bytes: i64 = i64::MAX;
    let mut max_bytes: i64 = 0;

    for art in &ctx.extra_artifacts {
        if ctx.cancelled.load(Ordering::Relaxed) {
            return Err(HandlerError::cancelled(
                "job cancelled during dataset inspection",
            ));
        }

        total_bytes += art.size_bytes;
        min_bytes = min_bytes.min(art.size_bytes);
        max_bytes = max_bytes.max(art.size_bytes);

        // Stream BLAKE3 content hash for duplicate detection
        let mut hasher = blake3::Hasher::new();
        let mut buf = [0u8; 64 * 1024];
        let hash_hex = match ctx.store.open(&art.storage_key) {
            Ok(mut f) => {
                loop {
                    let n = f.read(&mut buf)?;
                    if n == 0 {
                        break;
                    }
                    hasher.update(&buf[..n]);
                }
                hasher.finalize().to_hex().to_string()
            }
            Err(e) => {
                corrupted_count += 1;
                rows.push(InspectedFileRow {
                    artifact_id: art.id.to_string(),
                    filename: art.original_filename.clone(),
                    size_bytes: art.size_bytes,
                    format: "unreadable".to_string(),
                    supported: false,
                    corrupted: true,
                    width: None,
                    height: None,
                    blake3: String::new(),
                    rgb_mean: None,
                    error: Some(format!("storage open failed: {e}")),
                });
                continue;
            }
        };

        hash_groups
            .entry(hash_hex.clone())
            .or_default()
            .push(art.original_filename.clone());

        // Inspect image header & optionally decode for RGB stats / corruption check
        type ImageInspectResult = Result<(String, u32, u32, Option<[f64; 3]>), (String, bool)>;
        let inspect_res = (|| -> ImageInspectResult {
            let f = ctx
                .store
                .open(&art.storage_key)
                .map_err(|e| (format!("open error: {e}"), true))?;
            let reader = ImageReader::new(BufReader::new(f))
                .with_guessed_format()
                .map_err(|e| (format!("format guess error: {e}"), true))?;

            let fmt = match reader.format() {
                Some(ImageFormat::Png) => "png",
                Some(ImageFormat::Jpeg) => "jpeg",
                Some(other) => {
                    return Err((format!("unsupported format {:?}", other), false));
                }
                None => {
                    return Err(("unrecognized or unsupported format".to_string(), false));
                }
            };

            let img = reader
                .decode()
                .map_err(|e| (format!("corrupted image: {e}"), true))?;
            let (w, h) = img.dimensions();

            let rgb_mean = if cfg.compute_rgb_stats {
                let rgb = img.to_rgb8();
                let mut sum = [0u64; 3];
                let count = (w as u64) * (h as u64);
                for px in rgb.pixels() {
                    sum[0] += px[0] as u64;
                    sum[1] += px[1] as u64;
                    sum[2] += px[2] as u64;
                }
                if count > 0 {
                    Some([
                        ((sum[0] as f64 / count as f64) * 100.0).round() / 100.0,
                        ((sum[1] as f64 / count as f64) * 100.0).round() / 100.0,
                        ((sum[2] as f64 / count as f64) * 100.0).round() / 100.0,
                    ])
                } else {
                    None
                }
            } else {
                None
            };

            Ok((fmt.to_string(), w, h, rgb_mean))
        })();

        match inspect_res {
            Ok((fmt, w, h, rgb_mean)) => {
                supported_count += 1;
                *format_counts.entry(fmt.clone()).or_insert(0) += 1;
                *dimension_buckets.entry(format!("{w}x{h}")).or_insert(0) += 1;
                rows.push(InspectedFileRow {
                    artifact_id: art.id.to_string(),
                    filename: art.original_filename.clone(),
                    size_bytes: art.size_bytes,
                    format: fmt,
                    supported: true,
                    corrupted: false,
                    width: Some(w),
                    height: Some(h),
                    blake3: hash_hex,
                    rgb_mean,
                    error: None,
                });
            }
            Err((msg, is_corrupt)) => {
                if is_corrupt {
                    corrupted_count += 1;
                    *format_counts.entry("corrupted".to_string()).or_insert(0) += 1;
                } else {
                    unsupported_count += 1;
                    *format_counts.entry("unsupported".to_string()).or_insert(0) += 1;
                }
                rows.push(InspectedFileRow {
                    artifact_id: art.id.to_string(),
                    filename: art.original_filename.clone(),
                    size_bytes: art.size_bytes,
                    format: if is_corrupt {
                        "corrupted"
                    } else {
                        "unsupported"
                    }
                    .to_string(),
                    supported: false,
                    corrupted: is_corrupt,
                    width: None,
                    height: None,
                    blake3: hash_hex,
                    rgb_mean: None,
                    error: Some(msg),
                });
            }
        }
    }

    let duplicate_groups: Vec<serde_json::Value> = hash_groups
        .into_iter()
        .filter(|(_, files)| files.len() > 1)
        .map(|(hash, files)| json!({ "blake3": hash, "count": files.len(), "files": files }))
        .collect();

    let corrupted_files: Vec<&InspectedFileRow> = rows.iter().filter(|r| r.corrupted).collect();
    let file_count = rows.len();
    let mean_bytes = if file_count > 0 {
        total_bytes / file_count as i64
    } else {
        0
    };
    if min_bytes == i64::MAX {
        min_bytes = 0;
    }

    // Build CSV manifest
    let mut csv_out = String::from(
        "artifact_id,filename,size_bytes,format,supported,corrupted,width,height,blake3,error\n",
    );
    for r in &rows {
        let w = r.width.map(|v| v.to_string()).unwrap_or_default();
        let h = r.height.map(|v| v.to_string()).unwrap_or_default();
        let err = r.error.clone().unwrap_or_default().replace('"', "'");
        let name = r.filename.replace('"', "'");
        csv_out.push_str(&format!(
            "\"{}\",\"{}\",{},\"{}\",{},{},{},{},\"{}\",\"{}\"\n",
            r.artifact_id,
            name,
            r.size_bytes,
            r.format,
            r.supported,
            r.corrupted,
            w,
            h,
            r.blake3,
            err
        ));
    }

    let csv_saved = ctx.store.save_bytes("csv", csv_out.as_bytes())?;
    let csv_artifact = NewArtifact {
        id: Uuid::new_v4(),
        kind: "output".to_string(),
        original_filename: "dataset_manifest.csv".to_string(),
        content_type: "text/csv".to_string(),
        size_bytes: csv_saved.size_bytes,
        sha256: csv_saved.sha256,
        storage_key: csv_saved.storage_key,
        metadata: json!({ "file_count": file_count }),
        expires_at: Utc::now() + ChronoDuration::hours(24),
    };

    let manifest_json = json!({
        "file_count": file_count,
        "supported_count": supported_count,
        "unsupported_count": unsupported_count,
        "corrupted_count": corrupted_count,
        "total_size_bytes": total_bytes,
        "min_size_bytes": min_bytes,
        "max_size_bytes": max_bytes,
        "mean_size_bytes": mean_bytes,
        "format_counts": format_counts,
        "dimension_distribution": dimension_buckets,
        "duplicate_groups": duplicate_groups,
        "csv_artifact_id": csv_artifact.id,
        "files": rows,
        "runtime": "rust"
    });

    let json_bytes = serde_json::to_vec_pretty(&manifest_json)?;
    let json_saved = ctx.store.save_bytes("json", &json_bytes)?;
    let json_artifact = NewArtifact {
        id: Uuid::new_v4(),
        kind: "output".to_string(),
        original_filename: "dataset_manifest.json".to_string(),
        content_type: "application/json".to_string(),
        size_bytes: json_saved.size_bytes,
        sha256: json_saved.sha256,
        storage_key: json_saved.storage_key,
        metadata: json!({ "file_count": file_count }),
        expires_at: Utc::now() + ChronoDuration::hours(24),
    };

    let elapsed_ms = start.elapsed().as_millis() as i64;

    Ok(HandlerOutput {
        result: json!({
            "file_count": file_count,
            "supported_count": supported_count,
            "unsupported_count": unsupported_count,
            "corrupted_count": corrupted_count,
            "total_size_bytes": total_bytes,
            "min_size_bytes": min_bytes,
            "max_size_bytes": max_bytes,
            "mean_size_bytes": mean_bytes,
            "format_counts": format_counts,
            "dimension_distribution": dimension_buckets,
            "duplicate_groups": duplicate_groups,
            "corrupted_files": corrupted_files,
            "csv_artifact_id": csv_artifact.id,
            "json_artifact_id": json_artifact.id,
            "processing_ms": elapsed_ms,
            "runtime": "rust"
        }),
        primary_output: Some(json_artifact),
        extra_outputs: vec![csv_artifact],
    })
}
