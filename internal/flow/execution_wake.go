package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

// CrewConfigurationStop is trusted Bridge evidence for a preparation that
// stopped before provider admission. It is carried only by StartExecution.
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
	if err := tx.QueryRowContext(ctx, `SELECT state,result FROM flow_runs WHERE project=? AND id=?`, q.Project, q.RunID).Scan(&state, &raw); err != nil {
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

type executionStartCandidate struct {
	Ref              ScopeTaskRef
	Source           ExecutionStartSource
	Result           SettleCommand
	CheckpointDigest [32]byte
}

// prepareExecutionStartRecovery runs inside StartExecution after membership is
// installed and the target's own hold is cleared. Child and ancestor holds are
// rechecked per source so one blocked branch cannot stall safe siblings.
func prepareExecutionStartRecovery(ctx context.Context, tx *sql.Tx, command StartExecutionCommand, members []ScopeTaskRef) ([]ExecutionStartSource, []ExecutionStartSourceBlocker, error) {
	candidates, err := executionStartSources(ctx, tx, command.Target.Project, members)
	if err != nil {
		return nil, nil, err
	}
	var sources []ExecutionStartSource
	var blockers []ExecutionStartSourceBlocker
	for _, candidate := range candidates {
		held, err := effectiveExecutionHold(ctx, tx, command.Target.Project, candidate.Ref.Goal, candidate.Ref.Task)
		if err != nil {
			return nil, nil, err
		}
		if held {
			blockers = append(blockers, ExecutionStartSourceBlocker{Run: candidate.Source.Run, Reason: "execution_held"})
			continue
		}
		if err = prepareExecutionStartSource(ctx, tx, command, candidate); err != nil {
			if errors.Is(err, ErrResumeDenied) {
				continue
			}
			return nil, nil, err
		}
		sources = append(sources, candidate.Source)
	}
	return sources, blockers, nil
}

func attachExecutionStartRecovery(ctx context.Context, tx *sql.Tx, command StartExecutionCommand, members []ScopeTaskRef, receipt *ExecutionStartReceipt) error {
	var err error
	receipt.Sources, receipt.SourceBlockers, err = prepareExecutionStartRecovery(ctx, tx, command, members)
	if err != nil || len(receipt.SourceBlockers) == 0 {
		return err
	}
	receipt.Blockers = append(receipt.Blockers, "source_blocked")
	slices.Sort(receipt.Blockers)
	receipt.Disposition = StartAcceptedBlocked
	return nil
}

func prepareExecutionStartSource(ctx context.Context, tx *sql.Tx, command StartExecutionCommand, candidate executionStartCandidate) error {
	result := candidate.Result
	switch result.Reason {
	case "cancelled":
		receipt, accountContinuation := command.ContinuationReceipts[candidate.Source.Run]
		if !accountContinuation {
			return ErrResumeDenied
		}
		if !validContinuationReceipt(receipt, candidate) {
			return ErrResumeDenied
		}
		return resumeStartPreparationSource(ctx, tx, command.Target.Project, command.CommandID, candidate.Source, false)
	case "crew_configuration_required":
		return resumeStartCrewSource(ctx, tx, command, candidate)
	default:
		if !RuntimeContinuationReason(result.Reason) {
			return nil
		}
		if result.Class != "parked" || result.EffectState != "settled" || !validContinuationReceipt(command.ContinuationReceipts[candidate.Source.Run], candidate) {
			return ErrResumeDenied
		}
		return resumeStartPreparationSource(ctx, tx, command.Target.Project, command.CommandID, candidate.Source, false)
	}
}

func validContinuationReceipt(receipt ContinuationReceipt, candidate executionStartCandidate) bool {
	return candidate.CheckpointDigest != [32]byte{} && candidate.Result.AgentRun != "" && candidate.Result.ManifestDigest != [32]byte{} &&
		receipt.Run == candidate.Source.Run && receipt.AgentRun == candidate.Result.AgentRun && receipt.ManifestDigest == candidate.Result.ManifestDigest &&
		receipt.Workspace != "" && receipt.CheckpointDigest == candidate.CheckpointDigest
}

func resumeStartCrewSource(ctx context.Context, tx *sql.Tx, command StartExecutionCommand, candidate executionStartCandidate) error {
	var prior CrewConfigurationStop
	result := candidate.Result
	if result.Class != "parked" || result.EffectState != "settled" || json.Unmarshal(result.Checkpoint, &prior) != nil || prior.Revision == 0 {
		return ErrInvalidResult
	}
	if command.CurrentCrew == nil || command.CurrentCrew.Revision <= prior.Revision || command.CurrentCrew.Digest == prior.Digest {
		return ErrResumeDenied
	}
	return resumeStartPreparationSource(ctx, tx, command.Target.Project, command.CommandID, candidate.Source, true)
}

func resumeStartPreparationSource(ctx context.Context, tx *sql.Tx, project ProjectKey, startID string, source ExecutionStartSource, requireNoOperations bool) error {
	var pending int
	query := `SELECT count(*) FROM flow_execution_operations o WHERE project=? AND run_id=? AND ` + executionOperationLocalHold
	if requireNoOperations {
		query = `SELECT count(*) FROM flow_execution_operations WHERE project=? AND run_id=?`
	}
	if err := tx.QueryRowContext(ctx, query, project, source.Run).Scan(&pending); err != nil {
		return err
	}
	if pending != 0 {
		return ErrResumeDenied
	}
	q, err := resumeTarget(ctx, tx, ResumeParkedCommand{Project: project, ExpectedRun: source.Run})
	if err != nil {
		return err
	}
	if err = resumeProjection(ctx, tx, q); err != nil {
		return err
	}
	receipt := ResumeReceipt{Resumed: true, RunID: source.Run}
	digest := commandDigest("start_resume", struct {
		Start  string
		Source ExecutionStartSource
	}{startID, source})
	return persistCommand(ctx, tx, project, "start-resume-"+source.Run, source.Run, source.Run, digest, receipt)
}

func executionStartSources(ctx context.Context, tx *sql.Tx, project ProjectKey, members []ScopeTaskRef) ([]executionStartCandidate, error) {
	selected := make(map[ScopeTaskRef]bool, len(members))
	for _, member := range members {
		selected[member] = true
	}
	rows, err := tx.QueryContext(ctx, `SELECT t.goal_id,t.id,r.id,r.result_digest,r.result FROM flow_runs r
 JOIN flow_tasks t ON t.project=r.project AND t.graph_id=r.graph_id
 JOIN flow_nodes n ON n.project=t.project AND n.graph_id=t.graph_id AND n.graph_revision=t.graph_revision AND n.id=r.node_id
 WHERE r.project=? AND n.state='parked' AND r.state='suspended'
 AND r.id=(SELECT x.id FROM flow_runs x WHERE x.project=r.project AND x.graph_id=r.graph_id AND x.node_id=r.node_id ORDER BY x.graph_revision DESC,x.ordinal DESC LIMIT 1)
 ORDER BY r.id`, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []executionStartCandidate
	for rows.Next() {
		var candidate executionStartCandidate
		var digest, result []byte
		if err = rows.Scan(&candidate.Ref.Goal, &candidate.Ref.Task, &candidate.Source.Run, &digest, &result); err != nil {
			return nil, err
		}
		if !selected[candidate.Ref] {
			continue
		}
		if len(digest) != len(candidate.Source.ResultDigest) || json.Unmarshal(result, &candidate.Result) != nil {
			return nil, ErrInvalidResult
		}
		copy(candidate.Source.ResultDigest[:], digest)
		if len(candidate.Result.Checkpoint) != 0 {
			candidate.CheckpointDigest = sha256.Sum256(candidate.Result.Checkpoint)
		}
		out = append(out, candidate)
	}
	return out, rows.Err()
}

func readExecutionStartSource(ctx context.Context, tx *sql.Tx, project ProjectKey, run string) (ExecutionStartReceipt, error) {
	var raw, digest []byte
	err := tx.QueryRowContext(ctx, `SELECT e.evidence,r.result_digest FROM flow_events e
 JOIN flow_runs r ON r.project=e.project AND r.id=? AND r.state='suspended'
 JOIN flow_tasks t ON t.project=r.project AND t.graph_id=r.graph_id
 JOIN flow_nodes n ON n.project=t.project AND n.graph_id=t.graph_id AND n.graph_revision=t.graph_revision AND n.id=r.node_id AND n.state='parked'
 WHERE e.project=? AND json_extract(e.evidence,'$.Kind')='execution_start'
 AND r.id=(SELECT x.id FROM flow_runs x WHERE x.project=r.project AND x.graph_id=r.graph_id AND x.node_id=r.node_id ORDER BY x.graph_revision DESC,x.ordinal DESC LIMIT 1)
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
	if err = tx.QueryRowContext(ctx, `SELECT t.goal_id,t.id FROM flow_runs r JOIN flow_tasks t ON t.project=r.project AND t.graph_id=r.graph_id WHERE r.project=? AND r.id=?`, project, run).Scan(&goal, &task); err != nil {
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
// Scheduler capacity can wait after installation; a missing policy/budget cannot.
func ownerContinuationAdmission(ctx context.Context, tx *sql.Tx, project ProjectKey, goal GoalID, task TaskID) (ExecutionScopeReceipt, ExecutionControlReceipt, error) {
	scope, _, reason, err := scopeClaimAdmission(ctx, tx, project)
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
