package handlers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"testing"

	"github.com/kmahesh18/eventforge/backend/internal/storage"
)

func makeTestPNG(t *testing.T, w, h int, withAlpha bool) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			a := uint8(255)
			if withAlpha && x < w/2 {
				a = 0 // transparent left half
			}
			img.SetNRGBA(x, y, color.NRGBA{R: 234, G: 87, B: 44, A: a})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode test png: %v", err)
	}
	return buf.Bytes()
}

func TestImageResizeHandler(t *testing.T) {
	store, err := storage.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStore: %v", err)
	}
	raw := makeTestPNG(t, 400, 200, false)
	putRes, err := store.Put(context.Background(), bytes.NewReader(raw), 10<<20)
	if err != nil {
		t.Fatalf("Put: %v", err)
	}

	h := NewImageResizeHandler(Limits{MaxImagePixels: 10_000_000, MaxImageDimension: 5000})
	var savedKey string

	out, err := h.Execute(context.Background(), ExecutionInput{
		JobID:   "job-resize-1",
		Payload: json.RawMessage(`{"width":200,"preserve_aspect_ratio":true}`),
		InputArtifact: &ArtifactInfo{
			ID:               "in-1",
			OriginalFilename: "photo.png",
			ContentType:      "image/png",
			ByteSize:         putRes.ByteSize,
			StorageKey:       putRes.StorageKey,
		},
		OpenArtifact: store.Open,
		SaveArtifact: func(ctx context.Context, o OutputArtifact) (SavedArtifact, error) {
			res, err := store.Put(ctx, o.Reader, 10<<20)
			if err != nil {
				return SavedArtifact{}, err
			}
			savedKey = res.StorageKey
			return SavedArtifact{
				ID:          "out-1",
				Filename:    o.Filename,
				ContentType: o.ContentType,
				ByteSize:    res.ByteSize,
				SHA256:      res.SHA256,
			}, nil
		},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	if out.Result["final_width"] != 200 || out.Result["final_height"] != 100 {
		t.Fatalf("unexpected dimensions: %v x %v", out.Result["final_width"], out.Result["final_height"])
	}

	rc, err := store.Open(context.Background(), savedKey)
	if err != nil {
		t.Fatalf("Open output: %v", err)
	}
	defer rc.Close()
	cfg, format, err := image.DecodeConfig(rc)
	if err != nil {
		t.Fatalf("DecodeConfig output: %v", err)
	}
	if format != "png" || cfg.Width != 200 || cfg.Height != 100 {
		t.Fatalf("decoded output mismatch: format=%s %dx%d", format, cfg.Width, cfg.Height)
	}
}

func TestImageConvertHandlerPNGToJPEGWithTransparency(t *testing.T) {
	store, err := storage.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStore: %v", err)
	}
	raw := makeTestPNG(t, 120, 80, true)
	putRes, err := store.Put(context.Background(), bytes.NewReader(raw), 10<<20)
	if err != nil {
		t.Fatalf("Put: %v", err)
	}

	h := NewImageConvertHandler(Limits{MaxImagePixels: 10_000_000, MaxImageDimension: 5000})
	var savedKey string

	out, err := h.Execute(context.Background(), ExecutionInput{
		JobID:   "job-convert-1",
		Payload: json.RawMessage(`{"target_format":"jpeg","quality":90,"background":"#FFFFFF"}`),
		InputArtifact: &ArtifactInfo{
			ID:               "in-2",
			OriginalFilename: "logo.png",
			ContentType:      "image/png",
			ByteSize:         putRes.ByteSize,
			StorageKey:       putRes.StorageKey,
		},
		OpenArtifact: store.Open,
		SaveArtifact: func(ctx context.Context, o OutputArtifact) (SavedArtifact, error) {
			res, err := store.Put(ctx, o.Reader, 10<<20)
			if err != nil {
				return SavedArtifact{}, err
			}
			savedKey = res.StorageKey
			return SavedArtifact{
				ID:          "out-2",
				Filename:    o.Filename,
				ContentType: o.ContentType,
				ByteSize:    res.ByteSize,
				SHA256:      res.SHA256,
			}, nil
		},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	if out.Result["target_format"] != "jpeg" || out.Result["transparency_flattened"] != true {
		t.Fatalf("unexpected convert result: %+v", out.Result)
	}

	rc, err := store.Open(context.Background(), savedKey)
	if err != nil {
		t.Fatalf("Open output: %v", err)
	}
	defer rc.Close()
	img, format, err := image.Decode(rc)
	if err != nil {
		t.Fatalf("Decode output: %v", err)
	}
	if format != "jpeg" {
		t.Fatalf("expected jpeg output, got %s", format)
	}
	// Left transparent pixel should have been composited onto white matte (#FFFFFF).
	r, g, b, _ := img.At(5, 5).RGBA()
	if r>>8 < 245 || g>>8 < 245 || b>>8 < 245 {
		t.Fatalf("expected white matte at (5,5), got RGB=(%d,%d,%d)", r>>8, g>>8, b>>8)
	}
}

func TestFileChecksumHandler(t *testing.T) {
	store, err := storage.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStore: %v", err)
	}
	content := bytes.Repeat([]byte("eventforge-checksum-stream-"), 5000)
	expected := sha256.Sum256(content)
	putRes, err := store.Put(context.Background(), bytes.NewReader(content), 10<<20)
	if err != nil {
		t.Fatalf("Put: %v", err)
	}

	h := NewFileChecksumHandler()
	out, err := h.Execute(context.Background(), ExecutionInput{
		JobID:   "job-hash-1",
		Payload: json.RawMessage(`{"algorithm":"sha256"}`),
		InputArtifact: &ArtifactInfo{
			ID:               "in-3",
			OriginalFilename: "archive.bin",
			ContentType:      "application/octet-stream",
			ByteSize:         putRes.ByteSize,
			StorageKey:       putRes.StorageKey,
		},
		OpenArtifact: func(ctx context.Context, key string) (io.ReadCloser, error) {
			return store.Open(ctx, key)
		},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got := out.Result["sha256"]; got != hex.EncodeToString(expected[:]) {
		t.Fatalf("checksum mismatch: got %v, want %s", got, hex.EncodeToString(expected[:]))
	}
}
