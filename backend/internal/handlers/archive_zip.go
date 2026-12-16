package handlers

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"
)

const (
	JobTypeArchiveZip = "archive.zip"
	maxZipArtifacts   = 100
)

// ArchiveZipPayload specifies artifact IDs to package into a streamed ZIP archive.
type ArchiveZipPayload struct {
	ArtifactIDs []string `json:"artifact_ids"`
	ArchiveName string   `json:"archive_name,omitempty"`
}

// ArchiveZipHandler packages previously uploaded artifacts into a streamed ZIP file
// with sanitized, collision-free filenames.
type ArchiveZipHandler struct{}

func NewArchiveZipHandler() *ArchiveZipHandler {
	return &ArchiveZipHandler{}
}

func (h *ArchiveZipHandler) Spec() JobTypeSpec {
	return JobTypeSpec{
		Type:                 JobTypeArchiveZip,
		Name:                 "Archive ZIP",
		Category:             "archive",
		Description:          "Package one or more uploaded artifacts into a streamed ZIP archive with filename sanitization and collision handling.",
		RequiresInputFile:    false,
		AcceptedContentTypes: []string{"*/*"},
		Parameters: []ParameterSpec{
			{Name: "artifact_ids", Type: "array", Required: false, Description: "List of artifact UUIDs to include (defaults to input_artifact_id if omitted)"},
			{Name: "archive_name", Type: "string", Required: false, Default: "eventforge-bundle.zip", Description: "Output ZIP filename"},
		},
	}
}

func (h *ArchiveZipHandler) Validate(raw json.RawMessage, input *ArtifactInfo) error {
	var p ArchiveZipPayload
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return &ValidationError{Code: "INVALID_PAYLOAD", Message: fmt.Sprintf("invalid archive.zip payload: %v", err)}
		}
	}
	if len(p.ArtifactIDs) == 0 && input == nil {
		return &ValidationError{Code: "MISSING_ARTIFACTS", Message: "archive.zip requires artifact_ids or an input_artifact_id"}
	}
	if len(p.ArtifactIDs) > maxZipArtifacts {
		return &ValidationError{Code: "TOO_MANY_ARTIFACTS", Message: fmt.Sprintf("archive.zip supports at most %d artifacts", maxZipArtifacts)}
	}
	return nil
}

func (h *ArchiveZipHandler) Execute(ctx context.Context, input ExecutionInput) (ExecutionOutput, error) {
	start := time.Now()
	if err := h.Validate(input.Payload, input.InputArtifact); err != nil {
		return ExecutionOutput{}, err
	}

	var p ArchiveZipPayload
	if len(input.Payload) > 0 {
		_ = json.Unmarshal(input.Payload, &p)
	}
	ids := p.ArtifactIDs
	if len(ids) == 0 && input.InputArtifact != nil {
		ids = []string{input.InputArtifact.ID}
	}

	if input.OpenArtifactByID == nil {
		return ExecutionOutput{}, fmt.Errorf("worker missing OpenArtifactByID capability")
	}

	archiveName := strings.TrimSpace(p.ArchiveName)
	if archiveName == "" {
		archiveName = "eventforge-bundle.zip"
	}
	archiveName = SanitizeZipEntryName(archiveName)
	if !strings.HasSuffix(strings.ToLower(archiveName), ".zip") {
		archiveName += ".zip"
	}

	// Stream ZIP directly through an io.Pipe into storage.Put so memory stays bounded!
	pr, pw := io.Pipe()
	type zipSummary struct {
		entries    []string
		totalBytes int64
		err        error
	}
	doneCh := make(chan zipSummary, 1)

	go func() {
		zw := zip.NewWriter(pw)
		usedNames := make(map[string]int)
		entries := make([]string, 0, len(ids))
		var rawBytes int64

		for _, artID := range ids {
			if err := ctx.Err(); err != nil {
				_ = zw.Close()
				_ = pw.CloseWithError(err)
				doneCh <- zipSummary{err: err}
				return
			}
			info, rc, err := input.OpenArtifactByID(ctx, artID)
			if err != nil {
				_ = zw.Close()
				_ = pw.CloseWithError(err)
				doneCh <- zipSummary{err: fmt.Errorf("open artifact %s: %w", artID, err)}
				return
			}

			entryName := DeduplicateFilename(SanitizeZipEntryName(info.OriginalFilename), usedNames)
			w, err := zw.Create(entryName)
			if err != nil {
				_ = rc.Close()
				_ = zw.Close()
				_ = pw.CloseWithError(err)
				doneCh <- zipSummary{err: err}
				return
			}
			n, copyErr := io.Copy(w, rc)
			_ = rc.Close()
			if copyErr != nil {
				_ = zw.Close()
				_ = pw.CloseWithError(copyErr)
				doneCh <- zipSummary{err: copyErr}
				return
			}
			rawBytes += n
			entries = append(entries, entryName)
		}

		if err := zw.Close(); err != nil {
			_ = pw.CloseWithError(err)
			doneCh <- zipSummary{err: err}
			return
		}
		_ = pw.Close()
		doneCh <- zipSummary{entries: entries, totalBytes: rawBytes}
	}()

	saved, saveErr := input.SaveArtifact(ctx, OutputArtifact{
		Filename:    archiveName,
		ContentType: "application/zip",
		Reader:      pr,
	})
	_ = pr.Close()
	summary := <-doneCh
	if summary.err != nil {
		return ExecutionOutput{}, summary.err
	}
	if saveErr != nil {
		return ExecutionOutput{}, fmt.Errorf("save zip archive: %w", saveErr)
	}

	return ExecutionOutput{
		OutputArtifactID: saved.ID,
		Result: map[string]any{
			"archive_name":        saved.Filename,
			"file_count":          len(summary.entries),
			"entries":             summary.entries,
			"uncompressed_bytes":  summary.totalBytes,
			"compressed_bytes":    saved.ByteSize,
			"output_sha256":       saved.SHA256,
			"output_content_type": saved.ContentType,
			"processing_ms":       time.Since(start).Milliseconds(),
		},
	}, nil
}

// SanitizeZipEntryName strips directory components and unsafe characters.
func SanitizeZipEntryName(name string) string {
	base := filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	if base == "" || base == "." || base == ".." || base == "/" {
		return "file.bin"
	}
	clean := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, base)
	return strings.TrimLeft(clean, ".")
}

// DeduplicateFilename appends -2, -3, etc. before the extension on filename collisions.
func DeduplicateFilename(name string, used map[string]int) string {
	key := strings.ToLower(name)
	count := used[key]
	used[key] = count + 1
	if count == 0 {
		return name
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	return fmt.Sprintf("%s-%d%s", stem, count+1, ext)
}
