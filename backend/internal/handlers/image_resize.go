package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"math"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/image/draw"
)

const JobTypeImageResize = "image.resize"

// ImageResizePayload configures an image.resize job.
type ImageResizePayload struct {
	Width               int   `json:"width"`
	Height              int   `json:"height"`
	PreserveAspectRatio *bool `json:"preserve_aspect_ratio,omitempty"`
	Quality             int   `json:"quality,omitempty"`
}

func (p ImageResizePayload) keepAspect() bool {
	if p.PreserveAspectRatio == nil {
		return true
	}
	return *p.PreserveAspectRatio
}

// ImageResizeHandler resizes JPEG and PNG images using Catmull-Rom resampling.
type ImageResizeHandler struct {
	limits Limits
}

func NewImageResizeHandler(limits Limits) *ImageResizeHandler {
	return &ImageResizeHandler{limits: limits}
}

func (h *ImageResizeHandler) Spec() JobTypeSpec {
	minDim, maxDim := 1, h.limits.MaxImageDimension
	minQ, maxQ := 1, 100
	return JobTypeSpec{
		Type:                 JobTypeImageResize,
		Name:                 "Image Resize",
		Category:             "image",
		Description:          "Resize JPEG or PNG images with Catmull-Rom resampling while preserving aspect ratio by default.",
		RequiresInputFile:    true,
		AcceptedContentTypes: []string{"image/jpeg", "image/png"},
		Parameters: []ParameterSpec{
			{Name: "width", Type: "integer", Required: false, Default: 800, Description: "Target width in pixels (at least width or height required)", Min: &minDim, Max: &maxDim},
			{Name: "height", Type: "integer", Required: false, Default: 0, Description: "Target height in pixels (optional when preserving aspect ratio)", Min: &minDim, Max: &maxDim},
			{Name: "preserve_aspect_ratio", Type: "boolean", Required: false, Default: true, Description: "Maintain original proportions within target dimensions"},
			{Name: "quality", Type: "integer", Required: false, Default: 88, Description: "JPEG output quality (1-100, ignored for PNG)", Min: &minQ, Max: &maxQ},
		},
	}
}

func (h *ImageResizeHandler) Validate(raw json.RawMessage, input *ArtifactInfo) error {
	if input == nil {
		return &ValidationError{Code: "MISSING_INPUT_ARTIFACT", Message: "image.resize requires an uploaded input image"}
	}
	if input.ContentType != "image/jpeg" && input.ContentType != "image/png" {
		return &ValidationError{Code: "UNSUPPORTED_FORMAT", Message: fmt.Sprintf("unsupported image content type %q; expected image/jpeg or image/png", input.ContentType)}
	}
	var p ImageResizePayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return &ValidationError{Code: "INVALID_PAYLOAD", Message: fmt.Sprintf("invalid image.resize payload: %v", err)}
	}
	if p.Width <= 0 && p.Height <= 0 {
		return &ValidationError{Code: "INVALID_DIMENSIONS", Message: "width or height must be a positive integer"}
	}
	if p.Width < 0 || p.Height < 0 {
		return &ValidationError{Code: "INVALID_DIMENSIONS", Message: "width and height cannot be negative"}
	}
	if !p.keepAspect() && (p.Width <= 0 || p.Height <= 0) {
		return &ValidationError{Code: "INVALID_DIMENSIONS", Message: "both width and height are required when preserve_aspect_ratio is false"}
	}
	if p.Width > h.limits.MaxImageDimension || p.Height > h.limits.MaxImageDimension {
		return &ValidationError{Code: "DIMENSIONS_TOO_LARGE", Message: fmt.Sprintf("target dimensions cannot exceed %d px", h.limits.MaxImageDimension)}
	}
	if p.Quality != 0 && (p.Quality < 1 || p.Quality > 100) {
		return &ValidationError{Code: "INVALID_QUALITY", Message: "quality must be between 1 and 100"}
	}
	return nil
}

