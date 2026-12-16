use crate::database::{ArtifactRecord, NewArtifact};
use crate::error::HandlerError;
use crate::handlers::{HandlerContext, HandlerOutput};
use chrono::{Duration as ChronoDuration, Utc};
use image::codecs::jpeg::JpegEncoder;
use image::codecs::png::PngEncoder;
use image::imageops::FilterType;
use image::{
    DynamicImage, GenericImageView, ImageEncoder, ImageFormat, ImageReader, Rgb, RgbImage,
};
use serde::Deserialize;
use serde_json::json;
use std::io::{BufReader, Cursor};
use std::path::Path;
use std::sync::atomic::Ordering;
use std::time::Instant;
use uuid::Uuid;

const MAX_DIMENSION: u32 = 8000;
const MAX_PIXELS: u64 = 36_000_000;

fn require_input<'a>(
    ctx: &'a HandlerContext,
    op: &str,
) -> Result<&'a ArtifactRecord, HandlerError> {
    ctx.input_artifact.as_ref().ok_or_else(|| {
        HandlerError::validation(
            "MISSING_INPUT_ARTIFACT",
            format!("{op} requires input_artifact_id"),
        )
    })
}

fn decode_validated_image(
    ctx: &HandlerContext,
    art: &ArtifactRecord,
) -> Result<(DynamicImage, ImageFormat), HandlerError> {
    let file = ctx.store.open(&art.storage_key)?;
    let reader = ImageReader::new(BufReader::new(file))
        .with_guessed_format()
        .map_err(|e| {
            HandlerError::permanent("INVALID_IMAGE", format!("cannot detect image format: {e}"))
        })?;

    let format = reader.format().ok_or_else(|| {
        HandlerError::permanent(
            "UNSUPPORTED_FORMAT",
            "only JPEG and PNG images are supported",
        )
    })?;
    if !matches!(format, ImageFormat::Jpeg | ImageFormat::Png) {
        return Err(HandlerError::permanent(
            "UNSUPPORTED_FORMAT",
            format!(
                "unsupported image format {:?}; only JPEG and PNG are allowed",
                format
            ),
        ));
    }

    let (w, h) = reader.into_dimensions().map_err(|e| {
        HandlerError::permanent(
            "INVALID_IMAGE",
            format!("cannot read image dimensions: {e}"),
        )
    })?;
    if w == 0
        || h == 0
        || w > MAX_DIMENSION
        || h > MAX_DIMENSION
        || (w as u64) * (h as u64) > MAX_PIXELS
    {
        return Err(HandlerError::validation(
            "IMAGE_LIMIT_EXCEEDED",
            format!("image dimensions {w}x{h} exceed limits (max {MAX_DIMENSION}px, {MAX_PIXELS} pixels)"),
        ));
    }

    if ctx.cancelled.load(Ordering::Relaxed) {
        return Err(HandlerError::cancelled("job cancelled before image decode"));
    }

    let file2 = ctx.store.open(&art.storage_key)?;
    let img = ImageReader::with_format(BufReader::new(file2), format)
        .decode()
        .map_err(|e| {
            HandlerError::permanent("INVALID_IMAGE", format!("image decode failed: {e}"))
        })?;

    Ok((img, format))
}

fn composite_alpha_rgb(img: &DynamicImage, bg: [u8; 3]) -> RgbImage {
    let rgba = img.to_rgba8();
    let (w, h) = rgba.dimensions();
    let mut out = RgbImage::new(w, h);
    for (x, y, px) in rgba.enumerate_pixels() {
        let a = px[3] as u32;
        let inv = 255 - a;
        let r = ((px[0] as u32 * a + bg[0] as u32 * inv + 127) / 255) as u8;
        let g = ((px[1] as u32 * a + bg[1] as u32 * inv + 127) / 255) as u8;
        let b = ((px[2] as u32 * a + bg[2] as u32 * inv + 127) / 255) as u8;
        out.put_pixel(x, y, Rgb([r, g, b]));
    }
    out
}

