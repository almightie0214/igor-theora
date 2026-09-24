package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

// ExecutionWakeCommand records an operator's request for the currently stopped
// work in a Task. It grants no new budget, effect authority or future restart.
// The browser supplies owner revisions, never a Run or reservation identity.
type ExecutionWakeCommand struct {
	Project                 ProjectKey
	Goal                    GoalID
	Task                    TaskID
	CommandID               string
	ExpectedRevision        GraphRevision
	ExpectedScopeRevision   uint64
	ExpectedControlRevision uint64
	CurrentCrew             *CrewConfigurationStop `json:"-"`
	ProviderReady           bool                   `json:"-"`
}

// Bridge supplies current Crew owner evidence; the original stopped Run keeps
// the revision that failed before Studio admission or an external operation.
type CrewConfigurationStop struct {
	Revision uint64
	Digest   [32]byte
}

// A retained owner intent or completed allocation is evidence, not permission
// to restart cancelled work. Task wake binds the stopped result and current
// graph/control; a project wake or an unrelated unpause grants no such intent.
func requireExecutionResumeIntent(ctx context.Context, tx *sql.Tx, q ExecutionRequest) error {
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
	_, err := readExecutionWake(ctx, tx, q.Project, q.RunID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrResumeDenied
	}
	return err
}

type ExecutionWakeSource struct {
	Run          string
	ResultDigest [32]byte
}

type ExecutionWakeReceipt struct {
	Kind, CommandID, Principal, AuthorityRevision string
	Project                                       ProjectKey
	Goal                                          GoalID
	Task                                          TaskID
	Revision                                      GraphRevision
	ScopeRevision, ControlRevision                uint64
	Sources                                       []ExecutionWakeSource
}

// RequestExecutionWake seals only sources that are stopped at this transaction.
// The existing command receipt/event store preserves exact response-loss replay.
// Receipt delivery does not settle an operation or change a Node's state.
func (r Root) RequestExecutionWake(ctx context.Context, caller ExecutionPolicyCaller, c ExecutionWakeCommand) (out ExecutionWakeReceipt, err error) {
	if err = caller.validate(c.Project); err != nil {
		return out, err
	}
	if err = validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	digest := commandDigest("execution_wake", struct {
		Principal string
		Command   ExecutionWakeCommand
	}{caller.Principal, c})
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		found, e := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if e != nil || found {
			return e
		}
		out, e = prepareExecutionWake(ctx, tx, caller, c, r.store.runtime.policy.Capacity)
		if e != nil {
			return e
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, string(c.Task), "", digest, out)
	})
	return out, err
}

func prepareExecutionWake(ctx context.Context, tx *sql.Tx, caller ExecutionPolicyCaller, c ExecutionWakeCommand, capacity int) (ExecutionWakeReceipt, error) {
	var out ExecutionWakeReceipt
	scope, control, err := ownerContinuationAdmission(ctx, tx, c.Project, c.Goal, c.Task)
	if err != nil {
		return out, err
	}
	if scope.Revision != c.ExpectedScopeRevision || control.Revision != c.ExpectedControlRevision {
		return out, ErrExecutionControlStale
	}
	if _, err = validateExecutionResume(ctx, tx, caller, scope); err != nil {
		return out, err
	}
	snapshot, _, err := loadClaimSnapshot(ctx, tx, ClaimCommand{Project: c.Project, Goal: c.Goal}, 1)
	if err != nil {
		return out, err
	}
	task := lineageTask(snapshot.Bundle, c.Task)
	if task.ID != c.Task || task.Graph.Revision != c.ExpectedRevision {
		return out, ErrRevisionConflict
	}
	candidates, err := executionWakeSources(ctx, tx, c, task.Graph)
	if err != nil {
		return out, err
	}
	if len(candidates) == 0 {
		return out, ErrResumeDenied
	}
	if err := resumeWakePreparations(ctx, tx, c, candidates, capacity); err != nil {
		return out, err
	}
	sources := make([]ExecutionWakeSource, len(candidates))
	for i := range candidates {
		sources[i] = candidates[i].Source
	}
	return ExecutionWakeReceipt{Kind: "execution_wake", CommandID: c.CommandID, Principal: caller.Principal, AuthorityRevision: caller.AuthorityRevision,
		Project: c.Project, Goal: c.Goal, Task: c.Task, Revision: task.Graph.Revision, ScopeRevision: scope.Revision, ControlRevision: control.Revision, Sources: sources}, nil
}