func (h *ImageResizeHandler) Execute(ctx context.Context, input ExecutionInput) (ExecutionOutput, error) {
	start := time.Now()
	if err := h.Validate(input.Payload, input.InputArtifact); err != nil {
		return ExecutionOutput{}, err
	}

	var p ImageResizePayload
	if err := json.Unmarshal(input.Payload, &p); err != nil {
		return ExecutionOutput{}, err
	}
	if p.Quality == 0 {
		p.Quality = 88
	}

	// Step 1: Inspect header bounds before full decode to guard against decompression bombs.
	rcHeader, err := input.OpenArtifact(ctx, input.InputArtifact.StorageKey)
	if err != nil {
		return ExecutionOutput{}, fmt.Errorf("open artifact for header check: %w", err)
	}
	cfg, format, err := image.DecodeConfig(rcHeader)
	_ = rcHeader.Close()
	if err != nil {
		return ExecutionOutput{}, &ValidationError{Code: "INVALID_IMAGE", Message: fmt.Sprintf("unable to decode image header: %v", err)}
	}
	if format != "jpeg" && format != "png" {
		return ExecutionOutput{}, &ValidationError{Code: "UNSUPPORTED_FORMAT", Message: fmt.Sprintf("unsupported decoded image format %q", format)}
	}
	if err := validateImageBounds(cfg.Width, cfg.Height, h.limits); err != nil {
		return ExecutionOutput{}, err
	}

	if input.EmitProgress != nil {
		input.EmitProgress("Decoding source image", map[string]any{
			"stage":           "decode",
			"original_width":  cfg.Width,
			"original_height": cfg.Height,
			"format":          format,
		})
	}

	// Step 2: Decode full image.
	rc, err := input.OpenArtifact(ctx, input.InputArtifact.StorageKey)
	if err != nil {
		return ExecutionOutput{}, fmt.Errorf("open artifact: %w", err)
	}
	srcImg, _, err := image.Decode(rc)
	_ = rc.Close()
	if err != nil {
		return ExecutionOutput{}, fmt.Errorf("decode image: %w", err)
	}

	if err := ctx.Err(); err != nil {
		return ExecutionOutput{}, err
	}

	targetW, targetH := computeResizeDimensions(cfg.Width, cfg.Height, p.Width, p.Height, p.keepAspect())
	if err := validateImageBounds(targetW, targetH, h.limits); err != nil {
		return ExecutionOutput{}, err
	}

	if input.EmitProgress != nil {
		input.EmitProgress(fmt.Sprintf("Resizing from %dx%d to %dx%d", cfg.Width, cfg.Height, targetW, targetH), map[string]any{
			"stage":         "resize",
			"target_width":  targetW,
			"target_height": targetH,
		})
	}

	// Step 3: High-quality Catmull-Rom resampling.
	dst := image.NewRGBA(image.Rect(0, 0, targetW, targetH))
	draw.CatmullRom.Scale(dst, dst.Bounds(), srcImg, srcImg.Bounds(), draw.Over, nil)

	if err := ctx.Err(); err != nil {
		return ExecutionOutput{}, err
	}

	// Step 4: Encode in original format.
	var buf bytes.Buffer
	var outContentType, ext string
	if format == "png" {
		enc := png.Encoder{CompressionLevel: png.DefaultCompression}
		if err := enc.Encode(&buf, dst); err != nil {
			return ExecutionOutput{}, fmt.Errorf("encode png: %w", err)
		}
		outContentType = "image/png"
		ext = ".png"
	} else {
		if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: p.Quality}); err != nil {
			return ExecutionOutput{}, fmt.Errorf("encode jpeg: %w", err)
		}
		outContentType = "image/jpeg"
		ext = ".jpg"
	}

	outName := buildOutputFilename(input.InputArtifact.OriginalFilename, fmt.Sprintf("resized-%dx%d", targetW, targetH), ext)
	saved, err := input.SaveArtifact(ctx, OutputArtifact{
		Filename:    outName,
		ContentType: outContentType,
		Reader:      bytes.NewReader(buf.Bytes()),
	})
	if err != nil {
		return ExecutionOutput{}, fmt.Errorf("save resized artifact: %w", err)
	}

	durationMs := time.Since(start).Milliseconds()
	return ExecutionOutput{
		OutputArtifactID: saved.ID,
		Result: map[string]any{
			"format":                format,
			"original_width":        cfg.Width,
			"original_height":       cfg.Height,
			"final_width":           targetW,
			"final_height":          targetH,
			"preserve_aspect_ratio": p.keepAspect(),
			"original_bytes":        input.InputArtifact.ByteSize,
			"output_bytes":          saved.ByteSize,
			"output_filename":       saved.Filename,
			"output_content_type":   saved.ContentType,
			"output_sha256":         saved.SHA256,
			"processing_ms":         durationMs,
		},
	}, nil
}

func computeResizeDimensions(srcW, srcH, reqW, reqH int, preserveAspect bool) (int, int) {
	if !preserveAspect {
		return reqW, reqH
	}
	if reqW > 0 && reqH == 0 {
		ratio := float64(reqW) / float64(srcW)
		return reqW, max(1, int(math.Round(float64(srcH)*ratio)))
	}
	if reqH > 0 && reqW == 0 {
		ratio := float64(reqH) / float64(srcH)
		return max(1, int(math.Round(float64(srcW)*ratio))), reqH
	}
	// Both provided with preserveAspect=true: fit inside bounding box.
	scaleW := float64(reqW) / float64(srcW)
	scaleH := float64(reqH) / float64(srcH)
	scale := math.Min(scaleW, scaleH)
	return max(1, int(math.Round(float64(srcW)*scale))), max(1, int(math.Round(float64(srcH)*scale)))
}

func validateImageBounds(w, h int, limits Limits) error {
	if w <= 0 || h <= 0 {
		return &ValidationError{Code: "INVALID_DIMENSIONS", Message: "image dimensions must be positive"}
	}
	if w > limits.MaxImageDimension || h > limits.MaxImageDimension {
		return &ValidationError{Code: "DIMENSIONS_TOO_LARGE", Message: fmt.Sprintf("image dimensions %dx%d exceed maximum %d px", w, h, limits.MaxImageDimension)}
	}
	if int64(w)*int64(h) > limits.MaxImagePixels {
		return &ValidationError{Code: "PIXEL_LIMIT_EXCEEDED", Message: fmt.Sprintf("image pixel count (%d) exceeds limit (%d)", int64(w)*int64(h), limits.MaxImagePixels)}
	}
	return nil
}

func buildOutputFilename(original, suffix, newExt string) string {
	base := filepath.Base(original)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if stem == "" || stem == "." || stem == ".." {
		stem = "artifact"
	}
	// Keep filename clean and safe for Content-Disposition headers.
	cleanStem := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, stem)
	return fmt.Sprintf("%s-%s%s", cleanStem, suffix, newExt)
}
