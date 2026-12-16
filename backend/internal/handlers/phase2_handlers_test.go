package handlers

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/kmahesh18/eventforge/backend/internal/storage"
)

func TestImageCompressHandler(t *testing.T) {
	store, err := storage.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStore: %v", err)
	}
	raw := makeTestPNG(t, 400, 300, false)
	putRes, err := store.Put(context.Background(), bytes.NewReader(raw), 10<<20)
	if err != nil {
		t.Fatalf("Put: %v", err)
	}

	h := NewImageCompressHandler(Limits{MaxImagePixels: 10_000_000, MaxImageDimension: 5000})
	out, err := h.Execute(context.Background(), ExecutionInput{
		JobID:   "job-compress-1",
		Payload: json.RawMessage(`{"quality":55}`),
		InputArtifact: &ArtifactInfo{
			ID:               "in-c1",
			OriginalFilename: "banner.png",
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
			return SavedArtifact{ID: "out-c1", Filename: o.Filename, ContentType: o.ContentType, ByteSize: res.ByteSize, SHA256: res.SHA256}, nil
		},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if out.Result["quality"] != 55 || out.OutputArtifactID != "out-c1" {
		t.Fatalf("unexpected compress result: %+v", out.Result)
	}
}

func TestCSVAnalyzeHandler(t *testing.T) {
	store, err := storage.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStore: %v", err)
	}
	csvData := "name,age,score,active\nAlice,30,95.5,true\nBob,,88.0,false\nCharlie,25,91.5,true\n"
	putRes, err := store.Put(context.Background(), strings.NewReader(csvData), 10<<20)
	if err != nil {
		t.Fatalf("Put: %v", err)
	}

	h := NewCSVAnalyzeHandler()
	out, err := h.Execute(context.Background(), ExecutionInput{
		JobID:   "job-csv-1",
		Payload: json.RawMessage(`{"has_header":true,"delimiter":","}`),
		InputArtifact: &ArtifactInfo{
			ID:               "in-csv1",
			OriginalFilename: "users.csv",
			ContentType:      "text/csv",
			ByteSize:         putRes.ByteSize,
			StorageKey:       putRes.StorageKey,
		},
		OpenArtifact: store.Open,
		SaveArtifact: func(ctx context.Context, o OutputArtifact) (SavedArtifact, error) {
			res, err := store.Put(ctx, o.Reader, 10<<20)
			if err != nil {
				return SavedArtifact{}, err
			}
			return SavedArtifact{ID: "out-csv1", Filename: o.Filename, ContentType: o.ContentType, ByteSize: res.ByteSize, SHA256: res.SHA256}, nil
		},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if out.Result["row_count"] != int64(3) || out.Result["column_count"] != 4 || out.Result["total_missing_values"] != int64(1) {
		t.Fatalf("unexpected csv summary: %+v", out.Result)
	}
}

func TestArchiveZipHandlerWithDuplicateFilenames(t *testing.T) {
	store, err := storage.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStore: %v", err)
	}
	p1, _ := store.Put(context.Background(), strings.NewReader("first-file"), 10<<20)
	p2, _ := store.Put(context.Background(), strings.NewReader("second-file"), 10<<20)

	artMap := map[string]ArtifactInfo{
		"a1": {ID: "a1", OriginalFilename: "../evil/report.txt", StorageKey: p1.StorageKey},
		"a2": {ID: "a2", OriginalFilename: "report.txt", StorageKey: p2.StorageKey},
	}

	var savedKey string
	h := NewArchiveZipHandler()
	out, err := h.Execute(context.Background(), ExecutionInput{
		JobID:   "job-zip-1",
		Payload: json.RawMessage(`{"artifact_ids":["a1","a2"],"archive_name":"docs.zip"}`),
		OpenArtifactByID: func(ctx context.Context, id string) (ArtifactInfo, io.ReadCloser, error) {
			info := artMap[id]
			rc, err := store.Open(ctx, info.StorageKey)
			return info, rc, err
		},
		SaveArtifact: func(ctx context.Context, o OutputArtifact) (SavedArtifact, error) {
			res, err := store.Put(ctx, o.Reader, 10<<20)
			if err != nil {
				return SavedArtifact{}, err
			}
			savedKey = res.StorageKey
			return SavedArtifact{ID: "out-zip1", Filename: o.Filename, ContentType: o.ContentType, ByteSize: res.ByteSize, SHA256: res.SHA256}, nil
		},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if out.Result["file_count"] != 2 {
		t.Fatalf("file_count = %v, want 2", out.Result["file_count"])
	}

	rc, err := store.Open(context.Background(), savedKey)
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	zipBytes, _ := io.ReadAll(rc)
	_ = rc.Close()

	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("zip.NewReader: %v", err)
	}
	if len(zr.File) != 2 || zr.File[0].Name != "report.txt" || zr.File[1].Name != "report-2.txt" {
		t.Fatalf("unexpected zip entries: %+v", []string{zr.File[0].Name, zr.File[1].Name})
	}
}
