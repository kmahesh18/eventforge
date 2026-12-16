package handlers

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	JobTypeCSVAnalyze = "csv.analyze"
	maxCSVColumns     = 256
	maxCSVRows        = 500_000
)

// CSVAnalyzePayload configures a csv.analyze job.
type CSVAnalyzePayload struct {
	HasHeader *bool  `json:"has_header,omitempty"`
	Delimiter string `json:"delimiter,omitempty"` // default ","
}

func (p CSVAnalyzePayload) hasHeader() bool {
	if p.HasHeader == nil {
		return true
	}
	return *p.HasHeader
}

type columnStats struct {
	Name          string   `json:"name"`
	InferredType  string   `json:"inferred_type"`
	NonEmptyCount int64    `json:"non_empty_count"`
	MissingCount  int64    `json:"missing_count"`
	Min           *float64 `json:"min,omitempty"`
	Max           *float64 `json:"max,omitempty"`
	Mean          *float64 `json:"mean,omitempty"`

	intCount   int64
	floatCount int64
	boolCount  int64
	strCount   int64
	sum        float64
	minVal     float64
	maxVal     float64
	hasNumeric bool
}

// CSVAnalyzeHandler streams a CSV file row-by-row in bounded memory, infers column types,
// computes missing value counts and numeric summaries, and outputs a downloadable JSON report.
type CSVAnalyzeHandler struct{}

func NewCSVAnalyzeHandler() *CSVAnalyzeHandler {
	return &CSVAnalyzeHandler{}
}

func (h *CSVAnalyzeHandler) Spec() JobTypeSpec {
	return JobTypeSpec{
		Type:                 JobTypeCSVAnalyze,
		Name:                 "CSV Analyze",
		Category:             "data",
		Description:          "Streamed CSV profiler computing row/column counts, missing values, inferred column types, numeric summaries, and a downloadable JSON report.",
		RequiresInputFile:    true,
		AcceptedContentTypes: []string{"text/csv", "text/plain", "application/octet-stream"},
		Parameters: []ParameterSpec{
			{Name: "has_header", Type: "boolean", Required: false, Default: true, Description: "Treat the first row as column names"},
			{Name: "delimiter", Type: "string", Required: false, Default: ",", Description: "Single-character field delimiter (comma, semicolon, or tab)"},
		},
	}
}

func (h *CSVAnalyzeHandler) Validate(raw json.RawMessage, input *ArtifactInfo) error {
	if input == nil {
		return &ValidationError{Code: "MISSING_INPUT_ARTIFACT", Message: "csv.analyze requires an uploaded CSV file"}
	}
	if len(raw) > 0 {
		var p CSVAnalyzePayload
		if err := json.Unmarshal(raw, &p); err != nil {
			return &ValidationError{Code: "INVALID_PAYLOAD", Message: fmt.Sprintf("invalid csv.analyze payload: %v", err)}
		}
		if p.Delimiter != "" && len([]rune(p.Delimiter)) != 1 {
			return &ValidationError{Code: "INVALID_DELIMITER", Message: "delimiter must be a single character"}
		}
	}
	return nil
}

