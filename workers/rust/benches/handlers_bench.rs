use criterion::{criterion_group, criterion_main, Criterion};
use eventforge_rust_worker::database::ArtifactRecord;
use eventforge_rust_worker::handlers::{checksum, image_ops, HandlerContext};
use eventforge_rust_worker::storage::LocalStore;
use image::{ImageFormat, Rgb, RgbImage};
use serde_json::json;
use std::io::Cursor;
use std::sync::atomic::AtomicBool;
use std::sync::Arc;
use uuid::Uuid;

fn make_fixture_image(w: u32, h: u32) -> Vec<u8> {
    let mut img = RgbImage::new(w, h);
    for (x, y, px) in img.enumerate_pixels_mut() {
        *px = Rgb([
            ((x * 3) % 255) as u8,
            ((y * 5) % 255) as u8,
            (((x + y) * 7) % 255) as u8,
        ]);
    }
    let mut buf = Cursor::new(Vec::new());
    img.write_to(&mut buf, ImageFormat::Png).unwrap();
    buf.into_inner()
}

fn bench_handlers(c: &mut Criterion) {
    let dir = tempfile::tempdir().unwrap();
    let store = LocalStore::new(dir.path().to_path_buf()).unwrap();

    // 1 MB checksum fixture
    let payload_1mb = vec![0x5Au8; 1024 * 1024];
    let saved_bin = store.save_bytes("bin", &payload_1mb).unwrap();
    let bin_art = ArtifactRecord {
        id: Uuid::new_v4(),
        kind: "input".into(),
        original_filename: "bench_1mb.bin".into(),
        content_type: "application/octet-stream".into(),
        size_bytes: saved_bin.size_bytes,
        sha256: saved_bin.sha256,
        storage_key: saved_bin.storage_key,
        metadata: json!({}),
    };

    c.bench_function("rust_sha256_1mb", |b| {
        b.iter(|| {
            let ctx = HandlerContext {
                store: store.clone(),
                input_artifact: Some(bin_art.clone()),
                extra_artifacts: Vec::new(),
                payload: json!({}),
                cancelled: Arc::new(AtomicBool::new(false)),
            };
            checksum::run_sha256(&ctx).unwrap()
        });
    });

    c.bench_function("rust_blake3_1mb", |b| {
        b.iter(|| {
            let ctx = HandlerContext {
                store: store.clone(),
                input_artifact: Some(bin_art.clone()),
                extra_artifacts: Vec::new(),
                payload: json!({}),
                cancelled: Arc::new(AtomicBool::new(false)),
            };
            checksum::run_blake3(&ctx).unwrap()
        });
    });

    // 800x600 PNG fixture
    let png_bytes = make_fixture_image(800, 600);
    let saved_png = store.save_bytes("png", &png_bytes).unwrap();
    let png_art = ArtifactRecord {
        id: Uuid::new_v4(),
        kind: "input".into(),
        original_filename: "bench_800x600.png".into(),
        content_type: "image/png".into(),
        size_bytes: saved_png.size_bytes,
        sha256: saved_png.sha256,
        storage_key: saved_png.storage_key,
        metadata: json!({}),
    };

    c.bench_function("rust_image_resize_800x600_to_320", |b| {
        b.iter(|| {
            let ctx = HandlerContext {
                store: store.clone(),
                input_artifact: Some(png_art.clone()),
                extra_artifacts: Vec::new(),
                payload: json!({"width": 320, "preserve_aspect_ratio": true}),
                cancelled: Arc::new(AtomicBool::new(false)),
            };
            let out = image_ops::run_resize(&ctx).unwrap();
            if let Some(a) = out.primary_output {
                let _ = store.delete(&a.storage_key);
            }
        });
    });
}

criterion_group!(benches, bench_handlers);
criterion_main!(benches);
