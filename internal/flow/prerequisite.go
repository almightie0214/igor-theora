package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
)

var ErrPrerequisite = errors.New("prerequisite_recovery_rejected")

// MissingPrerequisite is a worker report, never a graph edit or authority grant.
type MissingPrerequisite struct {
	Summary         string
	Reason          string
	Resume          string
	WorkspaceDigest [32]byte
}

// PrerequisiteSource is checkpoint one: the actual suspended Run and its settled
// effects. The original immutable claim, workspace and accounting stay owned by
// their existing lifecycle owners.
type PrerequisiteSource struct {
	Project     ProjectKey
	Goal        GoalID
	Task        TaskID
	WorkUnit    WorkID
	After       WorkID
	Run         string
	WorkflowRun string
	Intent      [32]byte
	Report      MissingPrerequisite
	Checkpoint  []byte
}

// PrerequisiteDesign is one missing implementation job within the delegated
// Task. Ports name existing contracts; this is not a general graph language.
type PrerequisiteDesign struct {
	Source              string
	ExpectedWorkflowRun string
	After               WorkID
	Before              WorkID
	Reason              string
	Work                string
	Result              string
	Role                string
	Input               string
	Output              string
}

type PrerequisiteReceipt struct {
	Source      string
	WorkUnit    WorkID
	WorkflowRun string
}

type PrerequisiteQuery struct {
	Source  PrerequisiteSource
	Applied *PrerequisiteReceipt
}

type PrerequisiteContinuation struct {
	SourceRun string
	Command   string
	WorkUnit  WorkID
	Input     string
}

const prerequisiteSchema = `CREATE TABLE IF NOT EXISTS flow_prerequisites (
 project TEXT NOT NULL, source TEXT NOT NULL, evidence BLOB NOT NULL,
 analysis BLOB, applied BLOB, released INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(project,source));`

func persistPrerequisiteBlock(ctx context.Context, tx *sql.Tx, q ExecutionRequest, c SettleCommand) error {
	if c.Prerequisite == nil {
		return nil
	}
	if err := validatePrerequisiteResult(c); err != nil {
		return ErrPrerequisite
	}
	b, g, s, err := loadDevelopmentSnapshot(ctx, tx, q)
	if err != nil {
		return err
	}
	binding, ok := developmentBinding(g, q.WorkUnit)
	if !ok || binding.Stage != DevelopmentImplement || binding.Retired {
		return ErrPrerequisite
	}
	if err = prerequisiteSourceEffects(ctx, tx, q, g, s); err != nil {
		return err
	}
	after, err := prerequisitePredecessor(g, q.WorkUnit)
	if err != nil {
		return err
	}
	source := PrerequisiteSource{Project: q.Project, Goal: q.Goal, Task: q.Task, WorkUnit: q.WorkUnit, After: after, Run: q.RunID, WorkflowRun: g.WorkflowRun, Intent: TaskIntentDigest(b, lineageTask(b, q.Task)), Report: *c.Prerequisite, Checkpoint: c.Checkpoint}
	_, err = tx.ExecContext(ctx, `INSERT INTO flow_prerequisites(project,source,evidence) VALUES(?,?,?)`, q.Project, q.RunID, canonicalJSON(source))
	return err
}

// The worker knows its fixed Artifact/producer Run, not the owner graph's WorkUnit
// topology. Resolve A from Flow's canonical single-bound specification input.
func prerequisitePredecessor(g WorkflowSpecification, node WorkID) (WorkID, error) {
	for _, edge := range g.Requirements {
		if edge.To == node && edge.Kind == Consumes && edge.Input == "specification" {
			return edge.From, nil
		}
	}
	return "", ErrPrerequisite
}

func prerequisitePolicy(ctx context.Context, tx *sql.Tx, b GoalBundle, g WorkflowSpecification, q ExecutionRequest) error {
	if g.Development == nil || g.Development.ConflictRepair == nil || !g.Development.ConflictRepair.PrerequisiteRecovery || g.Development.ConflictAnalysis == nil {
		return ErrPrerequisite
	}
	if g.Development.ConflictRepair.ScopeReference != fmtIntent(b, q.Task) {
		return ErrPrerequisite
	}
	scope, err := loadExecutionScope(ctx, tx, q.Project)
	if err != nil {
		return err
	}
	if !slices.Contains(scope.Members, ScopeTaskRef{Goal: q.Goal, Task: q.Task}) {
		return ErrPrerequisite
	}
	return nil
}

