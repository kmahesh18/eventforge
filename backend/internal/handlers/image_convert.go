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
	"image/png"
	"strconv"
	"strings"
	"time"
)

const JobTypeImageConvert = "image.convert"

// ImageConvertPayload configures an image.convert job.
type ImageConvertPayload struct {
	TargetFormat string `json:"target_format"`          // "jpeg" or "png"
	Quality      int    `json:"quality,omitempty"`      // 1..100 for JPEG
	Background   string `json:"background,omitempty"`   // hex color e.g. "#FFFFFF" when flattening alpha -> JPEG
}

// ImageConvertHandler converts PNG <-> JPEG with intentional alpha compositing.
type ImageConvertHandler struct {
	limits Limits
}

func NewImageConvertHandler(limits Limits) *ImageConvertHandler {
	return &ImageConvertHandler{limits: limits}
}

func (h *ImageConvertHandler) Spec() JobTypeSpec {
	minQ, maxQ := 1, 100
	return JobTypeSpec{
		Type:                 JobTypeImageConvert,
		Name:                 "Image Conversion",
		Category:             "image",
		Description:          "Convert between PNG and JPEG with configurable JPEG quality and intentional transparency matte compositing.",
		RequiresInputFile:    true,
		AcceptedContentTypes: []string{"image/jpeg", "image/png"},
		Parameters: []ParameterSpec{
			{Name: "target_format", Type: "string", Required: true, Default: "jpeg", Description: "Target output format", Options: []string{"jpeg", "png"}},
			{Name: "quality", Type: "integer", Required: false, Default: 85, Description: "JPEG quality (1-100, applicable when converting to JPEG)", Min: &minQ, Max: &maxQ},
			{Name: "background", Type: "string", Required: false, Default: "#FFFFFF", Description: "Hex matte color used to flatten PNG transparency when converting to JPEG"},
		},
	}
}

func (h *ImageConvertHandler) Validate(raw json.RawMessage, input *ArtifactInfo) error {
	if input == nil {
		return &ValidationError{Code: "MISSING_INPUT_ARTIFACT", Message: "image.convert requires an uploaded input image"}
	}
	if input.ContentType != "image/jpeg" && input.ContentType != "image/png" {
		return &ValidationError{Code: "UNSUPPORTED_FORMAT", Message: fmt.Sprintf("unsupported input content type %q; expected image/jpeg or image/png", input.ContentType)}
	}
	var p ImageConvertPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return &ValidationError{Code: "INVALID_PAYLOAD", Message: fmt.Sprintf("invalid image.convert payload: %v", err)}
	}
	target := normalizeFormat(p.TargetFormat)
	if target != "jpeg" && target != "png" {
		return &ValidationError{Code: "INVALID_TARGET_FORMAT", Message: "target_format must be 'jpeg' or 'png'"}
	}
	if p.Quality != 0 && (p.Quality < 1 || p.Quality > 100) {
		return &ValidationError{Code: "INVALID_QUALITY", Message: "quality must be between 1 and 100"}
	}
	if p.Background != "" {
		if _, err := parseHexColor(p.Background); err != nil {
			return &ValidationError{Code: "INVALID_BACKGROUND", Message: err.Error()}
		}
	}
	return nil
}

