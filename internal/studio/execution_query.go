package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
)

var errExecutionBudgetSuperseded = errors.New("execution budget belongs to a recovery successor")

// ExecutionRun exposes immutable history identity without claim tokens, private
// context, credentials or host filesystem paths from the admission manifest.
type ExecutionRun struct {
	ID                 AgentRunID
	Execution          string
	Goal               string
	Task               string
	WorkUnit           string
	Lane               LaneRef
	ManifestDigest     [32]byte
	CrewDigest         [32]byte
	Profile            string
	ApprovalID         string
	Diagnostics        []RunDispatchObservation
	PreparationReasons []string
	SelectionFailures  []RunSelectionObservation
	Loop               *ExecutionLoopObservation   `json:",omitempty"`
	Budget             *ExecutionBudgetObservation `json:",omitempty"`
	Source             *ExecutionEvidenceReference `json:",omitempty"`
	Workspace          ExecutionWorkspaceObservation
	workspace          string
	scopeDigest        [32]byte
}

type ExecutionQuery struct {
	ObservedAt time.Time
	Runs       []ExecutionRun
	Events     []ExecutionEvidence
	HighWater  int64
	Next       int64
	More       bool
	Reset      bool
	Revision   [32]byte
}

// QueryExecution reads Project-scoped history and evidence in a single snapshot.
// It does not admit, invoke, reconcile, refresh credentials or settle any Run.
func (s *Store) QueryExecution(ctx context.Context, project string, after int64, limit int) (out ExecutionQuery, err error) {
	return s.queryExecution(ctx, project, nil, after, limit)
}

// QueryExecutionRuns limits Run detail reads to owner-selected WorkExecution IDs while
// retaining the Project event cursor used to invalidate the view.
func (s *Store) QueryExecutionRuns(ctx context.Context, project string, executions []string, after int64, limit int) (out ExecutionQuery, err error) {
	wanted := make(map[string]bool, len(executions))
	for _, run := range executions {
		if !validKey(run) {
			return out, errors.New("invalid execution run scope")
		}
		wanted[run] = true
	}
	return s.queryExecution(ctx, project, wanted, after, limit)
}

// QueryExecutionRunOwners reads only the manifest, loop and cumulative budget
// facts needed by recovery polling. It omits the Project event page.
func (s *Store) QueryExecutionRunOwners(ctx context.Context, project string, executions []string) (out []ExecutionRun, err error) {
	if !validKey(project) || len(executions) == 0 {
		return nil, errors.New("invalid execution run scope")
	}
	wanted := make(map[string]bool, len(executions))
	for _, run := range executions {
		if !validKey(run) {
			return nil, errors.New("invalid execution run scope")
		}
		wanted[run] = true
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var queryErr error
		out, queryErr = executionHistory(ctx, tx, project, wanted)
		if queryErr != nil {
			return queryErr
		}
		for i := range out {
			if out[i].Loop, queryErr = executionLoopObservation(ctx, tx, out[i].ID); queryErr != nil {
				return queryErr
			}
			if out[i].Loop != nil {
				budget, budgetErr := executionRunBudget(ctx, tx, out[i].ID)
				if errors.Is(budgetErr, errExecutionBudgetSuperseded) {
					continue
				}
				if budgetErr != nil {
					return budgetErr
				}
				out[i].Budget = publicExecutionBudget(budget)
			}
		}
		return nil
	})
	observed := time.Now().UTC()
	for i := range out {
		out[i].Workspace = executionWorkspaceIdentity(out[i], observed)
	}
	return out, err
}

