package workflows

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kmahesh18/eventforge/backend/internal/jobs"
)

var ValidNodeTypes = map[string]bool{
	"input.artifact":    true,
	"image.resize":      true,
	"image.convert":     true,
	"image.compress":    true,
	"image.thumbnail":   true,
	"image.transform":   true,
	"dataset.inspect":   true,
	"csv.analyze":       true,
	"file.checksum":     true,
	"file.blake3":       true,
	"archive.zip":       true,
	"control.condition": true,
	"control.parallel":  true,
	"control.join":      true,
	"control.delay":     true,
	"notify.complete":   true,
	"output.artifact":   true,
}

func IsJobNodeType(nodeType string) bool {
	switch nodeType {
	case "image.resize", "image.convert", "image.compress", "image.thumbnail", "image.transform",
		"dataset.inspect", "csv.analyze", "file.checksum", "file.blake3", "archive.zip":
		return true
	default:
		return false
	}
}

type NodeDef struct {
	Key       string          `json:"key"`
	Type      string          `json:"type"`
	Label     string          `json:"label"`
	Config    json.RawMessage `json:"config"`
	PositionX float64         `json:"position_x"`
	PositionY float64         `json:"position_y"`
}

type EdgeDef struct {
	Source          string `json:"source"`
	SourcePort      string `json:"source_port,omitempty"`
	Target          string `json:"target"`
	TargetPort      string `json:"target_port,omitempty"`
	ConditionBranch string `json:"condition_branch,omitempty"` // "" | "true" | "false"
}

type Definition struct {
	Nodes []NodeDef `json:"nodes"`
	Edges []EdgeDef `json:"edges"`
}

