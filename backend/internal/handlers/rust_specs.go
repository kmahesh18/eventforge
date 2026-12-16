package handlers

import (
	"context"
	"encoding/json"
	"fmt"
)

const (
	JobTypeImageThumbnail = "image.thumbnail"
	JobTypeImageTransform = "image.transform"
	JobTypeFileBlake3     = "file.blake3"
	JobTypeDatasetInspect = "dataset.inspect"
)

// SupportedRuntimesForType returns which runtimes can execute a given job type.
func SupportedRuntimesForType(jobType string) []string {
	switch jobType {
	case JobTypeImageResize, JobTypeImageConvert, JobTypeImageCompress, JobTypeFileChecksum:
		return []string{"go", "rust"}
	case JobTypeImageThumbnail, JobTypeImageTransform, JobTypeFileBlake3, JobTypeDatasetInspect:
		return []string{"rust"}
	default:
		return []string{"go"}
	}
}

// ResolveEffectiveRuntime validates a requested runtime ("auto", "go", "rust") against
// the job type's supported runtimes and returns the RabbitMQ routing lane ("auto", "go", or "rust").
func ResolveEffectiveRuntime(jobType, requested string) (string, error) {
	if requested == "" {
		requested = "auto"
	}
	if requested != "auto" && requested != "go" && requested != "rust" {
		return "", &ValidationError{
			Code:    "INVALID_RUNTIME",
			Message: fmt.Sprintf("invalid requested_runtime %q; expected auto, go, or rust", requested),
		}
	}
	supported := SupportedRuntimesForType(jobType)
	hasGo, hasRust := false, false
	for _, rt := range supported {
		if rt == "go" {
			hasGo = true
		}
		if rt == "rust" {
			hasRust = true
		}
	}

	switch requested {
	case "go":
		if !hasGo {
			return "", &ValidationError{
				Code:    "RUNTIME_INCOMPATIBLE",
				Message: fmt.Sprintf("operation %q is only supported by the Rust worker runtime", jobType),
			}
		}
		return "go", nil
	case "rust":
		if !hasRust {
			return "", &ValidationError{
				Code:    "RUNTIME_INCOMPATIBLE",
				Message: fmt.Sprintf("operation %q is only supported by the Go worker runtime", jobType),
			}
		}
		return "rust", nil
	default: // "auto"
		if hasGo && hasRust {
			return "auto", nil
		}
		if hasRust {
			return "rust", nil
		}
		return "go", nil
	}
}

// rustRemoteHandler registers validation + API discovery specs on the Go API
// for operations executed exclusively by Rust workers.
type rustRemoteHandler struct {
	spec     JobTypeSpec
	validate func(raw json.RawMessage, input *ArtifactInfo) error
}

func (h *rustRemoteHandler) Spec() JobTypeSpec { return h.spec }
func (h *rustRemoteHandler) Validate(raw json.RawMessage, input *ArtifactInfo) error {
	return h.validate(raw, input)
}
func (h *rustRemoteHandler) Execute(_ context.Context, _ ExecutionInput) (ExecutionOutput, error) {
	return ExecutionOutput{}, &ValidationError{
		Code:    "RUNTIME_INCOMPATIBLE",
		Message: fmt.Sprintf("%s must be executed by a Rust worker", h.spec.Type),
	}
}

