package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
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
	Stage      string
	Run        string
	Task       TaskID
	Node       NodeID
	Graph      GraphID
	Revision   uint64
	Ordinal    int
	State      string
	SlotState  string
	Result     *RunResultObservation
	Operations []OperationProtection
}

// Public result facts only; claim authority and private checkpoints stay internal.
type RunResultObservation struct {
	Class, Outcome, EffectState, Reason, DecisionReason string
}

// ExecutionQuery couples the snapshot and event high-water in one owner read.
// Events are Project-wide invalidations; Runtime and Runs describe the chosen Goal.
// Revision is content identity, not a clock or admission authority.
type ExecutionQuery struct {
	Resources []CallResourceObservation
	Runtime   RuntimeQuery
	Runs      []RunHistory
	Scope     ExecutionScopeReceipt
	Policy    ExecutionPolicyReceipt
	Control   ExecutionControlReceipt
	Admission map[TaskID][]DecisionReason
	Events    []ExecutionEvent
	HighWater int64
	Next      int64
	More      bool
	Reset     bool
	Revision  [32]byte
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
	return out, nil
}

func executionRuns(ctx context.Context, tx *sql.Tx, project ProjectKey, goal GoalID) ([]RunHistory, error) {
	rows, err := tx.QueryContext(ctx, `SELECT r.id,g.task_id,r.node_id,r.graph_id,r.graph_revision,r.ordinal,r.state,COALESCE(s.state,''),r.result,g.definition
 FROM flow_runs r JOIN flow_graphs g ON g.project=r.project AND g.id=r.graph_id AND g.revision=r.graph_revision
 LEFT JOIN flow_slots s ON s.project=r.project AND s.run_id=r.id
 WHERE r.project=? AND g.goal_id=? ORDER BY r.graph_id,r.graph_revision,r.node_id,r.ordinal`, project, goal)
	if err != nil {
		return nil, err
	}
	out := []RunHistory{}
	for rows.Next() {
		var item RunHistory
		var raw, definition []byte
		if err := rows.Scan(&item.Run, &item.Task, &item.Node, &item.Graph, &item.Revision, &item.Ordinal, &item.State, &item.SlotState, &raw, &definition); err != nil {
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