fn parse_hex_color(hex_str: &str) -> [u8; 3] {
    let cleaned = hex_str.trim().trim_start_matches('#');
    if cleaned.len() == 6 {
        if let (Ok(r), Ok(g), Ok(b)) = (
            u8::from_str_radix(&cleaned[0..2], 16),
            u8::from_str_radix(&cleaned[2..4], 16),
            u8::from_str_radix(&cleaned[4..6], 16),
        ) {
            return [r, g, b];
        }
    }
    [255, 255, 255]
}

fn encode_image(
    img: &DynamicImage,
    format: ImageFormat,
    quality: u8,
    bg_color: [u8; 3],
) -> Result<(Vec<u8>, &'static str, &'static str), HandlerError> {
    let mut buf = Cursor::new(Vec::new());
    match format {
        ImageFormat::Jpeg => {
            let rgb = composite_alpha_rgb(img, bg_color);
            let mut enc = JpegEncoder::new_with_quality(&mut buf, quality.clamp(1, 100));
            enc.encode_image(&rgb).map_err(|e| {
                HandlerError::permanent("ENCODE_FAILED", format!("jpeg encode failed: {e}"))
            })?;
            Ok((buf.into_inner(), "jpg", "image/jpeg"))
        }
        ImageFormat::Png => {
            let rgba = img.to_rgba8();
            let (w, h) = rgba.dimensions();
            let enc = PngEncoder::new(&mut buf);
            enc.write_image(&rgba, w, h, image::ExtendedColorType::Rgba8)
                .map_err(|e| {
                    HandlerError::permanent("ENCODE_FAILED", format!("png encode failed: {e}"))
                })?;
            Ok((buf.into_inner(), "png", "image/png"))
        }
        _ => Err(HandlerError::permanent(
            "UNSUPPORTED_FORMAT",
            "unsupported output format",
        )),
    }
}

fn stem_of(filename: &str) -> String {
    Path::new(filename)
        .file_stem()
        .and_then(|s| s.to_str())
        .filter(|s| !s.is_empty())
        .unwrap_or("output")
        .to_string()
}

fn save_output_artifact(
    ctx: &HandlerContext,
    bytes: &[u8],
    ext: &str,
    content_type: &str,
    out_filename: String,
    metadata: serde_json::Value,
) -> Result<NewArtifact, HandlerError> {
    let saved = ctx.store.save_bytes(ext, bytes)?;
    Ok(NewArtifact {
        id: Uuid::new_v4(),
        kind: "output".to_string(),
        original_filename: out_filename,
        content_type: content_type.to_string(),
        size_bytes: saved.size_bytes,
        sha256: saved.sha256,
        storage_key: saved.storage_key,
        metadata,
        expires_at: Utc::now() + ChronoDuration::hours(24),
    })
}

#[derive(Deserialize)]
struct ResizePayload {
    #[serde(default)]
    width: u32,
    #[serde(default)]
    height: u32,
    #[serde(default = "default_true")]
    preserve_aspect_ratio: bool,
    #[serde(default = "default_jpeg_quality")]
    quality: u8,
}

fn default_true() -> bool {
    true
}
fn default_jpeg_quality() -> u8 {
    88
}