func (h *CSVAnalyzeHandler) Execute(ctx context.Context, input ExecutionInput) (ExecutionOutput, error) {
	start := time.Now()
	if err := h.Validate(input.Payload, input.InputArtifact); err != nil {
		return ExecutionOutput{}, err
	}

	var p CSVAnalyzePayload
	if len(input.Payload) > 0 {
		_ = json.Unmarshal(input.Payload, &p)
	}
	delim := ','
	if p.Delimiter != "" {
		delim = []rune(p.Delimiter)[0]
	}

	rc, err := input.OpenArtifact(ctx, input.InputArtifact.StorageKey)
	if err != nil {
		return ExecutionOutput{}, fmt.Errorf("open csv artifact: %w", err)
	}
	defer rc.Close()

	reader := csv.NewReader(rc)
	reader.Comma = delim
	reader.FieldsPerRecord = -1 // allow ragged rows and count missing cells cleanly
	reader.LazyQuotes = true

	var cols []*columnStats
	var rowCount int64
	var totalMissing int64

	firstRow, err := reader.Read()
	if errors.Is(err, io.EOF) {
		return ExecutionOutput{}, &ValidationError{Code: "EMPTY_CSV", Message: "CSV file is empty"}
	}
	if err != nil {
		return ExecutionOutput{}, &ValidationError{Code: "INVALID_CSV", Message: fmt.Sprintf("failed to parse CSV header: %v", err)}
	}
	if len(firstRow) == 0 || len(firstRow) > maxCSVColumns {
		return ExecutionOutput{}, &ValidationError{Code: "INVALID_COLUMN_COUNT", Message: fmt.Sprintf("CSV column count must be between 1 and %d", maxCSVColumns)}
	}

	cols = make([]*columnStats, len(firstRow))
	for i, cell := range firstRow {
		name := fmt.Sprintf("col_%d", i+1)
		if p.hasHeader() && strings.TrimSpace(cell) != "" {
			name = strings.TrimSpace(strings.TrimPrefix(cell, "\uFEFF"))
		}
		cols[i] = &columnStats{Name: name}
	}

	processRow := func(rec []string) {
		rowCount++
		for i, col := range cols {
			val := ""
			if i < len(rec) {
				val = strings.TrimSpace(rec[i])
			}
			if val == "" {
				col.MissingCount++
				totalMissing++
				continue
			}
			col.NonEmptyCount++

			if iv, err := strconv.ParseInt(val, 10, 64); err == nil {
				col.intCount++
				fv := float64(iv)
				recordNumeric(col, fv)
				continue
			}
			if fv, err := strconv.ParseFloat(val, 64); err == nil && !math.IsNaN(fv) && !math.IsInf(fv, 0) {
				col.floatCount++
				recordNumeric(col, fv)
				continue
			}
			lower := strings.ToLower(val)
			if lower == "true" || lower == "false" {
				col.boolCount++
				continue
			}
			col.strCount++
		}
	}

	if !p.hasHeader() {
		processRow(firstRow)
	}

	for {
		if err := ctx.Err(); err != nil {
			return ExecutionOutput{}, err
		}
		rec, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return ExecutionOutput{}, &ValidationError{Code: "INVALID_CSV", Message: fmt.Sprintf("CSV parse error at row %d: %v", rowCount+1, err)}
		}
		if rowCount >= maxCSVRows {
			return ExecutionOutput{}, &ValidationError{Code: "ROW_LIMIT_EXCEEDED", Message: fmt.Sprintf("CSV exceeds maximum supported rows (%d)", maxCSVRows)}
		}
		processRow(rec)
	}

	summaries := make([]columnStats, 0, len(cols))
	for _, c := range cols {
		c.InferredType = inferType(c)
		if c.hasNumeric && (c.InferredType == "integer" || c.InferredType == "float") {
			minV := c.minVal
			maxV := c.maxVal
			meanV := math.Round((c.sum/float64(c.intCount+c.floatCount))*10000) / 10000
			c.Min = &minV
			c.Max = &maxV
			c.Mean = &meanV
		}
		summaries = append(summaries, *c)
	}

	report := map[string]any{
		"filename":             input.InputArtifact.OriginalFilename,
		"row_count":            rowCount,
		"column_count":         len(cols),
		"total_missing_values": totalMissing,
		"columns":              summaries,
		"processing_ms":        time.Since(start).Milliseconds(),
	}

	reportBytes, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return ExecutionOutput{}, fmt.Errorf("marshal csv report: %w", err)
	}

	outName := buildOutputFilename(input.InputArtifact.OriginalFilename, "analysis", ".json")
	saved, err := input.SaveArtifact(ctx, OutputArtifact{
		Filename:    outName,
		ContentType: "application/json",
		Reader:      bytes.NewReader(reportBytes),
	})
	if err != nil {
		return ExecutionOutput{}, fmt.Errorf("save csv analysis artifact: %w", err)
	}

	report["output_filename"] = saved.Filename
	report["output_bytes"] = saved.ByteSize
	report["output_sha256"] = saved.SHA256

	return ExecutionOutput{
		OutputArtifactID: saved.ID,
		Result:           report,
	}, nil
}

func recordNumeric(c *columnStats, v float64) {
	if !c.hasNumeric {
		c.minVal = v
		c.maxVal = v
		c.hasNumeric = true
	} else {
		if v < c.minVal {
			c.minVal = v
		}
		if v > c.maxVal {
			c.maxVal = v
		}
	}
	c.sum += v
}

func inferType(c *columnStats) string {
	if c.NonEmptyCount == 0 {
		return "empty"
	}
	if c.strCount > 0 {
		return "string"
	}
	if c.boolCount > 0 && c.intCount == 0 && c.floatCount == 0 {
		return "boolean"
	}
	if c.boolCount == 0 && c.floatCount == 0 && c.intCount > 0 {
		return "integer"
	}
	if c.boolCount == 0 && (c.intCount+c.floatCount) > 0 {
		return "float"
	}
	return "string"
}