func fmtIntent(b GoalBundle, task TaskID) string {
	return fmt.Sprintf("%x", TaskIntentDigest(b, lineageTask(b, task)))
}

func (r Root) QueryPrerequisites(ctx context.Context, project ProjectKey) (out []PrerequisiteQuery, err error) {
	if r.store == nil {
		return nil, ErrRuntimeUnavailable
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		rows, e := tx.QueryContext(ctx, `SELECT source FROM flow_prerequisites WHERE project=? ORDER BY source`, project)
		if e != nil {
			return e
		}
		defer rows.Close()
		var sources []string
		for rows.Next() {
			var source string
			if e = rows.Scan(&source); e != nil {
				return e
			}
			sources = append(sources, source)
		}
		if e = rows.Err(); e != nil {
			return e
		}
		for _, source := range sources {
			item, e := readPrerequisite(ctx, tx, project, source)
			if e != nil {
				return e
			}
			out = append(out, item)
		}
		return nil
	})
	return
}

func prerequisiteSourceEffects(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g WorkflowSpecification, s DevelopmentExpansionSnapshot) error {
	found := false
	for _, n := range s.Units {
		if n.ID != q.WorkUnit {
			continue
		}
		found = n.RunID == q.RunID && n.State == WorkParked && n.EffectState == "settled"
	}
	if !found {
		return ErrPrerequisite
	}
	if err := prerequisiteDescendantEffects(ctx, tx, q, g); err != nil {
		return err
	}
	var count int
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_claims WHERE project=? AND run_id=?`, q.Project, q.RunID).Scan(&count)
	if err != nil {
		return err
	}
	if count != 0 {
		return ErrPrerequisite
	}
	return nil
}

func validatePrerequisiteResult(c SettleCommand) error {
	if c.Prerequisite == nil {
		return nil
	}
	if c.Class != "parked" || c.Reason != "missing_prerequisite" || c.EffectState != "settled" || len(c.Checkpoint) == 0 {
		return ErrPrerequisite
	}
	if c.Prerequisite.Summary == "" || c.Prerequisite.Reason == "" || c.Prerequisite.Resume == "" || c.Prerequisite.WorkspaceDigest == ([32]byte{}) {
		return ErrPrerequisite
	}
	return validateUTF8Value(reflect.ValueOf(c.Prerequisite), "prerequisite")
}

// Only the changed dependency closure is fenced. Independent branches retain
// their execution and reservations; no Run/result is rewritten for quiescence.
func prerequisiteDescendantEffects(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g WorkflowSpecification) error {
	seen := map[WorkID]bool{q.WorkUnit: true}
	pending := []WorkID{q.WorkUnit}
	for len(pending) > 0 {
		id := pending[0]
		pending = pending[1:]
		for _, e := range g.Requirements {
			if e.From == id && !seen[e.To] {
				seen[e.To] = true
				pending = append(pending, e.To)
			}
		}
	}
	for id := range seen {
		if id == q.WorkUnit {
			continue
		}
		var state WorkState
		if err := tx.QueryRowContext(ctx, `SELECT state FROM flow_work_records WHERE project=? AND workflow_id=?  AND id=?`, q.Project, g.WorkflowRun, id).Scan(&state); err != nil {
			return err
		}
		if state != WorkPending && state != WorkParked {
			return ErrPrerequisite
		}
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_execution_records r JOIN flow_claims s ON s.project=r.project AND s.run_id=r.id WHERE r.project=? AND r.workflow_id=? AND r.work_unit=?`, q.Project, g.WorkflowRun, id).Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			return ErrPrerequisite
		}
	}
	return nil
}

func readPrerequisite(ctx context.Context, tx *sql.Tx, project ProjectKey, source string) (out PrerequisiteQuery, err error) {
	var raw, applied []byte
	err = tx.QueryRowContext(ctx, `SELECT evidence,applied FROM flow_prerequisites WHERE project=? AND source=?`, project, source).Scan(&raw, &applied)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrNotFound
	}
	if err != nil {
		return out, err
	}
	if err = json.Unmarshal(raw, &out.Source); err != nil {
		return out, err
	}
	if out.Source.Project != project || out.Source.Run != source {
		return out, ErrPrerequisite
	}
	if len(applied) > 0 {
		out.Applied = &PrerequisiteReceipt{}
		err = json.Unmarshal(applied, out.Applied)
	}
	return out, err
}