func (s *Store) queryExecution(ctx context.Context, project string, wanted map[string]bool, after int64, limit int) (out ExecutionQuery, err error) {
	if !validKey(project) || after < 0 || limit < 1 || limit > MaxQueryEntries {
		return out, errors.New("invalid execution query")
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var e error
		if out.Runs, e = executionHistory(ctx, tx, project, wanted); e != nil {
			return e
		}
		for i := range out.Runs {
			if out.Runs[i].Diagnostics, e = executionDispatchObservations(ctx, tx, out.Runs[i].ID); e != nil {
				return e
			}
			if out.Runs[i].SelectionFailures, e = executionSelectionObservations(ctx, tx, out.Runs[i].ID); e != nil {
				return e
			}
			if out.Runs[i].Loop, e = executionLoopObservation(ctx, tx, out.Runs[i].ID); e != nil {
				return e
			}
			if out.Runs[i].Loop != nil {
				var budget BudgetSummary
				if budget, e = executionRunBudget(ctx, tx, out.Runs[i].ID); errors.Is(e, errExecutionBudgetSuperseded) {
					e = nil
					continue
				} else if e != nil {
					return e
				}
				out.Runs[i].Budget = publicExecutionBudget(budget)
			}
		}
		return executionEvents(ctx, tx, project, after, limit, &out)
	})
	if err != nil {
		return ExecutionQuery{}, err
	}
	out.ObservedAt = time.Now().UTC()
	for i := range out.Runs {
		out.Runs[i].Workspace = executionWorkspaceIdentity(out.Runs[i], out.ObservedAt)
	}
	if err := RefreshExecutionRevision(&out); err != nil {
		return ExecutionQuery{}, err
	}
	return out, nil
}

// The current head exposes live accounting; a predecessor retains the budget
// sealed in its terminal result instead of borrowing its successor's usage.
func executionRunBudget(ctx context.Context, tx *sql.Tx, run AgentRunID) (BudgetSummary, error) {
	head, current, err := loadCallBudget(ctx, tx, run)
	if err != nil || head == run {
		return current, err
	}
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT result FROM studio_loops WHERE run_id=? AND state='terminal'`, run).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			superseded, recoveryErr := executionBudgetSuperseded(ctx, tx, run, head, current.Identity)
			if recoveryErr != nil {
				return BudgetSummary{}, recoveryErr
			}
			if superseded {
				return BudgetSummary{}, errExecutionBudgetSuperseded
			}
		}
		return BudgetSummary{}, err
	}
	var result LoopResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return BudgetSummary{}, err
	}
	if result.Run != run || result.Outcome == "" || result.Budget == nil || result.Budget.Identity != current.Identity {
		return BudgetSummary{}, ErrConflict
	}
	return *result.Budget, nil
}

func executionBudgetSuperseded(ctx context.Context, tx *sql.Tx, run, head AgentRunID, identity string) (bool, error) {
	var state string
	var result []byte
	if err := tx.QueryRowContext(ctx, `SELECT state,result FROM studio_loops WHERE run_id=?`, run).Scan(&state, &result); err != nil {
		return false, err
	}
	if state != "waiting" || len(result) != 0 {
		return false, nil
	}
	var project string
	if err := tx.QueryRowContext(ctx, `SELECT project FROM studio_runs WHERE run_id=?`, run).Scan(&project); err != nil {
		return false, err
	}
	// ponytail: linear ancestry walk; add a materialized ancestor index only if
	// recovery history makes status-query latency measurable.
	seen := make(map[AgentRunID]bool)
	for current := head; current != ""; {
		if current == run {
			return true, nil
		}
		if seen[current] {
			return false, ErrConflict
		}
		seen[current] = true
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT r.admission FROM studio_runs r JOIN studio_loops l ON l.run_id=r.run_id WHERE r.project=? AND r.run_id=?`, project, current).Scan(&raw); err != nil {
			return false, err
		}
		previous, err := executionBudgetPredecessor(raw, run, identity)
		if err != nil {
			return false, err
		}
		current = previous
	}
	return false, nil
}

func executionBudgetPredecessor(raw []byte, target AgentRunID, identity string) (AgentRunID, error) {
	var admission AdmissionSnapshot
	if json.Unmarshal(raw, &admission) != nil || admission.Origin.WorkExecution == nil || budgetIdentity(admission) != identity {
		return "", ErrConflict
	}
	previous := admission.Budget.PreviousRun
	if previous != target {
		return previous, nil
	}
	binding, recovery := admission.Origin.WorkExecution.FreshRecovery, admission.Recovery
	if binding == nil || recovery == nil || recovery.PreviousRun != target || recovery.BindingDigest != recoveryBindingDigest(*binding) {
		return "", ErrConflict
	}
	return previous, nil
}