type executionWakeCandidate struct {
	Source ExecutionWakeSource
	Result SettleCommand
}

func resumeWakePreparations(ctx context.Context, tx *sql.Tx, c ExecutionWakeCommand, sources []executionWakeCandidate, capacity int) error {
	configurationStops, configurationResumed := 0, 0
	for _, candidate := range sources {
		source, result := candidate.Source, candidate.Result
		if result.Reason == "model_capability_options_unavailable" {
			if !c.ProviderReady {
				return ErrResumeDenied
			}
			if err := resumeStoppedPreparationSource(ctx, tx, c, source, "provider-resume-"+source.Run, nil, false, capacity); err != nil {
				return err
			}
			continue
		}
		if result.Reason != "crew_configuration_required" {
			continue
		}
		configurationStops++
		ok, err := resumeCrewConfigurationSource(ctx, tx, c, source, result, capacity)
		if err != nil {
			return err
		}
		if ok {
			configurationResumed++
		}
	}
	if configurationStops != configurationResumed {
		return ErrResumeDenied
	}
	return nil
}

func resumeCrewConfigurationSource(ctx context.Context, tx *sql.Tx, c ExecutionWakeCommand, source ExecutionWakeSource, result SettleCommand, capacity int) (bool, error) {
	var prior CrewConfigurationStop
	if result.Class != "parked" || result.EffectState != "settled" || json.Unmarshal(result.Checkpoint, &prior) != nil || prior.Revision == 0 {
		return false, ErrInvalidResult
	}
	if c.CurrentCrew == nil || c.CurrentCrew.Revision <= prior.Revision || c.CurrentCrew.Digest == prior.Digest {
		return false, nil
	}
	return true, resumeStoppedPreparationSource(ctx, tx, c, source, "crew-resume-"+source.Run, c.CurrentCrew, true, capacity)
}

func resumeStoppedPreparationSource(ctx context.Context, tx *sql.Tx, c ExecutionWakeCommand, source ExecutionWakeSource, identity string, current *CrewConfigurationStop, requireNoOperations bool, capacity int) error {
	var pending int
	query := `SELECT count(*) FROM flow_execution_operations o WHERE project=? AND run_id=? AND ` + executionOperationLocalHold
	if requireNoOperations {
		query = `SELECT count(*) FROM flow_execution_operations WHERE project=? AND run_id=?`
	}
	if err := tx.QueryRowContext(ctx, query, c.Project, source.Run).Scan(&pending); err != nil {
		return err
	}
	if pending != 0 {
		return ErrResumeDenied
	}
	q, err := resumeTarget(ctx, tx, ResumeParkedCommand{Project: c.Project, ExpectedRun: source.Run})
	if err != nil {
		return err
	}
	if err := resumeProjection(ctx, tx, q, capacity); err != nil {
		return err
	}
	receipt := ResumeReceipt{Resumed: true, RunID: source.Run}
	digest := commandDigest("wake_resume", struct {
		Source ExecutionWakeSource
		Crew   *CrewConfigurationStop
	}{source, current})
	return persistCommand(ctx, tx, c.Project, identity, source.Run, source.Run, digest, receipt)
}

func executionWakeSources(ctx context.Context, tx *sql.Tx, c ExecutionWakeCommand, g ExecutionGraph) ([]executionWakeCandidate, error) {
	rows, err := tx.QueryContext(ctx, `SELECT r.id,r.result_digest,r.result FROM flow_runs r
 JOIN flow_nodes n ON n.project=r.project AND n.graph_id=r.graph_id AND n.id=r.node_id
 WHERE r.project=? AND r.graph_id=? AND n.graph_revision=? AND n.state='parked' AND r.state='suspended'
 AND r.id=(SELECT x.id FROM flow_runs x WHERE x.project=r.project AND x.graph_id=r.graph_id AND x.node_id=r.node_id ORDER BY x.graph_revision DESC,x.ordinal DESC LIMIT 1)
 ORDER BY r.id`, c.Project, g.Revision.ID, g.Revision.Revision)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []executionWakeCandidate
	for rows.Next() {
		var candidate executionWakeCandidate
		var digest, result []byte
		if err = rows.Scan(&candidate.Source.Run, &digest, &result); err != nil {
			return nil, err
		}
		if len(digest) != len(candidate.Source.ResultDigest) || json.Unmarshal(result, &candidate.Result) != nil {
			return nil, ErrInvalidResult
		}
		copy(candidate.Source.ResultDigest[:], digest)
		out = append(out, candidate)
	}
	return out, rows.Err()
}

