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
		out, e = prepareExecutionWake(ctx, tx, caller, c)
		if e != nil {
			return e
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, string(c.Task), "", digest, out)
	})
	return out, err
}

func prepareExecutionWake(ctx context.Context, tx *sql.Tx, caller ExecutionPolicyCaller, c ExecutionWakeCommand) (ExecutionWakeReceipt, error) {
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
	sources, err := executionWakeSources(ctx, tx, c, task.Graph)
	if err != nil {
		return out, err
	}
	if len(sources) == 0 {
		return out, ErrResumeDenied
	}
	return ExecutionWakeReceipt{Kind: "execution_wake", CommandID: c.CommandID, Principal: caller.Principal, AuthorityRevision: caller.AuthorityRevision,
		Project: c.Project, Goal: c.Goal, Task: c.Task, Revision: task.Graph.Revision, ScopeRevision: scope.Revision, ControlRevision: control.Revision, Sources: sources}, nil
}

func executionWakeSources(ctx context.Context, tx *sql.Tx, c ExecutionWakeCommand, g ExecutionGraph) ([]ExecutionWakeSource, error) {
	rows, err := tx.QueryContext(ctx, `SELECT r.id,r.result_digest FROM flow_runs r
 JOIN flow_nodes n ON n.project=r.project AND n.graph_id=r.graph_id AND n.id=r.node_id
 WHERE r.project=? AND r.graph_id=? AND n.graph_revision=? AND n.state='parked' AND r.state='suspended'
 AND r.id=(SELECT x.id FROM flow_runs x WHERE x.project=r.project AND x.graph_id=r.graph_id AND x.node_id=r.node_id ORDER BY x.graph_revision DESC,x.ordinal DESC LIMIT 1)
 ORDER BY r.id`, c.Project, g.Revision.ID, g.Revision.Revision)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ExecutionWakeSource
	for rows.Next() {
		var source ExecutionWakeSource
		var digest []byte
		if err = rows.Scan(&source.Run, &digest); err != nil {
			return nil, err
		}
		if len(digest) != len(source.ResultDigest) {
			return nil, ErrInvalidResult
		}
		copy(source.ResultDigest[:], digest)
		out = append(out, source)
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