// RefreshExecutionRevision binds the public revision to the final owner view,
// including live workspace observations added by trusted composition.
func RefreshExecutionRevision(out *ExecutionQuery) error {
	snapshotRuns := append([]ExecutionRun(nil), out.Runs...)
	for i := range snapshotRuns {
		snapshotRuns[i].Workspace.ObservedAt = time.Time{}
	}
	raw, err := json.Marshal(struct {
		Runs      []ExecutionRun
		HighWater int64
	}{snapshotRuns, out.HighWater})
	if err != nil {
		return err
	}
	out.Revision = sha256.Sum256(raw)
	return nil
}

func executionHistory(ctx context.Context, tx *sql.Tx, project string, wanted map[string]bool) ([]ExecutionRun, error) {
	query := `SELECT r.run_id,r.work_execution,r.admission,v.evidence FROM studio_runs r LEFT JOIN studio_context_heads h ON h.run_id=r.run_id LEFT JOIN studio_context_views v ON v.run_id=h.run_id AND v.view_id=h.view_id WHERE r.project=?`
	args := []any{project}
	if wanted != nil {
		ids := slices.Sorted(maps.Keys(wanted))
		if len(ids) == 0 {
			return []ExecutionRun{}, nil
		}
		query += ` AND r.work_execution IN (` + strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",") + `)`
		for _, id := range ids {
			args = append(args, id)
		}
	}
	query += ` ORDER BY r.run_id`
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ExecutionRun{}
	for rows.Next() {
		var item ExecutionRun
		var raw, contextRaw []byte
		if err := rows.Scan(&item.ID, &item.Execution, &raw, &contextRaw); err != nil {
			return nil, err
		}
		var admission AdmissionSnapshot
		if err := json.Unmarshal(raw, &admission); err != nil {
			return nil, err
		}
		if admission.Origin.WorkExecution == nil || admission.Lane.Room.Project != project {
			return nil, ErrConflict
		}
		origin := admission.Origin.WorkExecution
		if wanted != nil && !wanted[item.Execution] {
			continue
		}
		item.Goal, item.Task, item.WorkUnit = string(origin.Goal), string(origin.Task), string(origin.WorkUnit)
		item.Lane, item.CrewDigest = admission.Lane, admission.CrewDigest
		item.ManifestDigest = sha256.Sum256(raw)
		item.Profile, item.ApprovalID = admission.Execution.Profile, admission.Execution.ApprovalID
		item.workspace, item.scopeDigest = admission.Execution.Workspace, admission.Execution.ScopeDigest
		if len(contextRaw) > 0 {
			var view struct{ PreparationReasons []string }
			if err := json.Unmarshal(contextRaw, &view); err != nil {
				return nil, err
			}
			item.PreparationReasons = view.PreparationReasons
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func executionEvents(ctx context.Context, tx *sql.Tx, project string, after int64, limit int, out *ExecutionQuery) error {
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(e.sequence),0) FROM studio_run_evidence e JOIN studio_runs r ON r.run_id=e.run_id WHERE r.project=? AND e.kind<>'public_observation'`, project).Scan(&out.HighWater); err != nil {
		return err
	}
	if after > out.HighWater {
		after, out.Reset = 0, true
	}
	rows, err := tx.QueryContext(ctx, `SELECT e.sequence,e.run_id,e.command,e.kind,e.invocation,e.reference,e.digest,COALESCE(t.recorded_at,'') FROM studio_run_evidence e JOIN studio_runs r ON r.run_id=e.run_id LEFT JOIN studio_run_log_times t ON t.sequence=e.sequence WHERE r.project=? AND e.sequence>? AND e.sequence<=? AND e.kind<>'public_observation' ORDER BY e.sequence LIMIT ?`, project, after, out.HighWater, limit+1)
	if err != nil {
		return err
	}
	defer rows.Close()
	out.Events, out.Next = []ExecutionEvidence{}, after
	for rows.Next() {
		var item ExecutionEvidence
		var digest []byte
		if err := rows.Scan(&item.Sequence, &item.Run, &item.Command, &item.Kind, &item.Invocation, &item.Reference, &digest, &item.RecordedAt); err != nil {
			return err
		}
		if len(digest) != 32 {
			return errors.New("invalid stored evidence digest")
		}
		if len(out.Events) == limit {
			out.More = true
			break
		}
		copy(item.Digest[:], digest)
		out.Events = append(out.Events, item)
		out.Next = item.Sequence
	}
	return rows.Err()
}