// QueryExecutionWake returns a currently applicable intent for this exact stopped
// source. A previous intent cannot restart a later Run, or survive a scope/control
// replacement. Historical HTTP command replay remains available independently.
func (r Root) QueryExecutionWake(ctx context.Context, project ProjectKey, run string) (out ExecutionWakeReceipt, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var e error
		out, e = readExecutionWake(ctx, tx, project, run)
		return e
	})
	return out, err
}

func readExecutionWake(ctx context.Context, tx *sql.Tx, project ProjectKey, run string) (ExecutionWakeReceipt, error) {
	var out ExecutionWakeReceipt
	var raw, digest []byte
	err := tx.QueryRowContext(ctx, `SELECT e.evidence,r.result_digest FROM flow_events e
 JOIN flow_runs r ON r.project=e.project AND r.id=? AND r.state='suspended'
 JOIN flow_tasks t ON t.project=r.project AND t.graph_id=r.graph_id
 JOIN flow_nodes n ON n.project=t.project AND n.graph_id=t.graph_id AND n.graph_revision=t.graph_revision AND n.id=r.node_id AND n.state='parked'
 WHERE e.project=? AND json_extract(e.evidence,'$.Kind')='execution_wake'
 AND json_extract(e.evidence,'$.Goal')=t.goal_id AND json_extract(e.evidence,'$.Task')=t.id
 AND r.id=(SELECT x.id FROM flow_runs x WHERE x.project=r.project AND x.graph_id=r.graph_id AND x.node_id=r.node_id ORDER BY x.graph_revision DESC,x.ordinal DESC LIMIT 1)
 AND EXISTS(SELECT 1 FROM json_each(e.evidence,'$.Sources') s WHERE json_extract(s.value,'$.Run')=r.id)
 ORDER BY e.sequence DESC LIMIT 1`, run, project).Scan(&raw, &digest)
	if err != nil {
		return out, err
	}
	if json.Unmarshal(raw, &out) != nil || out.Project != project {
		return out, ErrInvalidResult
	}
	scope, err := loadExecutionScope(ctx, tx, project)
	if err != nil {
		return out, err
	}
	control, err := loadExecutionControl(ctx, tx, project)
	if err != nil {
		return out, err
	}
	if control.Paused || scope.Revision != out.ScopeRevision || control.Revision != out.ControlRevision || !slices.Contains(scope.Members, ScopeTaskRef{Goal: out.Goal, Task: out.Task}) {
		return out, sql.ErrNoRows
	}
	snapshot, _, err := loadClaimSnapshot(ctx, tx, ClaimCommand{Project: project, Goal: out.Goal}, 1)
	if err != nil {
		return out, err
	}
	if lineageTask(snapshot.Bundle, out.Task).Graph.Revision != out.Revision {
		return out, sql.ErrNoRows
	}
	for _, source := range out.Sources {
		if source.Run == run && equalDigest(digest, source.ResultDigest) {
			return out, nil
		}
	}
	return out, sql.ErrNoRows
}

// This is a current workflow-change guard, not a claim or resource release.
// Scheduler capacity can wait after installation; a missing policy/budget cannot.
func ownerContinuationAdmission(ctx context.Context, tx *sql.Tx, project ProjectKey, goal GoalID, task TaskID) (ExecutionScopeReceipt, ExecutionControlReceipt, error) {
	scope, _, reason, err := scopeClaimAdmission(ctx, tx, project)
	var control ExecutionControlReceipt
	if err != nil {
		return scope, control, err
	}
	if reason != "" && reason != "capacity_wait" || !slices.Contains(scope.Members, ScopeTaskRef{Goal: goal, Task: task}) {
		return scope, control, ErrExecutionResumeBlocked
	}
	control, err = loadExecutionControl(ctx, tx, project)
	if err == nil && control.Paused {
		err = ErrExecutionResumeBlocked
	}
	return scope, control, err
}