pub fn run_resize(ctx: &HandlerContext) -> Result<HandlerOutput, HandlerError> {
    let art = require_input(ctx, "image.resize")?;
    let cfg: ResizePayload = serde_json::from_value(ctx.payload.clone())?;
    if cfg.width == 0 && cfg.height == 0 {
        return Err(HandlerError::validation(
            "INVALID_DIMENSIONS",
            "width or height must be > 0",
        ));
    }
    if cfg.width > MAX_DIMENSION || cfg.height > MAX_DIMENSION {
        return Err(HandlerError::validation(
            "INVALID_DIMENSIONS",
            "requested dimensions exceed maximum",
        ));
    }

    let start = Instant::now();
    let (img, fmt) = decode_validated_image(ctx, art)?;
    let (orig_w, orig_h) = img.dimensions();

    let (target_w, target_h) = if cfg.preserve_aspect_ratio {
        if cfg.width > 0 && cfg.height > 0 {
            let ratio_w = cfg.width as f64 / orig_w as f64;
            let ratio_h = cfg.height as f64 / orig_h as f64;
            let scale = ratio_w.min(ratio_h);
            (
                ((orig_w as f64 * scale).round() as u32).max(1),
                ((orig_h as f64 * scale).round() as u32).max(1),
            )
        } else if cfg.width > 0 {
            let scale = cfg.width as f64 / orig_w as f64;
            (cfg.width, ((orig_h as f64 * scale).round() as u32).max(1))
        } else {
            let scale = cfg.height as f64 / orig_h as f64;
            (((orig_w as f64 * scale).round() as u32).max(1), cfg.height)
        }
    } else {
        (
            if cfg.width > 0 { cfg.width } else { orig_w },
            if cfg.height > 0 { cfg.height } else { orig_h },
        )
    };

    if ctx.cancelled.load(Ordering::Relaxed) {
        return Err(HandlerError::cancelled("job cancelled before resize"));
    }

    let resized = img.resize_exact(target_w, target_h, FilterType::CatmullRom);
    let (out_bytes, ext, mime) = encode_image(&resized, fmt, cfg.quality, [255, 255, 255])?;
    let out_name = format!(
        "{}_{}x{}.{}",
        stem_of(&art.original_filename),
        target_w,
        target_h,
        ext
    );

    let output_art = save_output_artifact(
        ctx,
        &out_bytes,
        ext,
        mime,
        out_name,
        json!({ "width": target_w, "height": target_h, "format": ext }),
    )?;
    let elapsed_ms = start.elapsed().as_millis() as i64;

    Ok(HandlerOutput {
        result: json!({
            "original_width": orig_w,
            "original_height": orig_h,
            "final_width": target_w,
            "final_height": target_h,
            "original_size_bytes": art.size_bytes,
            "output_size_bytes": output_art.size_bytes,
            "format": ext,
            "processing_ms": elapsed_ms,
            "runtime": "rust"
        }),
        primary_output: Some(output_art),
        extra_outputs: Vec::new(),
    })
}

#[derive(Deserialize)]
struct ConvertPayload {
    target_format: String,
    #[serde(default = "default_jpeg_quality")]
    quality: u8,
    #[serde(default = "default_bg")]
    background_color: String,
}

fn default_bg() -> String {
    "#FFFFFF".to_string()
}

pub fn run_convert(ctx: &HandlerContext) -> Result<HandlerOutput, HandlerError> {
    let art = require_input(ctx, "image.convert")?;
    let cfg: ConvertPayload = serde_json::from_value(ctx.payload.clone())?;
    let target_fmt = match cfg.target_format.to_lowercase().as_str() {
        "jpeg" | "jpg" => ImageFormat::Jpeg,
        "png" => ImageFormat::Png,
        other => {
            return Err(HandlerError::validation(
                "UNSUPPORTED_TARGET_FORMAT",
                format!("target_format must be jpeg or png, got {other}"),
            ))
        }
    };

    let start = Instant::now();
    let (img, src_fmt) = decode_validated_image(ctx, art)?;
    let (w, h) = img.dimensions();
    let bg = parse_hex_color(&cfg.background_color);
    let (out_bytes, ext, mime) = encode_image(&img, target_fmt, cfg.quality, bg)?;
    let out_name = format!("{}.{}", stem_of(&art.original_filename), ext);

    let output_art = save_output_artifact(
        ctx,
        &out_bytes,
        ext,
        mime,
        out_name,
        json!({ "width": w, "height": h, "format": ext }),
    )?;
    let elapsed_ms = start.elapsed().as_millis() as i64;

    Ok(HandlerOutput {
        result: json!({
            "source_format": format!("{:?}", src_fmt).to_lowercase(),
            "target_format": ext,
            "width": w,
            "height": h,
            "quality": cfg.quality,
            "original_size_bytes": art.size_bytes,
            "output_size_bytes": output_art.size_bytes,
            "processing_ms": elapsed_ms,
            "runtime": "rust"
        }),
        primary_output: Some(output_art),
        extra_outputs: Vec::new(),
    })
}

