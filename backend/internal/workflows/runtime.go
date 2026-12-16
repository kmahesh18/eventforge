package workflows

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/kmahesh18/eventforge/backend/internal/jobs"
)

func (e *Engine) ListWorkflows(ctx context.Context, projectID uuid.UUID) ([]Workflow, error) {
	rows, err := e.pool.Query(ctx, `
		SELECT w.id, w.project_id, w.name, w.description, w.current_version, w.max_concurrency,
		       wv.definition, w.created_at, w.updated_at
		FROM workflows w
		JOIN workflow_versions wv ON wv.workflow_id = w.id AND wv.version = w.current_version
		WHERE w.project_id = $1
		ORDER BY w.updated_at DESC
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Workflow, 0)
	for rows.Next() {
		var w Workflow
		var rawDef []byte
		if err := rows.Scan(&w.ID, &w.ProjectID, &w.Name, &w.Description, &w.CurrentVersion, &w.MaxConcurrency, &rawDef, &w.CreatedAt, &w.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(rawDef, &w.Definition)
		out = append(out, w)
	}
	return out, rows.Err()
}

func (e *Engine) GetWorkflow(ctx context.Context, projectID, workflowID uuid.UUID) (Workflow, error) {
	var w Workflow
	var rawDef []byte
	err := e.pool.QueryRow(ctx, `
		SELECT w.id, w.project_id, w.name, w.description, w.current_version, w.max_concurrency,
		       wv.definition, w.created_at, w.updated_at
		FROM workflows w
		JOIN workflow_versions wv ON wv.workflow_id = w.id AND wv.version = w.current_version
		WHERE w.id = $1 AND w.project_id = $2
	`, workflowID, projectID).Scan(&w.ID, &w.ProjectID, &w.Name, &w.Description, &w.CurrentVersion, &w.MaxConcurrency, &rawDef, &w.CreatedAt, &w.UpdatedAt)
	if err != nil {
		return Workflow{}, err
	}
	_ = json.Unmarshal(rawDef, &w.Definition)
	return w, nil
}

func (e *Engine) DeleteWorkflow(ctx context.Context, projectID, workflowID uuid.UUID) error {
	_, err := e.pool.Exec(ctx, `DELETE FROM workflows WHERE id = $1 AND project_id = $2`, workflowID, projectID)
	return err
}

// StartRun creates a durable workflow_runs record pinned to the workflow's current immutable version,
// initializes all workflow_node_runs rows in 'waiting', and immediately advances ready nodes.
func (e *Engine) StartRun(ctx context.Context, projectID, workflowID uuid.UUID, inputArtifactID *uuid.UUID, params json.RawMessage, triggeredBy string) (WorkflowRun, error) {
	if len(params) == 0 {
		params = json.RawMessage(`{}`)
	}
	if triggeredBy == "" {
		triggeredBy = "user"
	}

	tx, err := e.pool.Begin(ctx)
	if err != nil {
		return WorkflowRun{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var versionID uuid.UUID
	var rawDef []byte
	if err := tx.QueryRow(ctx, `
		SELECT wv.id, wv.definition
		FROM workflows w
		JOIN workflow_versions wv ON wv.workflow_id = w.id AND wv.version = w.current_version
		WHERE w.id = $1 AND w.project_id = $2
	`, workflowID, projectID).Scan(&versionID, &rawDef); err != nil {
		return WorkflowRun{}, fmt.Errorf("workflow not found: %w", err)
	}

	var def Definition
	if err := json.Unmarshal(rawDef, &def); err != nil {
		return WorkflowRun{}, err
	}

	var run WorkflowRun
	if err := tx.QueryRow(ctx, `
		INSERT INTO workflow_runs (workflow_id, workflow_version_id, project_id, status, input_artifact_id, input_params, triggered_by, started_at)
		VALUES ($1, $2, $3, 'running', $4, $5, $6, NOW())
		RETURNING id, workflow_id, workflow_version_id, project_id, status, input_artifact_id, input_params, output_summary, error_message, triggered_by, started_at, completed_at, created_at
	`, workflowID, versionID, projectID, inputArtifactID, params, triggeredBy).Scan(
		&run.ID, &run.WorkflowID, &run.WorkflowVersionID, &run.ProjectID, &run.Status, &run.InputArtifactID,
		&run.InputParams, &run.OutputSummary, &run.ErrorMessage, &run.TriggeredBy, &run.StartedAt, &run.CompletedAt, &run.CreatedAt,
	); err != nil {
		return WorkflowRun{}, err
	}

	for _, n := range def.Nodes {
		if _, err := tx.Exec(ctx, `
			INSERT INTO workflow_node_runs (workflow_run_id, node_key, node_type, status)
			VALUES ($1, $2, $3, 'waiting')
		`, run.ID, n.Key, n.Type); err != nil {
			return WorkflowRun{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return WorkflowRun{}, err
	}

	// Advance root nodes immediately so the run starts without waiting for the next poll tick.
	_, _ = e.AdvanceRun(ctx, run.ID)
	return e.GetRun(ctx, projectID, run.ID)
}

func (e *Engine) GetRun(ctx context.Context, projectID, runID uuid.UUID) (WorkflowRun, error) {
	var run WorkflowRun
	err := e.pool.QueryRow(ctx, `
		SELECT id, workflow_id, workflow_version_id, project_id, status, input_artifact_id, input_params,
		       output_summary, error_message, triggered_by, started_at, completed_at, created_at
		FROM workflow_runs
		WHERE id = $1 AND project_id = $2
	`, runID, projectID).Scan(
		&run.ID, &run.WorkflowID, &run.WorkflowVersionID, &run.ProjectID, &run.Status, &run.InputArtifactID,
		&run.InputParams, &run.OutputSummary, &run.ErrorMessage, &run.TriggeredBy, &run.StartedAt, &run.CompletedAt, &run.CreatedAt,
	)
	if err != nil {
		return WorkflowRun{}, err
	}
	run.Nodes, _ = e.listNodeRuns(ctx, run.ID)
	return run, nil
}

func (e *Engine) ListRuns(ctx context.Context, projectID uuid.UUID, workflowID *uuid.UUID, limit int) ([]WorkflowRun, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	query := `
		SELECT id, workflow_id, workflow_version_id, project_id, status, input_artifact_id, input_params,
		       output_summary, error_message, triggered_by, started_at, completed_at, created_at
		FROM workflow_runs
		WHERE project_id = $1
	`
	args := []any{projectID}
	if workflowID != nil {
		query += ` AND workflow_id = $2 ORDER BY created_at DESC LIMIT $3`
		args = append(args, *workflowID, limit)
	} else {
		query += ` ORDER BY created_at DESC LIMIT $2`
		args = append(args, limit)
	}
	rows, err := e.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]WorkflowRun, 0)
	for rows.Next() {
		var run WorkflowRun
		if err := rows.Scan(
			&run.ID, &run.WorkflowID, &run.WorkflowVersionID, &run.ProjectID, &run.Status, &run.InputArtifactID,
			&run.InputParams, &run.OutputSummary, &run.ErrorMessage, &run.TriggeredBy, &run.StartedAt, &run.CompletedAt, &run.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, rows.Err()
}

func (e *Engine) CancelRun(ctx context.Context, projectID, runID uuid.UUID) (WorkflowRun, error) {
	res, err := e.pool.Exec(ctx, `
		UPDATE workflow_runs
		SET status = 'cancelled', completed_at = NOW(), updated_at = NOW()
		WHERE id = $1 AND project_id = $2 AND status IN ('pending', 'running')
	`, runID, projectID)
	if err != nil {
		return WorkflowRun{}, err
	}
	if res.RowsAffected() == 0 {
		return WorkflowRun{}, errors.New("workflow run not found or already terminal")
	}

	// Cancel any active child jobs and mark waiting/running nodes cancelled.
	nodes, _ := e.listNodeRuns(ctx, runID)
	for _, n := range nodes {
		if n.JobID != nil && (n.Status == "running" || n.Status == "ready") && e.jobSvc != nil {
			_, _ = e.jobSvc.CancelJob(ctx, *n.JobID)
		}
	}
	_, _ = e.pool.Exec(ctx, `
		UPDATE workflow_node_runs
		SET status = 'cancelled', completed_at = NOW(), updated_at = NOW()
		WHERE workflow_run_id = $1 AND status IN ('waiting', 'ready', 'running')
	`, runID)

	return e.GetRun(ctx, projectID, runID)
}

// TickActiveRuns advances all running workflow_runs durably (safe across restarts & multiple ticks).
func (e *Engine) TickActiveRuns(ctx context.Context) (int, error) {
	rows, err := e.pool.Query(ctx, `
		SELECT id FROM workflow_runs
		WHERE status IN ('pending', 'running')
		ORDER BY updated_at ASC
		LIMIT 30
	`)
	if err != nil {
		return 0, err
	}
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()

	advanced := 0
	for _, id := range ids {
		if changed, err := e.AdvanceRun(ctx, id); err == nil && changed {
			advanced++
		}
	}
	return advanced, nil
}

// AdvanceRun reconciles completed child jobs, resolves ready DAG nodes (including fan-out,
// fan-in, conditional branching, delays, and output propagation), and finalizes the run.
func (e *Engine) AdvanceRun(ctx context.Context, runID uuid.UUID) (bool, error) {
	var run WorkflowRun
	var rawDef []byte
	var maxConc int32
	err := e.pool.QueryRow(ctx, `
		SELECT wr.id, wr.workflow_id, wr.workflow_version_id, wr.project_id, wr.status,
		       wr.input_artifact_id, wr.input_params, wv.definition, w.max_concurrency
		FROM workflow_runs wr
		JOIN workflow_versions wv ON wv.id = wr.workflow_version_id
		JOIN workflows w ON w.id = wr.workflow_id
		WHERE wr.id = $1
	`, runID).Scan(
		&run.ID, &run.WorkflowID, &run.WorkflowVersionID, &run.ProjectID, &run.Status,
		&run.InputArtifactID, &run.InputParams, &rawDef, &maxConc,
	)
	if err != nil || (run.Status != "running" && run.Status != "pending") {
		return false, err
	}

	var def Definition
	if err := json.Unmarshal(rawDef, &def); err != nil {
		return false, err
	}

	nodes, err := e.listNodeRuns(ctx, run.ID)
	if err != nil {
		return false, err
	}

	nodeDefMap := make(map[string]NodeDef, len(def.Nodes))
	for _, nd := range def.Nodes {
		nodeDefMap[nd.Key] = nd
	}
	nodeRunMap := make(map[string]NodeRun, len(nodes))
	for _, nr := range nodes {
		nodeRunMap[nr.NodeKey] = nr
	}
	incomingEdges := make(map[string][]EdgeDef, len(def.Nodes))
	for _, ed := range def.Edges {
		incomingEdges[ed.Target] = append(incomingEdges[ed.Target], ed)
	}

	changed := false
	runningJobs := 0

	// 1. Sync running job nodes and delay nodes
	for k, nr := range nodeRunMap {
		if nr.Status != "running" {
			continue
		}
		if nr.NodeType == "control.delay" && nr.DelayUntil != nil {
			if !time.Now().UTC().Before(*nr.DelayUntil) {
				_, _ = e.pool.Exec(ctx, `
					UPDATE workflow_node_runs SET status = 'succeeded', completed_at = NOW(), updated_at = NOW()
					WHERE id = $1 AND status = 'running'
				`, nr.ID)
				nr.Status = "succeeded"
				nodeRunMap[k] = nr
				changed = true
			}
			continue
		}
		if nr.JobID != nil {
			var jStatus string
			var outArtID *uuid.UUID
			var jResult []byte
			var jErrMsg *string
			if err := e.pool.QueryRow(ctx, `
				SELECT status, output_artifact_id, result, error_message FROM jobs WHERE id = $1
			`, *nr.JobID).Scan(&jStatus, &outArtID, &jResult, &jErrMsg); err == nil {
				switch jStatus {
				case "succeeded":
					if len(jResult) == 0 {
						jResult = []byte(`{}`)
					}
					_, _ = e.pool.Exec(ctx, `
						UPDATE workflow_node_runs
						SET status = 'succeeded', output_artifact_id = $2, output_data = $3, completed_at = NOW(), updated_at = NOW()
						WHERE id = $1 AND status = 'running'
					`, nr.ID, outArtID, jResult)
					nr.Status = "succeeded"
					nr.OutputArtifactID = outArtID
					nr.OutputData = jResult
					nodeRunMap[k] = nr
					changed = true
				case "failed", "dead_lettered", "cancelled":
					msg := "child job " + jStatus
					if jErrMsg != nil && *jErrMsg != "" {
						msg = *jErrMsg
					}
					_, _ = e.pool.Exec(ctx, `
						UPDATE workflow_node_runs
						SET status = 'failed', error_message = $2, completed_at = NOW(), updated_at = NOW()
						WHERE id = $1 AND status = 'running'
					`, nr.ID, msg)
					nr.Status = "failed"
					nr.ErrorMessage = &msg
					nodeRunMap[k] = nr
					changed = true
				default:
					runningJobs++
				}
			}
		}
	}

	// 2. Evaluate waiting nodes in topological order
	topo, _ := ValidateDAG(def)
	for _, key := range topo {
		nr := nodeRunMap[key]
		if nr.Status != "waiting" {
			continue
		}
		nd := nodeDefMap[key]
		edges := incomingEdges[key]

		// Check all upstream dependencies
		allUpstreamTerminal := true
		anyUpstreamFailed := false
		allUpstreamSkippedOrUnmatched := len(edges) > 0
		var inheritedArtifact *uuid.UUID
		var collectedArtifacts []string
		upstreamMerged := make(map[string]any)

		for _, ed := range edges {
			parent := nodeRunMap[ed.Source]
			switch parent.Status {
			case "waiting", "ready", "running":
				allUpstreamTerminal = false
			case "failed", "cancelled":
				anyUpstreamFailed = true
			case "skipped":
				// stays skipped
			case "succeeded":
				// Check conditional branch match if parent is control.condition
				if parent.NodeType == "control.condition" && ed.ConditionBranch != "" {
					var pOut map[string]any
					_ = json.Unmarshal(parent.OutputData, &pOut)
					branchStr := fmt.Sprintf("%v", pOut["branch"])
					if branchStr != ed.ConditionBranch {
						continue
					}
				}
				allUpstreamSkippedOrUnmatched = false
				if parent.OutputArtifactID != nil {
					if inheritedArtifact == nil {
						inheritedArtifact = parent.OutputArtifactID
					}
					collectedArtifacts = append(collectedArtifacts, parent.OutputArtifactID.String())
				}
				var pData map[string]any
				if err := json.Unmarshal(parent.OutputData, &pData); err == nil {
					for mk, mv := range pData {
						upstreamMerged[mk] = mv
					}
				}
			}
		}

		if !allUpstreamTerminal {
			continue
		}

		if anyUpstreamFailed || allUpstreamSkippedOrUnmatched {
			_, _ = e.pool.Exec(ctx, `
				UPDATE workflow_node_runs SET status = 'skipped', completed_at = NOW(), updated_at = NOW()
				WHERE id = $1 AND status = 'waiting'
			`, nr.ID)
			nr.Status = "skipped"
			nodeRunMap[key] = nr
			changed = true
			continue
		}

		// Execute control/meta nodes immediately, or dispatch job nodes respecting maxConcurrency
		switch nd.Type {
		case "input.artifact":
			artID := run.InputArtifactID
			var cfg struct {
				ArtifactID string `json:"artifact_id"`
			}
			_ = json.Unmarshal(nd.Config, &cfg)
			if cfg.ArtifactID != "" {
				if parsed, err := uuid.Parse(cfg.ArtifactID); err == nil {
					artID = &parsed
				}
			}
			outBytes, _ := json.Marshal(map[string]any{"artifact_id": artID})
			_, _ = e.pool.Exec(ctx, `
				UPDATE workflow_node_runs
				SET status = 'succeeded', output_artifact_id = $2, output_data = $3, started_at = NOW(), completed_at = NOW(), updated_at = NOW()
				WHERE id = $1 AND status = 'waiting'
			`, nr.ID, artID, outBytes)
			nr.Status = "succeeded"
			nr.OutputArtifactID = artID
			nr.OutputData = outBytes
			nodeRunMap[key] = nr
			changed = true

		case "control.parallel", "control.join", "output.artifact", "notify.complete":
			outMap := map[string]any{
				"node_type": nd.Type,
				"artifacts": collectedArtifacts,
			}
			for mk, mv := range upstreamMerged {
				outMap[mk] = mv
			}
			outBytes, _ := json.Marshal(outMap)
			_, _ = e.pool.Exec(ctx, `
				UPDATE workflow_node_runs
				SET status = 'succeeded', output_artifact_id = $2, output_data = $3, started_at = NOW(), completed_at = NOW(), updated_at = NOW()
				WHERE id = $1 AND status = 'waiting'
			`, nr.ID, inheritedArtifact, outBytes)
			nr.Status = "succeeded"
			nr.OutputArtifactID = inheritedArtifact
			nr.OutputData = outBytes
			nodeRunMap[key] = nr
			changed = true

		case "control.condition":
			matched := EvaluateCondition(nd.Config, upstreamMerged)
			branch := "false"
			if matched {
				branch = "true"
			}
			outBytes, _ := json.Marshal(map[string]any{"matched": matched, "branch": branch})
			_, _ = e.pool.Exec(ctx, `
				UPDATE workflow_node_runs
				SET status = 'succeeded', output_artifact_id = $2, output_data = $3, started_at = NOW(), completed_at = NOW(), updated_at = NOW()
				WHERE id = $1 AND status = 'waiting'
			`, nr.ID, inheritedArtifact, outBytes)
			nr.Status = "succeeded"
			nr.OutputArtifactID = inheritedArtifact
			nr.OutputData = outBytes
			nodeRunMap[key] = nr
			changed = true

		case "control.delay":
			var cfg struct {
				DelaySeconds int `json:"delay_seconds"`
			}
			_ = json.Unmarshal(nd.Config, &cfg)
			if cfg.DelaySeconds <= 0 {
				cfg.DelaySeconds = 5
			}
			until := time.Now().UTC().Add(time.Duration(cfg.DelaySeconds) * time.Second)
			_, _ = e.pool.Exec(ctx, `
				UPDATE workflow_node_runs
				SET status = 'running', output_artifact_id = $2, delay_until = $3, started_at = NOW(), updated_at = NOW()
				WHERE id = $1 AND status = 'waiting'
			`, nr.ID, inheritedArtifact, until)
			nr.Status = "running"
			nr.DelayUntil = &until
			nodeRunMap[key] = nr
			changed = true

		default:
			if !IsJobNodeType(nd.Type) || e.jobSvc == nil {
				continue
			}
			if int32(runningJobs) >= maxConc {
				continue
			}

			// Prepare job payload from node config; inject collected artifact_ids for archive.zip / dataset.inspect
			payloadMap := make(map[string]any)
			_ = json.Unmarshal(nd.Config, &payloadMap)
			reqRuntime := "auto"
			if rt, ok := payloadMap["runtime"].(string); ok && rt != "" {
				reqRuntime = rt
				delete(payloadMap, "runtime")
			}
			if (nd.Type == "archive.zip" || nd.Type == "dataset.inspect") && len(collectedArtifacts) > 0 {
				if _, has := payloadMap["artifact_ids"]; !has {
					payloadMap["artifact_ids"] = collectedArtifacts
				}
			}
			payloadBytes, _ := json.Marshal(payloadMap)

			artForJob := inheritedArtifact
			if artForJob == nil {
				artForJob = run.InputArtifactID
			}
			idemKey := fmt.Sprintf("wfrun:%s:%s", run.ID.String(), nd.Key)
			jobDTO, _, jErr := e.jobSvc.CreateJob(ctx, jobs.CreateJobInput{
				Type:             nd.Type,
				Payload:          payloadBytes,
				InputArtifactID:  artForJob,
				Priority:         jobs.PriorityNormal,
				PrioritySet:      true,
				RequestedRuntime: reqRuntime,
				IdempotencyKey:   idemKey,
			})
			if jErr != nil {
				msg := jErr.Error()
				_, _ = e.pool.Exec(ctx, `
					UPDATE workflow_node_runs
					SET status = 'failed', error_message = $2, completed_at = NOW(), updated_at = NOW()
					WHERE id = $1 AND status = 'waiting'
				`, nr.ID, msg)
				nr.Status = "failed"
				nr.ErrorMessage = &msg
				nodeRunMap[key] = nr
				changed = true
				continue
			}

			_, _ = e.pool.Exec(ctx, `UPDATE jobs SET project_id = $2 WHERE id = $1`, jobDTO.ID, run.ProjectID)
			_, _ = e.pool.Exec(ctx, `
				UPDATE workflow_node_runs
				SET status = 'running', job_id = $2, started_at = NOW(), updated_at = NOW()
				WHERE id = $1 AND status = 'waiting'
			`, nr.ID, jobDTO.ID)
			nr.Status = "running"
			nr.JobID = &jobDTO.ID
			nodeRunMap[key] = nr
			runningJobs++
			changed = true
		}
	}

	// 3. Check whether all nodes are terminal -> finalize workflow_runs
	allTerminal := true
	anyFailed := false
	var firstErr string
	summary := make(map[string]any)
	for _, nr := range nodeRunMap {
		switch nr.Status {
		case "waiting", "ready", "running":
			allTerminal = false
		case "failed":
			anyFailed = true
			if firstErr == "" && nr.ErrorMessage != nil {
				firstErr = *nr.ErrorMessage
			}
		case "succeeded":
			if nr.OutputArtifactID != nil {
				summary[nr.NodeKey+"_artifact_id"] = nr.OutputArtifactID.String()
			}
		}
	}

	if allTerminal {
		finalStatus := "succeeded"
		eventType := "workflow.succeeded"
		var errPtr *string
		if anyFailed {
			finalStatus = "failed"
			eventType = "workflow.failed"
			errPtr = &firstErr
		}
		sumBytes, _ := json.Marshal(summary)
		res, _ := e.pool.Exec(ctx, `
			UPDATE workflow_runs
			SET status = $2, output_summary = $3, error_message = $4, completed_at = NOW(), updated_at = NOW()
			WHERE id = $1 AND status IN ('pending', 'running')
		`, run.ID, finalStatus, sumBytes, errPtr)
		if res.RowsAffected() > 0 {
			changed = true
			if e.emitEvent != nil {
				e.emitEvent(ctx, run.ProjectID, eventType, run.ID.String(), map[string]any{
					"workflow_id":     run.WorkflowID.String(),
					"workflow_run_id": run.ID.String(),
					"status":          finalStatus,
					"output_summary":  summary,
				})
			}
		}
	}

	return changed, nil
}

func (e *Engine) listNodeRuns(ctx context.Context, runID uuid.UUID) ([]NodeRun, error) {
	rows, err := e.pool.Query(ctx, `
		SELECT id, workflow_run_id, node_key, node_type, status, job_id, output_artifact_id,
		       output_data, error_message, delay_until, started_at, completed_at
		FROM workflow_node_runs
		WHERE workflow_run_id = $1
		ORDER BY node_key ASC
	`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]NodeRun, 0)
	for rows.Next() {
		var nr NodeRun
		if err := rows.Scan(
			&nr.ID, &nr.WorkflowRunID, &nr.NodeKey, &nr.NodeType, &nr.Status, &nr.JobID,
			&nr.OutputArtifactID, &nr.OutputData, &nr.ErrorMessage, &nr.DelayUntil, &nr.StartedAt, &nr.CompletedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, nr)
	}
	return out, rows.Err()
}
