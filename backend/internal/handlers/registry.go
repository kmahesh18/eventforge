package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"sync"
)

var (
	ErrUnknownJobType = errors.New("unknown job type")
	ErrValidation     = errors.New("job payload validation failed")
)

// ValidationError wraps input or parameter validation failures with an explicit code.
type ValidationError struct {
	Code    string
	Message string
}

func (e *ValidationError) Error() string {
	return e.Message
}

func (e *ValidationError) Unwrap() error {
	return ErrValidation
}

// ArtifactInfo describes an input artifact made available to a handler.
type ArtifactInfo struct {
	ID               string
	OriginalFilename string
	ContentType      string
	ByteSize         int64
	StorageKey       string
}

// OutputArtifact describes a file produced by a handler for storage persistence.
type OutputArtifact struct {
	Filename    string
	ContentType string
	Reader      io.Reader
}

// ProgressFunc allows handlers to emit meaningful execution progress updates.
type ProgressFunc func(message string, data map[string]any)

// ExecutionInput contains everything a handler needs to process a job.
type ExecutionInput struct {
	JobID            string
	AttemptNumber    int
	Payload          json.RawMessage
	InputArtifact    *ArtifactInfo
	OpenArtifact     func(ctx context.Context, storageKey string) (io.ReadCloser, error)
	OpenArtifactByID func(ctx context.Context, artifactID string) (ArtifactInfo, io.ReadCloser, error)
	SaveArtifact     func(ctx context.Context, out OutputArtifact) (SavedArtifact, error)
	EmitProgress     ProgressFunc
}

// SavedArtifact is returned by ExecutionInput.SaveArtifact after durable storage.
type SavedArtifact struct {
	ID          string
	Filename    string
	ContentType string
	ByteSize    int64
	SHA256      string
}

// ExecutionOutput is returned by a handler upon successful execution.
type ExecutionOutput struct {
	Result           map[string]any
	OutputArtifactID string
}

// ParameterSpec documents a configurable parameter for UI and API discovery.
type ParameterSpec struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Required    bool     `json:"required"`
	Default     any      `json:"default,omitempty"`
	Description string   `json:"description"`
	Options     []string `json:"options,omitempty"`
	Min         *int     `json:"min,omitempty"`
	Max         *int     `json:"max,omitempty"`
}

// JobTypeSpec describes a registered job type for GET /api/v1/job-types.
type JobTypeSpec struct {
	Type                 string          `json:"type"`
	Name                 string          `json:"name"`
	Category             string          `json:"category"`
	Description          string          `json:"description"`
	RequiresInputFile    bool            `json:"requires_input_file"`
	AcceptedContentTypes []string        `json:"accepted_content_types"`
	SupportedRuntimes    []string        `json:"supported_runtimes"`
	Parameters           []ParameterSpec `json:"parameters"`
}

// Handler is the core extensibility interface for EventForge workloads.
type Handler interface {
	Spec() JobTypeSpec
	Validate(payload json.RawMessage, input *ArtifactInfo) error
	Execute(ctx context.Context, input ExecutionInput) (ExecutionOutput, error)
}

// Registry holds all registered job handlers keyed by job type.
type Registry struct {
	mu       sync.RWMutex
	handlers map[string]Handler
}

// NewRegistry creates an empty handler registry.
func NewRegistry() *Registry {
	return &Registry{
		handlers: make(map[string]Handler),
	}
}

// Register adds a handler to the registry.
func (r *Registry) Register(h Handler) error {
	spec := h.Spec()
	if spec.Type == "" {
		return fmt.Errorf("handler type cannot be empty")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.handlers[spec.Type]; exists {
		return fmt.Errorf("handler %q already registered", spec.Type)
	}
	r.handlers[spec.Type] = h
	return nil
}

// Get retrieves a handler by job type.
func (r *Registry) Get(jobType string) (Handler, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	h, ok := r.handlers[jobType]
	return h, ok
}

// Types returns sorted list of supported job type identifiers.
func (r *Registry) Types() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	types := make([]string, 0, len(r.handlers))
	for k := range r.handlers {
		types = append(types, k)
	}
	sort.Strings(types)
	return types
}

// Specs returns sorted metadata specs for all registered handlers.
func (r *Registry) Specs() []JobTypeSpec {
	r.mu.RLock()
	defer r.mu.RUnlock()
	specs := make([]JobTypeSpec, 0, len(r.handlers))
	for _, h := range r.handlers {
		sp := h.Spec()
		if len(sp.SupportedRuntimes) == 0 {
			sp.SupportedRuntimes = SupportedRuntimesForType(sp.Type)
		}
		specs = append(specs, sp)
	}
	sort.Slice(specs, func(i, j int) bool {
		return specs[i].Type < specs[j].Type
	})
	return specs
}

// Limits holds shared safety limits for image and file handlers.
type Limits struct {
	MaxImagePixels    int64
	MaxImageDimension int
}

// RegistryOptions controls optional handlers and worker capability filtering.
type RegistryOptions struct {
	Limits           Limits
	EnableFailureLab bool
	IncludeRustSpecs bool // true for API server so Rust-only jobs can be validated & submitted
	AllowedTypes     []string
}

// NewDefaultRegistry wires all standard Go-executable job handlers.
func NewDefaultRegistry(limits Limits) (*Registry, error) {
	return NewRegistryWithOptions(RegistryOptions{Limits: limits})
}

// NewRegistryWithOptions wires handlers with optional capability filtering, Rust API specs, and dev-only chaos lab.
func NewRegistryWithOptions(opts RegistryOptions) (*Registry, error) {
	limits := opts.Limits
	if limits.MaxImagePixels <= 0 {
		limits.MaxImagePixels = 40_000_000
	}
	if limits.MaxImageDimension <= 0 {
		limits.MaxImageDimension = 10_000
	}

	allowed := make(map[string]struct{}, len(opts.AllowedTypes))
	for _, t := range opts.AllowedTypes {
		allowed[t] = struct{}{}
	}

	all := []Handler{
		NewImageResizeHandler(limits),
		NewImageConvertHandler(limits),
		NewImageCompressHandler(limits),
		NewFileChecksumHandler(),
		NewCSVAnalyzeHandler(),
		NewArchiveZipHandler(),
	}
	if opts.IncludeRustSpecs {
		all = append(all, RustSpecHandlers()...)
	}
	if opts.EnableFailureLab {
		all = append(all, NewChaosLabHandler())
	}

	reg := NewRegistry()
	for _, h := range all {
		if len(allowed) > 0 {
			if _, ok := allowed[h.Spec().Type]; !ok {
				continue
			}
		}
		if err := reg.Register(h); err != nil {
			return nil, err
		}
	}
	return reg, nil
}