#[derive(Deserialize)]
struct CompressPayload {
    #[serde(default = "default_compress_quality")]
    quality: u8,
    #[serde(default = "default_bg")]
    background_color: String,
}

fn default_compress_quality() -> u8 {
    75
}

pub fn run_compress(ctx: &HandlerContext) -> Result<HandlerOutput, HandlerError> {
    let art = require_input(ctx, "image.compress")?;
    let cfg: CompressPayload = serde_json::from_value(ctx.payload.clone())?;
    if cfg.quality == 0 || cfg.quality > 100 {
        return Err(HandlerError::validation(
            "INVALID_QUALITY",
            "quality must be between 1 and 100",
        ));
    }

    let start = Instant::now();
    let (img, _src_fmt) = decode_validated_image(ctx, art)?;
    let (w, h) = img.dimensions();
    let bg = parse_hex_color(&cfg.background_color);
    let (out_bytes, ext, mime) = encode_image(&img, ImageFormat::Jpeg, cfg.quality, bg)?;
    let out_name = format!("{}_q{}.jpg", stem_of(&art.original_filename), cfg.quality);

    let output_art = save_output_artifact(
        ctx,
        &out_bytes,
        ext,
        mime,
        out_name,
        json!({ "width": w, "height": h, "quality": cfg.quality }),
    )?;

    let bytes_saved = art.size_bytes - output_art.size_bytes;
    let pct_saved = if art.size_bytes > 0 {
        ((bytes_saved as f64 / art.size_bytes as f64) * 10000.0).round() / 100.0
    } else {
        0.0
    };
    let elapsed_ms = start.elapsed().as_millis() as i64;

    Ok(HandlerOutput {
        result: json!({
            "width": w,
            "height": h,
            "quality": cfg.quality,
            "original_size_bytes": art.size_bytes,
            "output_size_bytes": output_art.size_bytes,
            "bytes_saved": bytes_saved,
            "percent_saved": pct_saved,
            "larger_than_original": output_art.size_bytes > art.size_bytes,
            "processing_ms": elapsed_ms,
            "runtime": "rust"
        }),
        primary_output: Some(output_art),
        extra_outputs: Vec::new(),
    })
}

#[derive(Deserialize)]
struct ThumbnailPayload {
    #[serde(default = "default_thumb_size")]
    size: u32,
    #[serde(default = "default_jpeg_quality")]
    quality: u8,
}

fn default_thumb_size() -> u32 {
    256
}

pub fn run_thumbnail(ctx: &HandlerContext) -> Result<HandlerOutput, HandlerError> {
    let art = require_input(ctx, "image.thumbnail")?;
    let cfg: ThumbnailPayload = serde_json::from_value(ctx.payload.clone())?;
    if cfg.size < 32 || cfg.size > 1024 {
        return Err(HandlerError::validation(
            "INVALID_THUMBNAIL_SIZE",
            "size must be between 32 and 1024",
        ));
    }

    let start = Instant::now();
    let (img, fmt) = decode_validated_image(ctx, art)?;
    let (orig_w, orig_h) = img.dimensions();
    let thumb = img.thumbnail(cfg.size, cfg.size);
    let (out_w, out_h) = thumb.dimensions();
    let (out_bytes, ext, mime) = encode_image(&thumb, fmt, cfg.quality, [255, 255, 255])?;
    let out_name = format!(
        "{}_thumb_{}.{}",
        stem_of(&art.original_filename),
        cfg.size,
        ext
    );

    let output_art = save_output_artifact(
        ctx,
        &out_bytes,
        ext,
        mime,
        out_name,
        json!({ "width": out_w, "height": out_h, "format": ext }),
    )?;
    let elapsed_ms = start.elapsed().as_millis() as i64;

    Ok(HandlerOutput {
        result: json!({
            "original_width": orig_w,
            "original_height": orig_h,
            "thumbnail_width": out_w,
            "thumbnail_height": out_h,
            "original_size_bytes": art.size_bytes,
            "output_size_bytes": output_art.size_bytes,
            "format": ext,
            "processing_ms": elapsed_ms,
            "runtime": "rust"
        }),
        primary_output: Some(output_art),
        extra_outputs: Vec::new(),
    })
}

