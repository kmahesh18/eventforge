use eventforge_rust_worker::database::ArtifactRecord;
use eventforge_rust_worker::handlers::{execute_sync, HandlerContext};
use eventforge_rust_worker::storage::LocalStore;
use image::{ImageFormat, Rgba, RgbaImage};
use serde_json::json;
use std::io::Cursor;
use std::sync::atomic::AtomicBool;
use std::sync::Arc;
use uuid::Uuid;

fn make_png(w: u32, h: u32, seed: u8) -> Vec<u8> {
    let mut img = RgbaImage::new(w, h);
    for (x, y, px) in img.enumerate_pixels_mut() {
        *px = Rgba([
            ((x as u8).wrapping_add(seed)),
            ((y as u8).wrapping_mul(3)),
            120,
            200, // semi-transparent alpha to test compositing
        ]);
    }
    let mut buf = Cursor::new(Vec::new());
    img.write_to(&mut buf, ImageFormat::Png).unwrap();
    buf.into_inner()
}

fn save_art(store: &LocalStore, ext: &str, name: &str, mime: &str, data: &[u8]) -> ArtifactRecord {
    let saved = store.save_bytes(ext, data).unwrap();
    ArtifactRecord {
        id: Uuid::new_v4(),
        kind: "input".into(),
        original_filename: name.into(),
        content_type: mime.into(),
        size_bytes: saved.size_bytes,
        sha256: saved.sha256,
        storage_key: saved.storage_key,
        metadata: json!({}),
    }
}

#[test]
fn test_image_resize_convert_compress_thumbnail_transform() {
    let dir = tempfile::tempdir().unwrap();
    let store = LocalStore::new(dir.path().to_path_buf()).unwrap();
    let png = make_png(400, 200, 10);
    let art = save_art(&store, "png", "hero.png", "image/png", &png);

    // 1. image.resize
    let ctx = HandlerContext {
        store: store.clone(),
        input_artifact: Some(art.clone()),
        extra_artifacts: vec![],
        payload: json!({"width": 200, "preserve_aspect_ratio": true}),
        cancelled: Arc::new(AtomicBool::new(false)),
    };
    let out = execute_sync("image.resize", &ctx).unwrap();
    assert_eq!(out.result["final_width"], 200);
    assert_eq!(out.result["final_height"], 100);
    assert!(out.primary_output.is_some());

    // 2. image.convert (PNG -> JPEG with warm paper matte)
    let ctx_conv = HandlerContext {
        store: store.clone(),
        input_artifact: Some(art.clone()),
        extra_artifacts: vec![],
        payload: json!({"target_format": "jpeg", "quality": 85, "background_color": "#F7F5EF"}),
        cancelled: Arc::new(AtomicBool::new(false)),
    };
    let out_conv = execute_sync("image.convert", &ctx_conv).unwrap();
    assert_eq!(out_conv.result["target_format"], "jpg");
    assert_eq!(
        out_conv.primary_output.as_ref().unwrap().content_type,
        "image/jpeg"
    );

    // 3. image.compress
    let ctx_comp = HandlerContext {
        store: store.clone(),
        input_artifact: Some(art.clone()),
        extra_artifacts: vec![],
        payload: json!({"quality": 65}),
        cancelled: Arc::new(AtomicBool::new(false)),
    };
    let out_comp = execute_sync("image.compress", &ctx_comp).unwrap();
    assert_eq!(out_comp.result["quality"], 65);
    assert!(out_comp.primary_output.is_some());

    // 4. image.thumbnail
    let ctx_thumb = HandlerContext {
        store: store.clone(),
        input_artifact: Some(art.clone()),
        extra_artifacts: vec![],
        payload: json!({"size": 128}),
        cancelled: Arc::new(AtomicBool::new(false)),
    };
    let out_thumb = execute_sync("image.thumbnail", &ctx_thumb).unwrap();
    assert_eq!(out_thumb.result["thumbnail_width"], 128);
    assert_eq!(out_thumb.result["thumbnail_height"], 64);

    // 5. image.transform (rotate 90 + grayscale + flip)
    let ctx_trans = HandlerContext {
        store: store.clone(),
        input_artifact: Some(art.clone()),
        extra_artifacts: vec![],
        payload: json!({"rotate": 90, "flip_horizontal": true, "grayscale": true}),
        cancelled: Arc::new(AtomicBool::new(false)),
    };
    let out_trans = execute_sync("image.transform", &ctx_trans).unwrap();
    assert_eq!(out_trans.result["final_width"], 200);
    assert_eq!(out_trans.result["final_height"], 400);
    assert_eq!(out_trans.result["grayscale"], true);
}

#[test]
fn test_dataset_inspect_duplicates_and_corruption() {
    let dir = tempfile::tempdir().unwrap();
    let store = LocalStore::new(dir.path().to_path_buf()).unwrap();

    let png_a = make_png(120, 80, 1);
    let png_b = make_png(240, 160, 2);

    let a1 = save_art(&store, "png", "img_a1.png", "image/png", &png_a);
    let a2 = save_art(&store, "png", "img_a2_dup.png", "image/png", &png_a);
    let b1 = save_art(&store, "png", "img_b1.png", "image/png", &png_b);
    let corrupt = save_art(
        &store,
        "png",
        "broken.png",
        "image/png",
        b"not a valid png file",
    );

    let ctx = HandlerContext {
        store: store.clone(),
        input_artifact: None,
        extra_artifacts: vec![a1, a2, b1, corrupt],
        payload: json!({"compute_rgb_stats": true}),
        cancelled: Arc::new(AtomicBool::new(false)),
    };

    let out = execute_sync("dataset.inspect", &ctx).unwrap();
    assert_eq!(out.result["file_count"], 4);
    assert_eq!(out.result["supported_count"], 3);
    assert_eq!(out.result["duplicate_groups"].as_array().unwrap().len(), 1);
    assert!(out.primary_output.is_some()); // JSON manifest
    assert_eq!(out.extra_outputs.len(), 1); // CSV manifest
}

#[test]
fn test_checksum_cooperative_cancellation() {
    let dir = tempfile::tempdir().unwrap();
    let store = LocalStore::new(dir.path().to_path_buf()).unwrap();
    let art = save_art(
        &store,
        "bin",
        "sample.bin",
        "application/octet-stream",
        &vec![1u8; 4096],
    );

    let cancelled = Arc::new(AtomicBool::new(true));
    let ctx = HandlerContext {
        store,
        input_artifact: Some(art),
        extra_artifacts: vec![],
        payload: json!({}),
        cancelled,
    };
    let err = execute_sync("file.checksum", &ctx)
        .err()
        .expect("expected cancellation error");
    assert_eq!(err.code(), "CANCELLED");
}