// RustSpecHandlers returns API-level specs + validators for the 4 Rust-only operations.
func RustSpecHandlers() []Handler {
	minThumb, maxThumb := 16, 2048
	return []Handler{
		&rustRemoteHandler{
			spec: JobTypeSpec{
				Type:                 JobTypeImageThumbnail,
				Name:                 "Image Thumbnail (Rust)",
				Category:             "image",
				Description:          "Fast Rust thumbnail generation fitting within a square bounding box.",
				RequiresInputFile:    true,
				AcceptedContentTypes: []string{"image/jpeg", "image/png"},
				SupportedRuntimes:    []string{"rust"},
				Parameters: []ParameterSpec{
					{Name: "size", Type: "integer", Required: false, Default: 256, Description: "Maximum width/height in pixels", Min: &minThumb, Max: &maxThumb},
				},
			},
			validate: func(raw json.RawMessage, input *ArtifactInfo) error {
				if input == nil {
					return &ValidationError{Code: "MISSING_INPUT_ARTIFACT", Message: "image.thumbnail requires an uploaded image"}
				}
				if input.ContentType != "image/jpeg" && input.ContentType != "image/png" {
					return &ValidationError{Code: "UNSUPPORTED_FORMAT", Message: "image.thumbnail accepts image/jpeg or image/png"}
				}
				if len(raw) > 0 {
					var p struct {
						Size int `json:"size"`
					}
					if err := json.Unmarshal(raw, &p); err != nil {
						return &ValidationError{Code: "INVALID_PAYLOAD", Message: err.Error()}
					}
					if p.Size != 0 && (p.Size < 16 || p.Size > 2048) {
						return &ValidationError{Code: "INVALID_DIMENSIONS", Message: "size must be between 16 and 2048"}
					}
				}
				return nil
			},
		},
		&rustRemoteHandler{
			spec: JobTypeSpec{
				Type:                 JobTypeImageTransform,
				Name:                 "Image Transform (Rust)",
				Category:             "image",
				Description:          "Rust-accelerated rotation (90/180/270), horizontal/vertical flip, validated crop, and optional grayscale.",
				RequiresInputFile:    true,
				AcceptedContentTypes: []string{"image/jpeg", "image/png"},
				SupportedRuntimes:    []string{"rust"},
				Parameters: []ParameterSpec{
					{Name: "rotate", Type: "integer", Required: false, Default: 0, Description: "Clockwise rotation degrees (0, 90, 180, 270)"},
					{Name: "flip_horizontal", Type: "boolean", Required: false, Default: false, Description: "Mirror horizontally"},
					{Name: "flip_vertical", Type: "boolean", Required: false, Default: false, Description: "Mirror vertically"},
					{Name: "grayscale", Type: "boolean", Required: false, Default: false, Description: "Convert to grayscale"},
				},
			},
			validate: func(raw json.RawMessage, input *ArtifactInfo) error {
				if input == nil {
					return &ValidationError{Code: "MISSING_INPUT_ARTIFACT", Message: "image.transform requires an uploaded image"}
				}
				if input.ContentType != "image/jpeg" && input.ContentType != "image/png" {
					return &ValidationError{Code: "UNSUPPORTED_FORMAT", Message: "image.transform accepts image/jpeg or image/png"}
				}
				if len(raw) > 0 {
					var p struct {
						Rotate int `json:"rotate"`
					}
					if err := json.Unmarshal(raw, &p); err != nil {
						return &ValidationError{Code: "INVALID_PAYLOAD", Message: err.Error()}
					}
					if p.Rotate != 0 && p.Rotate != 90 && p.Rotate != 180 && p.Rotate != 270 {
						return &ValidationError{Code: "INVALID_ROTATION", Message: "rotate must be 0, 90, 180, or 270"}
					}
				}
				return nil
			},
		},
		&rustRemoteHandler{
			spec: JobTypeSpec{
				Type:                 JobTypeFileBlake3,
				Name:                 "BLAKE3 Checksum (Rust)",
				Category:             "integrity",
				Description:          "High-speed streamed BLAKE3 cryptographic hash computed by Rust.",
				RequiresInputFile:    true,
				AcceptedContentTypes: []string{"*/*"},
				SupportedRuntimes:    []string{"rust"},
				Parameters:           []ParameterSpec{},
			},
			validate: func(_ json.RawMessage, input *ArtifactInfo) error {
				if input == nil {
					return &ValidationError{Code: "MISSING_INPUT_ARTIFACT", Message: "file.blake3 requires an uploaded file"}
				}
				return nil
			},
		},
		&rustRemoteHandler{
			spec: JobTypeSpec{
				Type:                 JobTypeDatasetInspect,
				Name:                 "Dataset Inspect (Rust)",
				Category:             "data",
				Description:          "Bounded-memory Rust image dataset analyzer: dimensions, duplicates via BLAKE3, corrupt file detection, optional RGB stats, and downloadable JSON & CSV manifests.",
				RequiresInputFile:    false,
				AcceptedContentTypes: []string{"image/jpeg", "image/png"},
				SupportedRuntimes:    []string{"rust"},
				Parameters: []ParameterSpec{
					{Name: "artifact_ids", Type: "array", Required: true, Description: "List of uploaded image artifact UUIDs"},
					{Name: "include_rgb_stats", Type: "boolean", Required: false, Default: false, Description: "Compute per-image mean RGB channel values"},
				},
			},
			validate: func(raw json.RawMessage, input *ArtifactInfo) error {
				var p struct {
					ArtifactIDs []string `json:"artifact_ids"`
				}
				if len(raw) > 0 {
					if err := json.Unmarshal(raw, &p); err != nil {
						return &ValidationError{Code: "INVALID_PAYLOAD", Message: err.Error()}
					}
				}
				if len(p.ArtifactIDs) == 0 && input == nil {
					return &ValidationError{Code: "MISSING_ARTIFACTS", Message: "dataset.inspect requires artifact_ids or an input_artifact_id"}
				}
				if len(p.ArtifactIDs) > 200 {
					return &ValidationError{Code: "TOO_MANY_ARTIFACTS", Message: "dataset.inspect supports up to 200 artifacts per job"}
				}
				return nil
			},
		},
	}
}