#[derive(Deserialize)]
struct TransformPayload {
    #[serde(default)]
    rotate: i32,
    #[serde(default)]
    flip_horizontal: bool,
    #[serde(default)]
    flip_vertical: bool,
    #[serde(default)]
    grayscale: bool,
    #[serde(default)]
    crop_x: u32,
    #[serde(default)]
    crop_y: u32,
    #[serde(default)]
    crop_width: u32,
    #[serde(default)]
    crop_height: u32,
    #[serde(default = "default_jpeg_quality")]
    quality: u8,
}

pub fn run_transform(ctx: &HandlerContext) -> Result<HandlerOutput, HandlerError> {
    let art = require_input(ctx, "image.transform")?;
    let cfg: TransformPayload = serde_json::from_value(ctx.payload.clone())?;
    if !matches!(cfg.rotate, 0 | 90 | 180 | 270) {
        return Err(HandlerError::validation(
            "INVALID_ROTATION",
            "rotate must be 0, 90, 180, or 270",
        ));
    }

    let start = Instant::now();
    let (mut img, fmt) = decode_validated_image(ctx, art)?;
    let (orig_w, orig_h) = img.dimensions();

    if cfg.crop_width > 0 && cfg.crop_height > 0 {
        if cfg.crop_x + cfg.crop_width > orig_w || cfg.crop_y + cfg.crop_height > orig_h {
            return Err(HandlerError::validation(
                "INVALID_CROP",
                format!(
                    "crop region ({},{} {}x{}) exceeds image bounds {}x{}",
                    cfg.crop_x, cfg.crop_y, cfg.crop_width, cfg.crop_height, orig_w, orig_h
                ),
            ));
        }
        img = img.crop_imm(cfg.crop_x, cfg.crop_y, cfg.crop_width, cfg.crop_height);
    }

    img = match cfg.rotate {
        90 => img.rotate90(),
        180 => img.rotate180(),
        270 => img.rotate270(),
        _ => img,
    };

    if cfg.flip_horizontal {
        img = img.fliph();
    }
    if cfg.flip_vertical {
        img = img.flipv();
    }
    if cfg.grayscale {
        img = DynamicImage::ImageLuma8(img.to_luma8());
    }

    let (final_w, final_h) = img.dimensions();
    let (out_bytes, ext, mime) = encode_image(&img, fmt, cfg.quality, [255, 255, 255])?;
    let out_name = format!("{}_transformed.{}", stem_of(&art.original_filename), ext);

    let output_art = save_output_artifact(
        ctx,
        &out_bytes,
        ext,
        mime,
        out_name,
        json!({ "width": final_w, "height": final_h, "format": ext }),
    )?;
    let elapsed_ms = start.elapsed().as_millis() as i64;

    Ok(HandlerOutput {
        result: json!({
            "original_width": orig_w,
            "original_height": orig_h,
            "final_width": final_w,
            "final_height": final_h,
            "rotate": cfg.rotate,
            "flip_horizontal": cfg.flip_horizontal,
            "flip_vertical": cfg.flip_vertical,
            "grayscale": cfg.grayscale,
            "original_size_bytes": art.size_bytes,
            "output_size_bytes": output_art.size_bytes,
            "format": ext,
            "processing_ms": elapsed_ms,
            "runtime": "rust"
        }),
        primary_output: Some(output_art),
        extra_outputs: Vec::new(),
    })
}
