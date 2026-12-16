package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/robfig/cron/v3"

	"github.com/kmahesh18/eventforge/backend/internal/jobs"
)

var cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

type Schedule struct {
	ID               uuid.UUID       `json:"id"`
	ProjectID        uuid.UUID       `json:"project_id"`
	Name             string          `json:"name"`
	Description      string          `json:"description"`
	ScheduleKind     string          `json:"schedule_kind"` // cron | interval | once
	CronExpression   *string         `json:"cron_expression,omitempty"`
	IntervalSeconds  *int32          `json:"interval_seconds,omitempty"`
	RunAt            *time.Time      `json:"run_at,omitempty"`
	Timezone         string          `json:"timezone"`
	TargetKind       string          `json:"target_kind"` // job | workflow
	JobType          *string         `json:"job_type,omitempty"`
	WorkflowID       *uuid.UUID      `json:"workflow_id,omitempty"`
	Payload          json.RawMessage `json:"payload"`
	InputArtifactID  *uuid.UUID      `json:"input_artifact_id,omitempty"`
	Priority         int32           `json:"priority"`
	RequestedRuntime string          `json:"requested_runtime"`
	MissedRunPolicy  string          `json:"missed_run_policy"` // skip | execute_once | catch_up
	OverlapPolicy    string          `json:"overlap_policy"`    // allow | skip
	Paused           bool            `json:"paused"`
	NextRunAt        *time.Time      `json:"next_run_at,omitempty"`
	LastRunAt        *time.Time      `json:"last_run_at,omitempty"`
	CreatedAt        time.Time       `json:"created_at"`
	UpdatedAt        time.Time       `json:"updated_at"`
}

type ScheduleRun struct {
	ID            uuid.UUID  `json:"id"`
	ScheduleID    uuid.UUID  `json:"schedule_id"`
	ProjectID     uuid.UUID  `json:"project_id"`
	ScheduledFor  time.Time  `json:"scheduled_for"`
	TriggeredAt   time.Time  `json:"triggered_at"`
	TriggerKind   string     `json:"trigger_kind"`
	Status        string     `json:"status"`
	JobID         *uuid.UUID `json:"job_id,omitempty"`
	WorkflowRunID *uuid.UUID `json:"workflow_run_id,omitempty"`
	ErrorMessage  *string    `json:"error_message,omitempty"`
}

type CreateScheduleInput struct {
	ProjectID        uuid.UUID
	CreatedBy        *uuid.UUID
	Name             string
	Description      string
	ScheduleKind     string
	CronExpression   string
	IntervalSeconds  int32
	RunAt            *time.Time
	Timezone         string
	TargetKind       string
	JobType          string
	WorkflowID       *uuid.UUID
	Payload          json.RawMessage
	InputArtifactID  *uuid.UUID
	Priority         int32
	RequestedRuntime string
	MissedRunPolicy  string
	OverlapPolicy    string
}

type WorkflowTriggerFunc func(ctx context.Context, projectID, workflowID uuid.UUID, inputArtifactID *uuid.UUID, params json.RawMessage, triggeredBy string) (uuid.UUID, error)
type EventEmitFunc func(ctx context.Context, projectID uuid.UUID, eventType, eventID string, payload map[string]any)

type Service struct {
	pool            *pgxpool.Pool
	jobSvc          *jobs.Service
	triggerWorkflow WorkflowTriggerFunc
	emitEvent       EventEmitFunc
	nowFn           func() time.Time
}

func NewService(pool *pgxpool.Pool, jobSvc *jobs.Service, triggerWorkflow WorkflowTriggerFunc, emitEvent EventEmitFunc) *Service {
	return &Service{
		pool:            pool,
		jobSvc:          jobSvc,
		triggerWorkflow: triggerWorkflow,
		emitEvent:       emitEvent,
		nowFn:           func() time.Time { return time.Now().UTC() },
	}
}

// WithClock overrides the clock for deterministic unit/integration tests.
func (s *Service) WithClock(fn func() time.Time) *Service {
	s.nowFn = fn
	return s
}

