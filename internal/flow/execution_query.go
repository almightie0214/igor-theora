package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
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
	Stage            string
	Run              string
	Task             TaskID
	Node             NodeID
	Graph            GraphID
	Revision         uint64
	Ordinal          int
	Round            uint32
	AttemptReference string
	AttemptState     string
	State            string
	SlotState        string
	Result           *RunResultObservation
	Stop             *PublicWorkStop `json:",omitempty"`
	StopDigest       [32]byte
	RemainingWork    string
	Checkpoint       *ExecutionEvidenceReference `json:",omitempty"`
	Inputs           []ExecutionEvidenceReference
	Artifacts        []ExecutionEvidenceReference
	Lineage          RunExecutionLineage
	LineageDigest    [32]byte
	BriefingDigest   [32]byte
	Operations       []OperationProtection
	fixedInputs      []byte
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
		if out.Runs, e = executionRuns(ctx, tx, project, goal, runtime); e != nil {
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

func executionRuns(ctx context.Context, tx *sql.Tx, project ProjectKey, goal GoalID, runtime RuntimeQuery) ([]RunHistory, error) {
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
	if err := projectWorkflowAttempts(ctx, tx, project, goal, runtime, out); err != nil {
		return nil, err
	}
	return out, nil
}

type workflowAttemptReservation struct {
	identity string
	reserved bool
}

func projectWorkflowAttempts(ctx context.Context, tx *sql.Tx, project ProjectKey, goal GoalID, runtime RuntimeQuery, runs []RunHistory) error {
	reservations, active, err := workflowAttemptReservations(ctx, tx, project, goal)
	if err != nil {
		return err
	}
	return projectRunWorkflowAttempts(project, runtime, runs, reservations, active)
}

func workflowAttemptReservations(ctx context.Context, tx *sql.Tx, project ProjectKey, goal GoalID) (map[string]workflowAttemptReservation, map[TaskID]bool, error) {
	reservations := make(map[string]workflowAttemptReservation)
	active := make(map[TaskID]bool)
	rows, err := tx.QueryContext(ctx, `SELECT identity,task_id,graph_id,prepare_node,reserved FROM flow_integration_queue WHERE project=? AND goal_id=?`, project, goal)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var identity string
		var task TaskID
		var graph GraphID
		var prepare NodeID
		var reserved bool
		if err := rows.Scan(&identity, &task, &graph, &prepare, &reserved); err != nil {
			rows.Close()
			return nil, nil, err
		}
		reservations[string(task)+"\x00"+string(graph)+"\x00"+string(prepare)] = workflowAttemptReservation{identity: identity, reserved: reserved}
		active[task] = active[task] || reserved
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, nil, err
	}
	return reservations, active, nil
}

func projectRunWorkflowAttempts(project ProjectKey, runtime RuntimeQuery, runs []RunHistory, reservations map[string]workflowAttemptReservation, active map[TaskID]bool) error {
	graphs := make(map[TaskID]ExecutionGraph, len(runtime.Snapshot.Bundle.Tasks))
	incoming := make(map[TaskID]map[NodeID][]NodeID, len(runtime.Snapshot.Bundle.Tasks))
	retired := make(map[TaskID]map[NodeID]bool, len(runtime.Snapshot.Bundle.Tasks))
	prepares := make(map[TaskID]map[NodeID]DevelopmentNodeBinding, len(runtime.Snapshot.Bundle.Tasks))
	for _, task := range runtime.Snapshot.Bundle.Tasks {
		graph, history := executionAttemptGraph(task.Graph)
		graphs[task.ID], incoming[task.ID], retired[task.ID] = graph, integrationIncoming(graph), history
		prepares[task.ID] = make(map[NodeID]DevelopmentNodeBinding)
	}
	for i := range runs {
		graph, ok := graphs[runs[i].Task]
		if !ok {
			continue
		}
		binding, ok := developmentBinding(graph, runs[i].Node)
		if !ok {
			continue
		}
		runs[i].Round = binding.Round
		if integrationStage(binding.Stage) {
			prepare, cached := prepares[runs[i].Task][runs[i].Node]
			if !cached {
				prepare, ok = integrationAttemptPrepare(graph, incoming[runs[i].Task], binding)
				if ok {
					prepare.Retired = retired[runs[i].Task][prepare.ID]
					prepares[runs[i].Task][runs[i].Node] = prepare
				}
			}
			if prepare.ID != "" {
				reservation := reservations[string(runs[i].Task)+"\x00"+string(graph.Revision.ID)+"\x00"+string(prepare.ID)]
				digest := commandDigest("public_workflow_attempt", []string{string(project), string(runs[i].Task), string(graph.Revision.ID), string(prepare.ID), reservation.identity})
				runs[i].AttemptReference = fmt.Sprintf("workflow-attempt:%x", digest[:12])
				runs[i].AttemptState = "historical"
				if !prepare.Retired && (reservation.reserved || !active[runs[i].Task]) {
					runs[i].AttemptState = "current"
				}
			}
		}
		projectOperationAttempts(runs[i].Operations, runs[i])
	}
	return nil
}

func projectOperationAttempts(operations []OperationProtection, run RunHistory) {
	for i := range operations {
		operations[i].Run, operations[i].Round, operations[i].Ordinal = run.Run, run.Round, run.Ordinal
		operations[i].AttemptReference, operations[i].AttemptState = run.AttemptReference, run.AttemptState
	}
}

func executionAttemptGraph(graph ExecutionGraph) (ExecutionGraph, map[NodeID]bool) {
	history := make(map[NodeID]bool)
	if graph.Development == nil {
		return graph, history
	}
	copyGraph := graph
	development := *graph.Development
	development.Nodes = append([]DevelopmentNodeBinding(nil), graph.Development.Nodes...)
	for i := range development.Nodes {
		history[development.Nodes[i].ID] = development.Nodes[i].Retired
		development.Nodes[i].Retired = false
	}
	copyGraph.Development = &development
	return copyGraph, history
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
