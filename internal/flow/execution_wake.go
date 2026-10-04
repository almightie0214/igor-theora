package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

// CrewConfigurationStop is trusted Bridge evidence for a preparation that
// stopped before provider admission. Normal dispatch records this checkpoint.
type CrewConfigurationStop struct {
	Revision uint64
	Digest   [32]byte
}

// A cancelled Run can recover only from the exact StartExecution transaction
// that bound its immutable result digest. Observation and ordinary wake never
// create this authority.
func requireExecutionStartIntent(ctx context.Context, tx *sql.Tx, q ExecutionRequest) error {
	var state string
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT state,result FROM flow_execution_records WHERE project=? AND id=?`, q.Project, q.RunID).Scan(&state, &raw); err != nil {
		return err
	}
	if state != "suspended" {
		return nil
	}
	var result SettleCommand
	if err := json.Unmarshal(raw, &result); err != nil {
		return err
	}
	if result.Reason != "cancelled" {
		return nil
	}
	_, err := readExecutionStartSource(ctx, tx, q.Project, q.RunID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrResumeDenied
	}
	return err
}

func readExecutionStartSource(ctx context.Context, tx *sql.Tx, project ProjectKey, run string) (ExecutionStartReceipt, error) {
	var raw, digest []byte
	err := tx.QueryRowContext(ctx, `SELECT e.evidence,r.result_digest FROM flow_events e
 JOIN flow_execution_records r ON r.project=e.project AND r.id=? AND r.state='suspended'
 JOIN flow_tasks t ON t.project=r.project AND t.workflow_id=r.workflow_id
 JOIN flow_work_records n ON n.project=t.project AND n.workflow_id=t.workflow_id  AND n.id=r.work_unit AND n.state='parked'
 WHERE e.project=? AND json_extract(e.evidence,'$.Kind')='execution_start'
 AND r.id=(SELECT x.id FROM flow_execution_records x WHERE x.project=r.project AND x.workflow_id=r.workflow_id AND x.work_unit=r.work_unit ORDER BY execution_sequence DESC LIMIT 1)
 AND (EXISTS(SELECT 1 FROM json_each(e.evidence,'$.Sources') s WHERE json_extract(s.value,'$.Run')=r.id)
 OR EXISTS(SELECT 1 FROM json_each(e.evidence,'$.Paths') p,json_each(p.value,'$.Sources') s WHERE json_extract(s.value,'$.Run')=r.id))
 ORDER BY e.sequence DESC LIMIT 1`, run, project).Scan(&raw, &digest)
	if err != nil {
		return ExecutionStartReceipt{}, err
	}
	out, err := decodeExecutionStartSource(raw, digest, project, run)
	if err != nil {
		return ExecutionStartReceipt{}, err
	}
	scope, err := loadExecutionScope(ctx, tx, project)
	if err != nil {
		return out, err
	}
	var goal GoalID
	var task TaskID
	if err = tx.QueryRowContext(ctx, `SELECT t.goal_id,t.id FROM flow_execution_records r JOIN flow_tasks t ON t.project=r.project AND t.workflow_id=r.workflow_id WHERE r.project=? AND r.id=?`, project, run).Scan(&goal, &task); err != nil {
		return out, err
	}
	ref := ScopeTaskRef{Goal: goal, Task: task}
	if !slices.Contains(scope.Members, ref) || !slices.Contains(out.Members, ref) {
		return out, sql.ErrNoRows
	}
	held, err := effectiveExecutionHold(ctx, tx, project, goal, task)
	if err != nil {
		return out, err
	}
	if held {
		return out, sql.ErrNoRows
	}
	hold, err := loadExecutionHold(ctx, tx, out.Target)
	if err != nil {
		return out, err
	}
	if hold.Active || hold.Generation != out.HoldGeneration {
		return out, sql.ErrNoRows
	}
	return out, nil
}

func decodeExecutionStartSource(raw, digest []byte, project ProjectKey, run string) (ExecutionStartReceipt, error) {
	var out ExecutionStartReceipt
	if json.Unmarshal(raw, &out) != nil || out.Kind != "execution_start" || out.Target.Project != project {
		return ExecutionStartReceipt{}, ErrInvalidResult
	}
	if !executionStartBindsSource(out, run, digest) {
		return ExecutionStartReceipt{}, sql.ErrNoRows
	}
	return out, nil
}

func executionStartBindsSource(start ExecutionStartReceipt, run string, digest []byte) bool {
	sources := slices.Clone(start.Sources)
	for _, path := range start.Paths {
		sources = append(sources, path.Sources...)
	}
	return slices.ContainsFunc(sources, func(source ExecutionStartSource) bool {
		return source.Run == run && equalDigest(digest, source.ResultDigest)
	})
}

// This is a current workflow-change guard, not a claim or resource release.
// Scheduler capacity can wait after installation; missing scope cannot.
func ownerContinuationAdmission(ctx context.Context, tx *sql.Tx, project ProjectKey, goal GoalID, task TaskID) (ExecutionScopeReceipt, ExecutionControlReceipt, error) {
	scope, reason, err := scopeClaimAdmission(ctx, tx, project)
	var control ExecutionControlReceipt
	if err != nil {
		return scope, control, err
	}
	if reason != "" || !slices.Contains(scope.Members, ScopeTaskRef{Goal: goal, Task: task}) {
		return scope, control, ErrExecutionResumeBlocked
	}
	control, err = loadExecutionControl(ctx, tx, project)
	if err == nil && control.Paused {
		err = ErrExecutionResumeBlocked
	}
	return scope, control, err
}
