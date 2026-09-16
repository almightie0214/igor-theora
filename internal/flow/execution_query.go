package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// ExecutionEvent is an invalidation identity, not a command or an effect payload.
// Raw journal evidence may contain claim authority and is never projected here.
type ExecutionEvent struct {
	Sequence int64
	Entity   string
	Command  string
	Run      string
}

type RunHistory struct {
	Stage          string
	Run            string
	Task           TaskID
	Node           NodeID
	Graph          GraphID
	Revision       uint64
	Ordinal        int
	State          string
	SlotState      string
	Result         *RunResultObservation
	Stop           *PublicWorkStop `json:",omitempty"`
	StopDigest     [32]byte
	RemainingWork  string
	Checkpoint     *ExecutionEvidenceReference `json:",omitempty"`
	Inputs         []ExecutionEvidenceReference
	Artifacts      []ExecutionEvidenceReference
	Lineage        RunExecutionLineage
	LineageDigest  [32]byte
	BriefingDigest [32]byte
	Operations     []OperationProtection
	fixedInputs    []byte
}

// Public result facts only; claim authority and private checkpoints stay internal.
type RunResultObservation struct {
	Class, Outcome, EffectState, Reason, DecisionReason string
}

// ExecutionQuery couples the snapshot and event high-water in one owner read.
// Events are Project-wide invalidations; Runtime and Runs describe the chosen Goal.
// Revision is content identity, not a clock or admission authority.
type ExecutionQuery struct {
	ObservedAt time.Time
	Resources  []CallResourceObservation
	Runtime    RuntimeQuery
	Runs       []RunHistory
	Tasks      map[TaskID]TaskExecutionBriefing
	Scope      ExecutionScopeReceipt
	Policy     ExecutionPolicyReceipt
	Control    ExecutionControlReceipt
	Admission  map[TaskID][]DecisionReason
	Events     []ExecutionEvent
	HighWater  int64
	Next       int64
	More       bool
	Reset      bool
	Revision   [32]byte
}

func (r Root) QueryExecution(ctx context.Context, project ProjectKey, goal GoalID, after int64, limit int) (out ExecutionQuery, err error) {
	if after < 0 || limit < 1 || limit > 500 {
		return out, errors.New("invalid execution page bounds")
	}
	out.Runtime, err = r.queryRuntime(ctx, project, goal, func(tx *sql.Tx, runtime RuntimeQuery) error {
		var e error
		if out.Resources, e = executionCallResources(ctx, tx, project); e != nil {
			return e
		}
		if out.Runs, e = executionRuns(ctx, tx, project, goal); e != nil {
			return e
		}
		if out.Scope, e = loadExecutionScope(ctx, tx, project); e != nil && !errors.Is(e, ErrNotFound) {
			return e
		}
		if out.Policy, e = loadExecutionPolicy(ctx, tx, project, 0); e != nil && !errors.Is(e, ErrNotFound) {
			return e
		}
		if out.Control, e = loadExecutionControl(ctx, tx, project); e != nil && !errors.Is(e, ErrNotFound) {
			return e
		}
		if out.Admission, e = executionAdmission(ctx, tx, runtime); e != nil {
			return e
		}
		out.Tasks = executionTaskBriefings(runtime, out.Runs, out.Admission, out.Scope, out.Control)
		if e = hydrateExecutionRunBriefings(ctx, tx, project, out.Tasks, out.Runs); e != nil {
			return e
		}
		return executionEvents(ctx, tx, project, after, limit, &out)
	})
	if err != nil {
		return ExecutionQuery{}, err
	}
	// Elapsed time changes without a state transition. Derived ready/retry reasons
	// remain in the digest, but the sampling clock is not a snapshot revision.
	snapshot := out
	snapshot.Runtime.Observation.Now = 0
	snapshot.Events = nil
	snapshot.Next, snapshot.More, snapshot.Reset = 0, false, false
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return ExecutionQuery{}, err
	}
	out.Revision = sha256.Sum256(raw)
	out.ObservedAt = time.Now().UTC()
	return out, nil
}

