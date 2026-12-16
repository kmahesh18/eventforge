package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"time"
)

const JobTypeImageCompress = "image.compress"

// ImageCompressPayload configures an image.compress job.
type ImageCompressPayload struct {
	Quality int `json:"quality"` // 1..100 (default 65)
}

// ImageCompressHandler compresses JPEG or PNG images into optimized JPEGs
// and reports exact before/after byte sizes and percentage saved.
type ImageCompressHandler struct {
	limits Limits
}

func NewImageCompressHandler(limits Limits) *ImageCompressHandler {
	return &ImageCompressHandler{limits: limits}
}

func (h *ImageCompressHandler) Spec() JobTypeSpec {
	minQ, maxQ := 1, 100
	return JobTypeSpec{
		Type:                 JobTypeImageCompress,
		Name:                 "Image Compress",
		Category:             "image",
		Description:          "Compress JPEG or PNG images with configurable JPEG quality and report exact byte savings.",
		RequiresInputFile:    true,
		AcceptedContentTypes: []string{"image/jpeg", "image/png"},
		Parameters: []ParameterSpec{
			{Name: "quality", Type: "integer", Required: false, Default: 65, Description: "Target JPEG quality (1-100; lower means smaller files)", Min: &minQ, Max: &maxQ},
		},
	}
}

func (h *ImageCompressHandler) Validate(raw json.RawMessage, input *ArtifactInfo) error {
	if input == nil {
		return &ValidationError{Code: "MISSING_INPUT_ARTIFACT", Message: "image.compress requires an uploaded input image"}
	}
	if input.ContentType != "image/jpeg" && input.ContentType != "image/png" {
		return &ValidationError{Code: "UNSUPPORTED_FORMAT", Message: fmt.Sprintf("unsupported image content type %q; expected image/jpeg or image/png", input.ContentType)}
	}
	if len(raw) > 0 {
		var p ImageCompressPayload
		if err := json.Unmarshal(raw, &p); err != nil {
			return &ValidationError{Code: "INVALID_PAYLOAD", Message: fmt.Sprintf("invalid image.compress payload: %v", err)}
		}
		if p.Quality != 0 && (p.Quality < 1 || p.Quality > 100) {
			return &ValidationError{Code: "INVALID_QUALITY", Message: "quality must be between 1 and 100"}
		}
	}
	return nil
}

func (h *ImageCompressHandler) Execute(ctx context.Context, input ExecutionInput) (ExecutionOutput, error) {
	start := time.Now()
	if err := h.Validate(input.Payload, input.InputArtifact); err != nil {
		return ExecutionOutput{}, err
	}

	var p ImageCompressPayload
	if len(input.Payload) > 0 {
		_ = json.Unmarshal(input.Payload, &p)
	}
	if p.Quality == 0 {
		p.Quality = 65
	}

	rcHeader, err := input.OpenArtifact(ctx, input.InputArtifact.StorageKey)
	if err != nil {
		return ExecutionOutput{}, fmt.Errorf("open artifact header: %w", err)
	}
	cfg, format, err := image.DecodeConfig(rcHeader)
	_ = rcHeader.Close()
	if err != nil {
		return ExecutionOutput{}, &ValidationError{Code: "INVALID_IMAGE", Message: fmt.Sprintf("unable to decode image header: %v", err)}
	}
	if err := validateImageBounds(cfg.Width, cfg.Height, h.limits); err != nil {
		return ExecutionOutput{}, err
	}

	if input.EmitProgress != nil {
		input.EmitProgress(fmt.Sprintf("Compressing %dx%d %s at quality %d", cfg.Width, cfg.Height, format, p.Quality), map[string]any{
			"stage":   "compress",
			"quality": p.Quality,
		})
	}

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

	// Flatten alpha onto white matte if source is PNG.
	bounds := srcImg.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), srcImg, bounds.Min, draw.Over)

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: p.Quality}); err != nil {
		return ExecutionOutput{}, fmt.Errorf("encode compressed jpeg: %w", err)
	}

	outName := buildOutputFilename(input.InputArtifact.OriginalFilename, fmt.Sprintf("q%d", p.Quality), ".jpg")
	saved, err := input.SaveArtifact(ctx, OutputArtifact{
		Filename:    outName,
		ContentType: "image/jpeg",
		Reader:      bytes.NewReader(buf.Bytes()),
	})
	if err != nil {
		return ExecutionOutput{}, fmt.Errorf("save compressed artifact: %w", err)
	}

	origBytes := input.InputArtifact.ByteSize
	savedPct := 0.0
	if origBytes > 0 {
		savedPct = math.Round(((float64(origBytes-saved.ByteSize)/float64(origBytes))*100)*100) / 100
	}

	return ExecutionOutput{
		OutputArtifactID: saved.ID,
		Result: map[string]any{
			"source_format":       format,
			"width":               cfg.Width,
			"height":              cfg.Height,
			"quality":             p.Quality,
			"original_bytes":      origBytes,
			"output_bytes":        saved.ByteSize,
			"bytes_saved":         origBytes - saved.ByteSize,
			"percent_saved":       savedPct,
			"output_filename":     saved.Filename,
			"output_content_type": saved.ContentType,
			"output_sha256":       saved.SHA256,
			"processing_ms":       time.Since(start).Milliseconds(),
		},
	}, nil
}