func (h *ImageConvertHandler) Execute(ctx context.Context, input ExecutionInput) (ExecutionOutput, error) {
	start := time.Now()
	if err := h.Validate(input.Payload, input.InputArtifact); err != nil {
		return ExecutionOutput{}, err
	}

	var p ImageConvertPayload
	if err := json.Unmarshal(input.Payload, &p); err != nil {
		return ExecutionOutput{}, err
	}
	target := normalizeFormat(p.TargetFormat)
	if p.Quality == 0 {
		p.Quality = 85
	}
	bgHex := p.Background
	if bgHex == "" {
		bgHex = "#FFFFFF"
	}
	bgColor, err := parseHexColor(bgHex)
	if err != nil {
		return ExecutionOutput{}, &ValidationError{Code: "INVALID_BACKGROUND", Message: err.Error()}
	}

	// Verify dimensions safely before full decode.
	rcHeader, err := input.OpenArtifact(ctx, input.InputArtifact.StorageKey)
	if err != nil {
		return ExecutionOutput{}, fmt.Errorf("open artifact for header check: %w", err)
	}
	cfg, srcFormat, err := image.DecodeConfig(rcHeader)
	_ = rcHeader.Close()
	if err != nil {
		return ExecutionOutput{}, &ValidationError{Code: "INVALID_IMAGE", Message: fmt.Sprintf("unable to decode image header: %v", err)}
	}
	if srcFormat != "jpeg" && srcFormat != "png" {
		return ExecutionOutput{}, &ValidationError{Code: "UNSUPPORTED_FORMAT", Message: fmt.Sprintf("unsupported image format %q", srcFormat)}
	}
	if err := validateImageBounds(cfg.Width, cfg.Height, h.limits); err != nil {
		return ExecutionOutput{}, err
	}

	if input.EmitProgress != nil {
		input.EmitProgress(fmt.Sprintf("Converting %s to %s", strings.ToUpper(srcFormat), strings.ToUpper(target)), map[string]any{
			"stage":         "convert",
			"source_format": srcFormat,
			"target_format": target,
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

	var buf bytes.Buffer
	var outContentType, ext string
	transparencyFlattened := false

	if target == "jpeg" {
		// JPEG has no alpha channel: composite onto the configured matte color intentionally.
		bounds := srcImg.Bounds()
		flattened := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
		draw.Draw(flattened, flattened.Bounds(), &image.Uniform{C: bgColor}, image.Point{}, draw.Src)
		draw.Draw(flattened, flattened.Bounds(), srcImg, bounds.Min, draw.Over)
		if srcFormat == "png" {
			transparencyFlattened = true
		}

		if err := jpeg.Encode(&buf, flattened, &jpeg.Options{Quality: p.Quality}); err != nil {
			return ExecutionOutput{}, fmt.Errorf("encode jpeg: %w", err)
		}
		outContentType = "image/jpeg"
		ext = ".jpg"
	} else {
		enc := png.Encoder{CompressionLevel: png.DefaultCompression}
		if err := enc.Encode(&buf, srcImg); err != nil {
			return ExecutionOutput{}, fmt.Errorf("encode png: %w", err)
		}
		outContentType = "image/png"
		ext = ".png"
	}

	outName := buildOutputFilename(input.InputArtifact.OriginalFilename, "converted", ext)
	saved, err := input.SaveArtifact(ctx, OutputArtifact{
		Filename:    outName,
		ContentType: outContentType,
		Reader:      bytes.NewReader(buf.Bytes()),
	})
	if err != nil {
		return ExecutionOutput{}, fmt.Errorf("save converted artifact: %w", err)
	}

	durationMs := time.Since(start).Milliseconds()
	return ExecutionOutput{
		OutputArtifactID: saved.ID,
		Result: map[string]any{
			"source_format":          srcFormat,
			"target_format":          target,
			"width":                  cfg.Width,
			"height":                 cfg.Height,
			"quality":                p.Quality,
			"transparency_flattened": transparencyFlattened,
			"matte_background":       bgHex,
			"original_bytes":         input.InputArtifact.ByteSize,
			"output_bytes":           saved.ByteSize,
			"output_filename":        saved.Filename,
			"output_content_type":    saved.ContentType,
			"output_sha256":          saved.SHA256,
			"processing_ms":          durationMs,
		},
	}, nil
}

func normalizeFormat(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "jpg", "jpeg":
		return "jpeg"
	case "png":
		return "png"
	default:
		return strings.ToLower(strings.TrimSpace(s))
	}
}

func parseHexColor(s string) (color.RGBA, error) {
	trimmed := strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(trimmed) != 6 {
		return color.RGBA{}, fmt.Errorf("background must be a 6-digit hex color like #FFFFFF")
	}
	v, err := strconv.ParseUint(trimmed, 16, 32)
	if err != nil {
		return color.RGBA{}, fmt.Errorf("invalid hex color %q", s)
	}
	return color.RGBA{
		R: uint8((v >> 16) & 0xFF),
		G: uint8((v >> 8) & 0xFF),
		B: uint8(v & 0xFF),
		A: 0xFF,
	}, nil
}