func executionRuns(ctx context.Context, tx *sql.Tx, project ProjectKey, goal GoalID) ([]RunHistory, error) {
	rows, err := tx.QueryContext(ctx, `SELECT r.id,g.task_id,r.node_id,r.graph_id,r.graph_revision,r.ordinal,r.state,COALESCE(s.state,''),r.result,r.checkpoint,g.definition,r.fixed_inputs
 FROM flow_runs r JOIN flow_graphs g ON g.project=r.project AND g.id=r.graph_id AND g.revision=r.graph_revision
 LEFT JOIN flow_slots s ON s.project=r.project AND s.run_id=r.id
 WHERE r.project=? AND g.goal_id=? ORDER BY r.graph_id,r.graph_revision,r.node_id,r.ordinal`, project, goal)
	if err != nil {
		return nil, err
	}
	out := []RunHistory{}
	for rows.Next() {
		var item RunHistory
		var raw, checkpoint, definition []byte
		if err := rows.Scan(&item.Run, &item.Task, &item.Node, &item.Graph, &item.Revision, &item.Ordinal, &item.State, &item.SlotState, &raw, &checkpoint, &definition, &item.fixedInputs); err != nil {
			return nil, err
		}
		if item.Stage, err = historyStage(definition, item.Node); err != nil {
			return nil, err
		}
		if len(raw) > 0 {
			var result settledRunResult
			if err := json.Unmarshal(raw, &result); err != nil {
				return nil, err
			}
			item.Result = &RunResultObservation{result.Class, result.Outcome, result.EffectState, result.Reason, result.DecisionReason}
			item.Stop, item.RemainingWork = publicWorkStop(result.Stop), result.RemainingWork
			if result.Stop != nil {
				item.StopDigest = sha256.Sum256(canonicalJSON(result.Stop))
			}
			if len(result.Checkpoint) > 0 {
				checkpoint = result.Checkpoint
			}
		}
		if len(checkpoint) > 0 {
			digest := sha256.Sum256(checkpoint)
			item.Checkpoint = &ExecutionEvidenceReference{Owner: "flow", Kind: "checkpoint", Reference: "flow-run:" + item.Run + "/checkpoint", Digest: digest}
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	operations, err := queryGoalOperationProtections(ctx, tx, project, goal)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Operations = operations[out[i].Run]
	}
	return out, nil
}

func hydrateExecutionRunBriefings(ctx context.Context, tx *sql.Tx, project ProjectKey, tasks map[TaskID]TaskExecutionBriefing, runs []RunHistory) error {
	current := make(map[string]bool, len(tasks))
	for _, task := range tasks {
		for _, run := range task.CurrentRuns {
			current[run] = true
		}
	}
	if err := loadExecutionBriefingArtifacts(ctx, tx, project, current, runs); err != nil {
		return err
	}
	if err := loadExecutionBriefingLineage(ctx, tx, project, current, runs); err != nil {
		return err
	}
	for i := range runs {
		if !current[runs[i].Run] {
			continue
		}
		runs[i].LineageDigest = commandDigest("execution_lineage", runs[i].Lineage)
		runs[i].BriefingDigest = commandDigest("execution_briefing_evidence", struct {
			Inputs     []ExecutionEvidenceReference
			Artifacts  []ExecutionEvidenceReference
			Operations []OperationProtection
		}{runs[i].Inputs, runs[i].Artifacts, runs[i].Operations})
	}
	return nil
}

func historyStage(raw []byte, id NodeID) (string, error) {
	var graph ExecutionGraph
	if err := json.Unmarshal(raw, &graph); err != nil {
		return "", err
	}
	if binding, ok := developmentBinding(graph, id); ok {
		return string(binding.Stage), nil
	}
	for _, node := range graph.Nodes {
		if node.ID == id {
			return string(node.Key), nil
		}
	}
	return "", nil
}

func executionEvents(ctx context.Context, tx *sql.Tx, project ProjectKey, after int64, limit int, out *ExecutionQuery) error {
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(sequence),0) FROM flow_events WHERE project=?", project).Scan(&out.HighWater); err != nil {
		return err
	}
	if after > out.HighWater {
		after, out.Reset = 0, true
	}
	rows, err := tx.QueryContext(ctx, `SELECT sequence,entity_id,COALESCE(command_id,''),COALESCE(run_id,'') FROM flow_events WHERE project=? AND sequence>? AND sequence<=? ORDER BY sequence LIMIT ?`, project, after, out.HighWater, limit+1)
	if err != nil {
		return err
	}
	defer rows.Close()
	out.Events, out.Next = []ExecutionEvent{}, after
	for rows.Next() {
		var item ExecutionEvent
		if err := rows.Scan(&item.Sequence, &item.Entity, &item.Command, &item.Run); err != nil {
			return err
		}
		if len(out.Events) == limit {
			out.More = true
			break
		}
		out.Events = append(out.Events, item)
		out.Next = item.Sequence
	}
	return rows.Err()
}