// ComputeNextRun calculates the next UTC execution timestamp for a schedule after `after`.
func ComputeNextRun(kind, cronExpr string, intervalSec int32, runAt *time.Time, tz string, after time.Time) (*time.Time, error) {
	if tz == "" {
		tz = "UTC"
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, fmt.Errorf("invalid timezone %q: %w", tz, err)
	}

	switch kind {
	case "cron":
		sched, err := cronParser.Parse(strings.TrimSpace(cronExpr))
		if err != nil {
			return nil, fmt.Errorf("invalid cron expression %q: %w", cronExpr, err)
		}
		next := sched.Next(after.In(loc)).UTC()
		return &next, nil
	case "interval":
		if intervalSec < 10 {
			return nil, errors.New("interval_seconds must be at least 10")
		}
		next := after.UTC().Add(time.Duration(intervalSec) * time.Second)
		return &next, nil
	case "once":
		if runAt == nil {
			return nil, errors.New("run_at is required for one-time schedules")
		}
		t := runAt.UTC()
		if !t.After(after.UTC()) {
			return nil, nil
		}
		return &t, nil
	default:
		return nil, fmt.Errorf("unsupported schedule_kind %q", kind)
	}
}

// PreviewNextRuns returns the next `count` upcoming execution timestamps in the requested timezone.
func PreviewNextRuns(kind, cronExpr string, intervalSec int32, runAt *time.Time, tz string, after time.Time, count int) ([]time.Time, error) {
	if count <= 0 || count > 20 {
		count = 5
	}
	out := make([]time.Time, 0, count)
	cursor := after
	for i := 0; i < count; i++ {
		next, err := ComputeNextRun(kind, cronExpr, intervalSec, runAt, tz, cursor)
		if err != nil {
			return nil, err
		}
		if next == nil {
			break
		}
		out = append(out, *next)
		if kind == "once" {
			break
		}
		cursor = *next
	}
	return out, nil
}

func (s *Service) CreateSchedule(ctx context.Context, in CreateScheduleInput) (Schedule, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return Schedule{}, errors.New("schedule name is required")
	}
	if in.Timezone == "" {
		in.Timezone = "UTC"
	}
	if in.MissedRunPolicy == "" {
		in.MissedRunPolicy = "skip"
	}
	if in.OverlapPolicy == "" {
		in.OverlapPolicy = "allow"
	}
	if in.RequestedRuntime == "" {
		in.RequestedRuntime = "auto"
	}
	if len(in.Payload) == 0 {
		in.Payload = json.RawMessage(`{}`)
	}
	if in.TargetKind == "" {
		in.TargetKind = "job"
	}
	if in.TargetKind == "job" && strings.TrimSpace(in.JobType) == "" {
		return Schedule{}, errors.New("job_type is required when target_kind is job")
	}
	if in.TargetKind == "workflow" && in.WorkflowID == nil {
		return Schedule{}, errors.New("workflow_id is required when target_kind is workflow")
	}

	now := s.nowFn()
	nextRun, err := ComputeNextRun(in.ScheduleKind, in.CronExpression, in.IntervalSeconds, in.RunAt, in.Timezone, now)
	if err != nil {
		return Schedule{}, err
	}
	if in.ScheduleKind == "once" && in.RunAt != nil && nextRun == nil {
		// Allow immediate one-time schedules slightly in the past to run once right away.
		t := in.RunAt.UTC()
		nextRun = &t
	}

	var cronPtr *string
	if strings.TrimSpace(in.CronExpression) != "" {
		c := strings.TrimSpace(in.CronExpression)
		cronPtr = &c
	}
	var intPtr *int32
	if in.IntervalSeconds > 0 {
		v := in.IntervalSeconds
		intPtr = &v
	}
	var jobTypePtr *string
	if strings.TrimSpace(in.JobType) != "" {
		j := strings.TrimSpace(in.JobType)
		jobTypePtr = &j
	}

	var sc Schedule
	err = s.pool.QueryRow(ctx, `
		INSERT INTO schedules (
			project_id, name, description, schedule_kind, cron_expression, interval_seconds,
			run_at, timezone, target_kind, job_type, workflow_id, payload, input_artifact_id,
			priority, requested_runtime, missed_run_policy, overlap_policy, next_run_at, created_by
		) VALUES (
			$1, $2, $3, $4, $5, $6,
			$7, $8, $9, $10, $11, $12, $13,
			$14, $15, $16, $17, $18, $19
		)
		RETURNING id, project_id, name, description, schedule_kind, cron_expression, interval_seconds,
			run_at, timezone, target_kind, job_type, workflow_id, payload, input_artifact_id,
			priority, requested_runtime, missed_run_policy, overlap_policy, paused,
			next_run_at, last_run_at, created_at, updated_at
	`, in.ProjectID, in.Name, strings.TrimSpace(in.Description), in.ScheduleKind, cronPtr, intPtr,
		in.RunAt, in.Timezone, in.TargetKind, jobTypePtr, in.WorkflowID, in.Payload, in.InputArtifactID,
		in.Priority, in.RequestedRuntime, in.MissedRunPolicy, in.OverlapPolicy, nextRun, in.CreatedBy,
	).Scan(
		&sc.ID, &sc.ProjectID, &sc.Name, &sc.Description, &sc.ScheduleKind, &sc.CronExpression, &sc.IntervalSeconds,
		&sc.RunAt, &sc.Timezone, &sc.TargetKind, &sc.JobType, &sc.WorkflowID, &sc.Payload, &sc.InputArtifactID,
		&sc.Priority, &sc.RequestedRuntime, &sc.MissedRunPolicy, &sc.OverlapPolicy, &sc.Paused,
		&sc.NextRunAt, &sc.LastRunAt, &sc.CreatedAt, &sc.UpdatedAt,
	)
	return sc, err
}