type Workflow struct {
	ID             uuid.UUID  `json:"id"`
	ProjectID      uuid.UUID  `json:"project_id"`
	Name           string     `json:"name"`
	Description    string     `json:"description"`
	CurrentVersion int32      `json:"current_version"`
	MaxConcurrency int32      `json:"max_concurrency"`
	Definition     Definition `json:"definition"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type NodeRun struct {
	ID               uuid.UUID       `json:"id"`
	WorkflowRunID    uuid.UUID       `json:"workflow_run_id"`
	NodeKey          string          `json:"node_key"`
	NodeType         string          `json:"node_type"`
	Status           string          `json:"status"`
	JobID            *uuid.UUID      `json:"job_id,omitempty"`
	OutputArtifactID *uuid.UUID      `json:"output_artifact_id,omitempty"`
	OutputData       json.RawMessage `json:"output_data"`
	ErrorMessage     *string         `json:"error_message,omitempty"`
	DelayUntil       *time.Time      `json:"delay_until,omitempty"`
	StartedAt        *time.Time      `json:"started_at,omitempty"`
	CompletedAt      *time.Time      `json:"completed_at,omitempty"`
}

type WorkflowRun struct {
	ID                uuid.UUID       `json:"id"`
	WorkflowID        uuid.UUID       `json:"workflow_id"`
	WorkflowVersionID uuid.UUID       `json:"workflow_version_id"`
	ProjectID         uuid.UUID       `json:"project_id"`
	Status            string          `json:"status"`
	InputArtifactID   *uuid.UUID      `json:"input_artifact_id,omitempty"`
	InputParams       json.RawMessage `json:"input_params"`
	OutputSummary     json.RawMessage `json:"output_summary"`
	ErrorMessage      *string         `json:"error_message,omitempty"`
	TriggeredBy       string          `json:"triggered_by"`
	StartedAt         *time.Time      `json:"started_at,omitempty"`
	CompletedAt       *time.Time      `json:"completed_at,omitempty"`
	CreatedAt         time.Time       `json:"created_at"`
	Nodes             []NodeRun       `json:"nodes,omitempty"`
}

// ValidateDAG verifies node types, edge targets, and performs Kahn's topological sort
// to detect cycles deterministically.
func ValidateDAG(def Definition) ([]string, error) {
	if len(def.Nodes) == 0 {
		return nil, errors.New("workflow must contain at least one node")
	}
	if len(def.Nodes) > 64 {
		return nil, errors.New("workflow exceeds maximum of 64 nodes")
	}

	nodeMap := make(map[string]NodeDef, len(def.Nodes))
	inDegree := make(map[string]int, len(def.Nodes))
	adj := make(map[string][]string, len(def.Nodes))

	for _, n := range def.Nodes {
		key := strings.TrimSpace(n.Key)
		if key == "" {
			return nil, errors.New("every node must have a non-empty key")
		}
		if _, dup := nodeMap[key]; dup {
			return nil, fmt.Errorf("duplicate node key %q", key)
		}
		if !ValidNodeTypes[n.Type] {
			return nil, fmt.Errorf("unsupported node type %q on node %q", n.Type, key)
		}
		nodeMap[key] = n
		inDegree[key] = 0
	}

	for _, e := range def.Edges {
		if _, ok := nodeMap[e.Source]; !ok {
			return nil, fmt.Errorf("edge references unknown source node %q", e.Source)
		}
		if _, ok := nodeMap[e.Target]; !ok {
			return nil, fmt.Errorf("edge references unknown target node %q", e.Target)
		}
		if e.Source == e.Target {
			return nil, fmt.Errorf("self-loop detected on node %q", e.Source)
		}
		adj[e.Source] = append(adj[e.Source], e.Target)
		inDegree[e.Target]++
	}

	// Kahn's algorithm for topological ordering & cycle detection
	queue := make([]string, 0, len(def.Nodes))
	for _, n := range def.Nodes {
		if inDegree[n.Key] == 0 {
			queue = append(queue, n.Key)
		}
	}

	order := make([]string, 0, len(def.Nodes))
	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]
		order = append(order, curr)
		for _, nxt := range adj[curr] {
			inDegree[nxt]--
			if inDegree[nxt] == 0 {
				queue = append(queue, nxt)
			}
		}
	}

	if len(order) != len(def.Nodes) {
		return nil, errors.New("workflow contains a dependency cycle (must be a valid DAG)")
	}
	return order, nil
}

// EvaluateCondition safely evaluates a constrained expression against upstream JSON output.
// No arbitrary code, JS, or shell commands are ever executed.
func EvaluateCondition(cfgRaw json.RawMessage, upstream map[string]any) bool {
	var cfg struct {
		Field    string `json:"field"`
		Operator string `json:"operator"`
		Value    string `json:"value"`
	}
	if err := json.Unmarshal(cfgRaw, &cfg); err != nil {
		return false
	}
	val, exists := lookupField(upstream, cfg.Field)
	if cfg.Operator == "exists" {
		return exists
	}
	if !exists {
		return false
	}
	actualStr := fmt.Sprintf("%v", val)
	switch cfg.Operator {
	case "==", "eq":
		return actualStr == cfg.Value
	case "!=", "neq":
		return actualStr != cfg.Value
	case "contains":
		return strings.Contains(actualStr, cfg.Value)
	case ">", "gt", ">=", "gte", "<", "lt", "<=", "lte":
		a, err1 := strconv.ParseFloat(actualStr, 64)
		b, err2 := strconv.ParseFloat(cfg.Value, 64)
		if err1 != nil || err2 != nil {
			return false
		}
		switch cfg.Operator {
		case ">", "gt":
			return a > b
		case ">=", "gte":
			return a >= b
		case "<", "lt":
			return a < b
		case "<=", "lte":
			return a <= b
		}
	}
	return false
}

func lookupField(m map[string]any, path string) (any, bool) {
	if path == "" {
		return nil, false
	}
	parts := strings.Split(path, ".")
	var curr any = m
	for _, p := range parts {
		obj, ok := curr.(map[string]any)
		if !ok {
			return nil, false
		}
		v, ok := obj[p]
		if !ok {
			return nil, false
		}
		curr = v
	}
	return curr, true
}

type EventEmitFunc func(ctx context.Context, projectID uuid.UUID, eventType, eventID string, payload map[string]any)

type Engine struct {
	pool      *pgxpool.Pool
	jobSvc    *jobs.Service
	emitEvent EventEmitFunc
}

func NewEngine(pool *pgxpool.Pool, jobSvc *jobs.Service, emitEvent EventEmitFunc) *Engine {
	return &Engine{pool: pool, jobSvc: jobSvc, emitEvent: emitEvent}
}

func (e *Engine) CreateWorkflow(ctx context.Context, projectID uuid.UUID, createdBy *uuid.UUID, name, description string, maxConc int32, def Definition) (Workflow, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Workflow{}, errors.New("workflow name is required")
	}
	if _, err := ValidateDAG(def); err != nil {
		return Workflow{}, err
	}
	if maxConc <= 0 || maxConc > 32 {
		maxConc = 4
	}
	defBytes, err := json.Marshal(def)
	if err != nil {
		return Workflow{}, err
	}

	tx, err := e.pool.Begin(ctx)
	if err != nil {
		return Workflow{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var wf Workflow
	if err := tx.QueryRow(ctx, `
		INSERT INTO workflows (project_id, name, description, current_version, max_concurrency, created_by)
		VALUES ($1, $2, $3, 1, $4, $5)
		RETURNING id, project_id, name, description, current_version, max_concurrency, created_at, updated_at
	`, projectID, name, strings.TrimSpace(description), maxConc, createdBy).Scan(
		&wf.ID, &wf.ProjectID, &wf.Name, &wf.Description, &wf.CurrentVersion, &wf.MaxConcurrency, &wf.CreatedAt, &wf.UpdatedAt,
	); err != nil {
		return Workflow{}, err
	}

	if err := insertVersionGraphTx(ctx, tx, wf.ID, 1, defBytes, def, createdBy); err != nil {
		return Workflow{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return Workflow{}, err
	}
	wf.Definition = def
	return wf, nil
}

// UpdateWorkflow creates a new immutable workflow_versions snapshot so in-flight runs stay on their original version.
func (e *Engine) UpdateWorkflow(ctx context.Context, projectID, workflowID uuid.UUID, updatedBy *uuid.UUID, name, description string, maxConc int32, def Definition) (Workflow, error) {
	if _, err := ValidateDAG(def); err != nil {
		return Workflow{}, err
	}
	defBytes, err := json.Marshal(def)
	if err != nil {
		return Workflow{}, err
	}

	tx, err := e.pool.Begin(ctx)
	if err != nil {
		return Workflow{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var wf Workflow
	if err := tx.QueryRow(ctx, `
		UPDATE workflows
		SET name = COALESCE(NULLIF($3, ''), name),
		    description = COALESCE(NULLIF($4, ''), description),
		    max_concurrency = CASE WHEN $5 > 0 AND $5 <= 32 THEN $5 ELSE max_concurrency END,
		    current_version = current_version + 1,
		    updated_at = NOW()
		WHERE id = $1 AND project_id = $2
		RETURNING id, project_id, name, description, current_version, max_concurrency, created_at, updated_at
	`, workflowID, projectID, strings.TrimSpace(name), strings.TrimSpace(description), maxConc).Scan(
		&wf.ID, &wf.ProjectID, &wf.Name, &wf.Description, &wf.CurrentVersion, &wf.MaxConcurrency, &wf.CreatedAt, &wf.UpdatedAt,
	); err != nil {
		return Workflow{}, err
	}

	if err := insertVersionGraphTx(ctx, tx, wf.ID, wf.CurrentVersion, defBytes, def, updatedBy); err != nil {
		return Workflow{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Workflow{}, err
	}
	wf.Definition = def
	return wf, nil
}

func insertVersionGraphTx(ctx context.Context, tx pgx.Tx, workflowID uuid.UUID, version int32, defBytes []byte, def Definition, createdBy *uuid.UUID) error {
	var versionID uuid.UUID
	if err := tx.QueryRow(ctx, `
		INSERT INTO workflow_versions (workflow_id, version, definition, created_by)
		VALUES ($1, $2, $3, $4)
		RETURNING id
	`, workflowID, version, defBytes, createdBy).Scan(&versionID); err != nil {
		return err
	}

	for _, n := range def.Nodes {
		cfg := n.Config
		if len(cfg) == 0 {
			cfg = json.RawMessage(`{}`)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO workflow_nodes (workflow_version_id, node_key, node_type, label, config, position_x, position_y)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
		`, versionID, n.Key, n.Type, n.Label, cfg, n.PositionX, n.PositionY); err != nil {
			return err
		}
	}

	for _, ed := range def.Edges {
		sp := ed.SourcePort
		if sp == "" {
			sp = "out"
		}
		tp := ed.TargetPort
		if tp == "" {
			tp = "in"
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO workflow_edges (workflow_version_id, source_node_key, source_port, target_node_key, target_port, condition_branch)
			VALUES ($1, $2, $3, $4, $5, $6)
		`, versionID, ed.Source, sp, ed.Target, tp, ed.ConditionBranch); err != nil {
			return err
		}
	}
	return nil
}
