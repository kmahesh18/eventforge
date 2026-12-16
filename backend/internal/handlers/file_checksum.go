package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"time"
)

const JobTypeFileChecksum = "file.checksum"

// FileChecksumHandler computes a streamed SHA-256 digest with constant memory usage.
type FileChecksumHandler struct{}

func NewFileChecksumHandler() *FileChecksumHandler {
	return &FileChecksumHandler{}
}

func (h *FileChecksumHandler) Spec() JobTypeSpec {
	return JobTypeSpec{
		Type:                 JobTypeFileChecksum,
		Name:                 "File Checksum",
		Category:             "integrity",
		Description:          "Compute a cryptographic SHA-256 checksum for any uploaded file using streamed constant-memory I/O.",
		RequiresInputFile:    true,
		AcceptedContentTypes: []string{"*/*"},
		Parameters: []ParameterSpec{
			{Name: "algorithm", Type: "string", Required: false, Default: "sha256", Description: "Hash algorithm (Phase 1 supports sha256)", Options: []string{"sha256"}},
		},
	}
}

type fileChecksumPayload struct {
	Algorithm string `json:"algorithm,omitempty"`
}

func (h *FileChecksumHandler) Validate(raw json.RawMessage, input *ArtifactInfo) error {
	if input == nil {
		return &ValidationError{Code: "MISSING_INPUT_ARTIFACT", Message: "file.checksum requires an uploaded input file"}
	}
	if len(raw) > 0 {
		var p fileChecksumPayload
		if err := json.Unmarshal(raw, &p); err != nil {
			return &ValidationError{Code: "INVALID_PAYLOAD", Message: fmt.Sprintf("invalid file.checksum payload: %v", err)}
		}
		if p.Algorithm != "" && p.Algorithm != "sha256" {
			return &ValidationError{Code: "UNSUPPORTED_ALGORITHM", Message: fmt.Sprintf("unsupported algorithm %q; only sha256 is supported", p.Algorithm)}
		}
	}
	return nil
}

func (h *FileChecksumHandler) Execute(ctx context.Context, input ExecutionInput) (ExecutionOutput, error) {
	start := time.Now()
	if err := h.Validate(input.Payload, input.InputArtifact); err != nil {
		return ExecutionOutput{}, err
	}

	rc, err := input.OpenArtifact(ctx, input.InputArtifact.StorageKey)
	if err != nil {
		return ExecutionOutput{}, fmt.Errorf("open artifact: %w", err)
	}
	defer rc.Close()

	hasher := sha256.New()
	buf := make([]byte, 32*1024)
	var totalBytes int64

	for {
		if err := ctx.Err(); err != nil {
			return ExecutionOutput{}, err
		}
		n, readErr := rc.Read(buf)
		if n > 0 {
			_, _ = hasher.Write(buf[:n])
			totalBytes += int64(n)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return ExecutionOutput{}, fmt.Errorf("read artifact stream: %w", readErr)
		}
	}

	digest := hex.EncodeToString(hasher.Sum(nil))
	durationMs := time.Since(start).Milliseconds()

	return ExecutionOutput{
		Result: map[string]any{
			"algorithm":     "sha256",
			"sha256":        digest,
			"filename":      input.InputArtifact.OriginalFilename,
			"content_type":  input.InputArtifact.ContentType,
			"byte_size":     totalBytes,
			"processing_ms": durationMs,
		},
	}, nil
}