func (s *Service) ListSchedules(ctx context.Context, projectID uuid.UUID) ([]Schedule, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, project_id, name, description, schedule_kind, cron_expression, interval_seconds,
			run_at, timezone, target_kind, job_type, workflow_id, payload, input_artifact_id,
			priority, requested_runtime, missed_run_policy, overlap_policy, paused,
			next_run_at, last_run_at, created_at, updated_at
		FROM schedules
		WHERE project_id = $1
		ORDER BY created_at DESC
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Schedule, 0)
	for rows.Next() {
		var sc Schedule
		if err := rows.Scan(
			&sc.ID, &sc.ProjectID, &sc.Name, &sc.Description, &sc.ScheduleKind, &sc.CronExpression, &sc.IntervalSeconds,
			&sc.RunAt, &sc.Timezone, &sc.TargetKind, &sc.JobType, &sc.WorkflowID, &sc.Payload, &sc.InputArtifactID,
			&sc.Priority, &sc.RequestedRuntime, &sc.MissedRunPolicy, &sc.OverlapPolicy, &sc.Paused,
			&sc.NextRunAt, &sc.LastRunAt, &sc.CreatedAt, &sc.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}

func (s *Service) GetSchedule(ctx context.Context, projectID, scheduleID uuid.UUID) (Schedule, error) {
	var sc Schedule
	err := s.pool.QueryRow(ctx, `
		SELECT id, project_id, name, description, schedule_kind, cron_expression, interval_seconds,
			run_at, timezone, target_kind, job_type, workflow_id, payload, input_artifact_id,
			priority, requested_runtime, missed_run_policy, overlap_policy, paused,
			next_run_at, last_run_at, created_at, updated_at
		FROM schedules
		WHERE id = $1 AND project_id = $2
	`, scheduleID, projectID).Scan(
		&sc.ID, &sc.ProjectID, &sc.Name, &sc.Description, &sc.ScheduleKind, &sc.CronExpression, &sc.IntervalSeconds,
		&sc.RunAt, &sc.Timezone, &sc.TargetKind, &sc.JobType, &sc.WorkflowID, &sc.Payload, &sc.InputArtifactID,
		&sc.Priority, &sc.RequestedRuntime, &sc.MissedRunPolicy, &sc.OverlapPolicy, &sc.Paused,
		&sc.NextRunAt, &sc.LastRunAt, &sc.CreatedAt, &sc.UpdatedAt,
	)
	return sc, err
}

func (s *Service) SetPaused(ctx context.Context, projectID, scheduleID uuid.UUID, paused bool) (Schedule, error) {
	sc, err := s.GetSchedule(ctx, projectID, scheduleID)
	if err != nil {
		return Schedule{}, err
	}
	var nextRun *time.Time
	if !paused {
		cronStr := ""
		if sc.CronExpression != nil {
			cronStr = *sc.CronExpression
		}
		var intSec int32
		if sc.IntervalSeconds != nil {
			intSec = *sc.IntervalSeconds
		}
		nextRun, _ = ComputeNextRun(sc.ScheduleKind, cronStr, intSec, sc.RunAt, sc.Timezone, s.nowFn())
	}
	err = s.pool.QueryRow(ctx, `
		UPDATE schedules
		SET paused = $3,
		    next_run_at = CASE WHEN $3 = FALSE THEN COALESCE($4, next_run_at) ELSE next_run_at END,
		    updated_at = NOW()
		WHERE id = $1 AND project_id = $2
		RETURNING id, project_id, name, description, schedule_kind, cron_expression, interval_seconds,
			run_at, timezone, target_kind, job_type, workflow_id, payload, input_artifact_id,
			priority, requested_runtime, missed_run_policy, overlap_policy, paused,
			next_run_at, last_run_at, created_at, updated_at
	`, scheduleID, projectID, paused, nextRun).Scan(
		&sc.ID, &sc.ProjectID, &sc.Name, &sc.Description, &sc.ScheduleKind, &sc.CronExpression, &sc.IntervalSeconds,
		&sc.RunAt, &sc.Timezone, &sc.TargetKind, &sc.JobType, &sc.WorkflowID, &sc.Payload, &sc.InputArtifactID,
		&sc.Priority, &sc.RequestedRuntime, &sc.MissedRunPolicy, &sc.OverlapPolicy, &sc.Paused,
		&sc.NextRunAt, &sc.LastRunAt, &sc.CreatedAt, &sc.UpdatedAt,
	)
	return sc, err
}

func (s *Service) DeleteSchedule(ctx context.Context, projectID, scheduleID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM schedules WHERE id = $1 AND project_id = $2`, scheduleID, projectID)
	return err
}

func (s *Service) ListScheduleRuns(ctx context.Context, projectID, scheduleID uuid.UUID, limit int) ([]ScheduleRun, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, schedule_id, project_id, scheduled_for, triggered_at, trigger_kind, status, job_id, workflow_run_id, error_message
		FROM schedule_runs
		WHERE schedule_id = $1 AND project_id = $2
		ORDER BY triggered_at DESC
		LIMIT $3
	`, scheduleID, projectID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ScheduleRun, 0)
	for rows.Next() {
		var r ScheduleRun
		if err := rows.Scan(&r.ID, &r.ScheduleID, &r.ProjectID, &r.ScheduledFor, &r.TriggeredAt, &r.TriggerKind, &r.Status, &r.JobID, &r.WorkflowRunID, &r.ErrorMessage); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// TriggerManual fires a schedule immediately outside its regular cadence.
func (s *Service) TriggerManual(ctx context.Context, projectID, scheduleID uuid.UUID) (ScheduleRun, error) {
	sc, err := s.GetSchedule(ctx, projectID, scheduleID)
	if err != nil {
		return ScheduleRun{}, err
	}
	return s.dispatchOccurrence(ctx, sc, s.nowFn(), "manual")
}

// ProcessDueSchedules claims due unpaused schedules with FOR UPDATE SKIP LOCKED,
// applies missed-run and overlap policies, and records deduplicated schedule_runs.
func (s *Service) ProcessDueSchedules(ctx context.Context) (int, error) {
	now := s.nowFn()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		SELECT id, project_id, name, description, schedule_kind, cron_expression, interval_seconds,
			run_at, timezone, target_kind, job_type, workflow_id, payload, input_artifact_id,
			priority, requested_runtime, missed_run_policy, overlap_policy, paused,
			next_run_at, last_run_at, created_at, updated_at
		FROM schedules
		WHERE paused = FALSE AND next_run_at IS NOT NULL AND next_run_at <= $1
		ORDER BY next_run_at ASC
		LIMIT 20
		FOR UPDATE SKIP LOCKED
	`, now)
	if err != nil {
		return 0, err
	}
	due := make([]Schedule, 0)
	for rows.Next() {
		var sc Schedule
		if err := rows.Scan(
			&sc.ID, &sc.ProjectID, &sc.Name, &sc.Description, &sc.ScheduleKind, &sc.CronExpression, &sc.IntervalSeconds,
			&sc.RunAt, &sc.Timezone, &sc.TargetKind, &sc.JobType, &sc.WorkflowID, &sc.Payload, &sc.InputArtifactID,
			&sc.Priority, &sc.RequestedRuntime, &sc.MissedRunPolicy, &sc.OverlapPolicy, &sc.Paused,
			&sc.NextRunAt, &sc.LastRunAt, &sc.CreatedAt, &sc.UpdatedAt,
		); err != nil {
			rows.Close()
			return 0, err
		}
		due = append(due, sc)
	}
	rows.Close()

	if len(due) == 0 {
		return 0, nil
	}

	type occurrence struct {
		sched        Schedule
		scheduledFor time.Time
		kind         string
	}
	var toDispatch []occurrence

	for _, sc := range due {
		cronStr := ""
		if sc.CronExpression != nil {
			cronStr = *sc.CronExpression
		}
		var intSec int32
		if sc.IntervalSeconds != nil {
			intSec = *sc.IntervalSeconds
		}

		// Compute occurrences according to missed_run_policy
		cur := *sc.NextRunAt
		var nextFuture *time.Time

		if sc.ScheduleKind == "once" {
			toDispatch = append(toDispatch, occurrence{sched: sc, scheduledFor: cur, kind: "scheduled"})
			nextFuture = nil
		} else {
			switch sc.MissedRunPolicy {
			case "catch_up":
				const maxCatchUp = 5
				count := 0
				for !cur.After(now) && count < maxCatchUp {
					k := "scheduled"
					if count > 0 {
						k = "catch_up"
					}
					toDispatch = append(toDispatch, occurrence{sched: sc, scheduledFor: cur, kind: k})
					nxt, err := ComputeNextRun(sc.ScheduleKind, cronStr, intSec, sc.RunAt, sc.Timezone, cur)
					if err != nil || nxt == nil {
						break
					}
					cur = *nxt
					count++
				}
				nextFuture, _ = ComputeNextRun(sc.ScheduleKind, cronStr, intSec, sc.RunAt, sc.Timezone, now)
			case "execute_once":
				toDispatch = append(toDispatch, occurrence{sched: sc, scheduledFor: cur, kind: "scheduled"})
				nextFuture, _ = ComputeNextRun(sc.ScheduleKind, cronStr, intSec, sc.RunAt, sc.Timezone, now)
			default: // "skip"
				// Fire if within 2 minutes of scheduled time; otherwise skip missed slots and jump to next future slot.
				if now.Sub(cur) <= 2*time.Minute {
					toDispatch = append(toDispatch, occurrence{sched: sc, scheduledFor: cur, kind: "scheduled"})
				}
				nextFuture, _ = ComputeNextRun(sc.ScheduleKind, cronStr, intSec, sc.RunAt, sc.Timezone, now)
			}
		}

		_, err := tx.Exec(ctx, `
			UPDATE schedules
			SET last_run_at = $2,
			    next_run_at = $3,
			    paused = CASE WHEN schedule_kind = 'once' THEN TRUE ELSE paused END,
			    updated_at = NOW()
			WHERE id = $1
		`, sc.ID, now, nextFuture)
		if err != nil {
			return 0, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}

	dispatched := 0
	for _, occ := range toDispatch {
		if _, err := s.dispatchOccurrence(ctx, occ.sched, occ.scheduledFor, occ.kind); err == nil {
			dispatched++
		}
	}
	return dispatched, nil
}

func (s *Service) dispatchOccurrence(ctx context.Context, sc Schedule, scheduledFor time.Time, triggerKind string) (ScheduleRun, error) {
	// Overlap policy check
	if sc.OverlapPolicy == "skip" {
		var active int
		_ = s.pool.QueryRow(ctx, `
			SELECT COUNT(*)::int
			FROM schedule_runs sr
			LEFT JOIN jobs j ON j.id = sr.job_id
			LEFT JOIN workflow_runs wr ON wr.id = sr.workflow_run_id
			WHERE sr.schedule_id = $1
			  AND (j.status IN ('pending', 'queued', 'running', 'retry_wait') OR wr.status IN ('pending', 'running'))
		`, sc.ID).Scan(&active)
		if active > 0 {
			var skipped ScheduleRun
			err := s.pool.QueryRow(ctx, `
				INSERT INTO schedule_runs (schedule_id, project_id, scheduled_for, trigger_kind, status)
				VALUES ($1, $2, $3, $4, 'skipped_overlap')
				ON CONFLICT (schedule_id, scheduled_for) DO NOTHING
				RETURNING id, schedule_id, project_id, scheduled_for, triggered_at, trigger_kind, status, job_id, workflow_run_id, error_message
			`, sc.ID, sc.ProjectID, scheduledFor.UTC(), triggerKind).Scan(
				&skipped.ID, &skipped.ScheduleID, &skipped.ProjectID, &skipped.ScheduledFor, &skipped.TriggeredAt,
				&skipped.TriggerKind, &skipped.Status, &skipped.JobID, &skipped.WorkflowRunID, &skipped.ErrorMessage,
			)
			return skipped, err
		}
	}

	// Reserve durable schedule_runs row via UNIQUE (schedule_id, scheduled_for) to guarantee zero duplicate dispatches!
	var run ScheduleRun
	err := s.pool.QueryRow(ctx, `
		INSERT INTO schedule_runs (schedule_id, project_id, scheduled_for, trigger_kind, status)
		VALUES ($1, $2, $3, $4, 'submitted')
		ON CONFLICT (schedule_id, scheduled_for) DO NOTHING
		RETURNING id, schedule_id, project_id, scheduled_for, triggered_at, trigger_kind, status, job_id, workflow_run_id, error_message
	`, sc.ID, sc.ProjectID, scheduledFor.UTC(), triggerKind).Scan(
		&run.ID, &run.ScheduleID, &run.ProjectID, &run.ScheduledFor, &run.TriggeredAt,
		&run.TriggerKind, &run.Status, &run.JobID, &run.WorkflowRunID, &run.ErrorMessage,
	)
	if err != nil {
		return ScheduleRun{}, err
	}

	if sc.TargetKind == "workflow" && sc.WorkflowID != nil && s.triggerWorkflow != nil {
		wfRunID, wfErr := s.triggerWorkflow(ctx, sc.ProjectID, *sc.WorkflowID, sc.InputArtifactID, sc.Payload, "schedule:"+sc.ID.String())
		if wfErr != nil {
			msg := wfErr.Error()
			_, _ = s.pool.Exec(ctx, `UPDATE schedule_runs SET status = 'failed', error_message = $2 WHERE id = $1`, run.ID, msg)
			run.Status = "failed"
			run.ErrorMessage = &msg
			return run, wfErr
		}
		_, _ = s.pool.Exec(ctx, `UPDATE schedule_runs SET workflow_run_id = $2 WHERE id = $1`, run.ID, wfRunID)
		run.WorkflowRunID = &wfRunID
	} else if sc.JobType != nil && s.jobSvc != nil {
		idemKey := fmt.Sprintf("sched:%s:%d", sc.ID.String(), scheduledFor.UTC().Unix())
		jobDTO, _, jErr := s.jobSvc.CreateJob(ctx, jobs.CreateJobInput{
			Type:             *sc.JobType,
			Payload:          sc.Payload,
			InputArtifactID:  sc.InputArtifactID,
			Priority:         sc.Priority,
			PrioritySet:      true,
			RequestedRuntime: sc.RequestedRuntime,
			IdempotencyKey:   idemKey,
		})
		if jErr != nil {
			msg := jErr.Error()
			_, _ = s.pool.Exec(ctx, `UPDATE schedule_runs SET status = 'failed', error_message = $2 WHERE id = $1`, run.ID, msg)
			run.Status = "failed"
			run.ErrorMessage = &msg
			return run, jErr
		}
		// Tag the created job with the schedule's project_id for tenant isolation
		_, _ = s.pool.Exec(ctx, `UPDATE jobs SET project_id = $2 WHERE id = $1`, jobDTO.ID, sc.ProjectID)
		_, _ = s.pool.Exec(ctx, `UPDATE schedule_runs SET job_id = $2 WHERE id = $1`, run.ID, jobDTO.ID)
		run.JobID = &jobDTO.ID
	}

	if s.emitEvent != nil {
		s.emitEvent(ctx, sc.ProjectID, "schedule.triggered", run.ID.String(), map[string]any{
			"schedule_id":     sc.ID.String(),
			"schedule_name":   sc.Name,
			"scheduled_for":   scheduledFor.UTC(),
			"job_id":          run.JobID,
			"workflow_run_id": run.WorkflowRunID,
		})
	}
	return run, nil
}
