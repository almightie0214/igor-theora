package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
	"unicode/utf8"
)

// RuntimeQuery is an owned observation, not admission authority. Frontier contains
// derived decisions; Goal and Tasks are the persisted lifecycle projections.
// Capacity counts cover the shared runtime, not just the requested project.
type RuntimeQuery struct {
	// RetryAfter is the earliest pending owner's monotonic retry deadline.
	// NodeSnapshot.RetryNotBefore is a readiness sentinel, not a sleep duration.
	RetryAfter  time.Duration
	Snapshot    DecisionSnapshot
	Observation DecisionObservation
	Frontier    FrontierDecision
	Goal        GoalState
	Tasks       map[TaskID]TaskState
	Nodes       map[NodeID]NodeRuntimeEvidence
}

type NodeRuntimeEvidence struct {
	Reasons    []DecisionReason
	RetryCount int
	RetryDelay time.Duration
	RetryAfter time.Duration
	LatestRun  string
	RunState   string
	SlotState  string
}

// QueryRuntime reads the current Goal revision in one transaction. It never
// creates a receipt, recovers a lease or changes durable state. Retry observation
// shares Claim's monotonic epoch anchor; repeated queries cannot restart a wait.
// Initialize must have established the runtime capacity and epoch first.
func (r Root) QueryRuntime(ctx context.Context, project ProjectKey, goal GoalID) (RuntimeQuery, error) {
	return r.queryRuntime(ctx, project, goal, nil)
}

func (r Root) queryRuntime(ctx context.Context, project ProjectKey, goal GoalID, read func(*sql.Tx, RuntimeQuery) error) (out RuntimeQuery, err error) {
	if blank(project) || blank(goal) || !utf8.ValidString(string(project)) || !utf8.ValidString(string(goal)) {
		return out, invalid(InvalidScope, "query", "project and goal require UTF-8 identity")
	}
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	s := r.store
	s.admission.Lock()
	defer s.admission.Unlock()
	s.writer.Lock()
	defer s.writer.Unlock()
	if s.closed || s.runtime.epoch == 0 {
		return out, ErrRuntimeUnavailable
	}
	conn, err := s.connection(ctx)
	if err != nil {
		return out, err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer func() {
		e := tx.Rollback()
		if !errors.Is(e, sql.ErrTxDone) {
			err = errors.Join(err, e)
		}
	}()
	out.Snapshot, out.Observation, err = loadClaimSnapshot(ctx, tx, ClaimCommand{Project: project, Goal: goal}, s.runtime.policy.Capacity)
	if err != nil {
		return RuntimeQuery{}, err
	}
	if err = loadRuntimeEvidence(ctx, tx, &out); err != nil {
		return RuntimeQuery{}, err
	}
	s.runtime.observeRetries(&out.Snapshot)
	out.RetryAfter = s.runtime.nextRetryDelay(out.Snapshot)
	s.runtime.observeNodeRetryAfter(&out)
	out.Frontier, err = DecideFrontier(project, goal, out.Snapshot, out.Observation)
	if err != nil {
		return RuntimeQuery{}, err
	}
	if read != nil {
		if err = read(tx, out); err != nil {
			return RuntimeQuery{}, err
		}
	}
	return out, nil
}

func loadRuntimeEvidence(ctx context.Context, tx *sql.Tx, out *RuntimeQuery) error {
	b := out.Snapshot.Bundle
	if err := tx.QueryRowContext(ctx, "SELECT state FROM flow_goals WHERE project=? AND id=?", b.Project, b.ID).Scan(&out.Goal); err != nil {
		return err
	}
	out.Tasks = make(map[TaskID]TaskState)
	out.Nodes = make(map[NodeID]NodeRuntimeEvidence)
	for _, task := range b.Tasks {
		var state TaskState
		if err := tx.QueryRowContext(ctx, "SELECT state FROM flow_tasks WHERE project=? AND id=?", b.Project, task.ID).Scan(&state); err != nil {
			return err
		}
		out.Tasks[task.ID] = state
		for _, node := range task.Graph.Nodes {
			var e NodeRuntimeEvidence
			var reason []byte
			if err := tx.QueryRowContext(ctx, `SELECT reason,retry_count,retry_delay_ns FROM flow_nodes WHERE project=? AND graph_id=? AND graph_revision=? AND id=?`, b.Project, task.Graph.Revision.ID, task.Graph.Revision.Revision, node.ID).Scan(&reason, &e.RetryCount, &e.RetryDelay); err != nil {
				return err
			}
			if err := json.Unmarshal(reason, &e.Reasons); err != nil {
				return err
			}
			e.LatestRun = out.Snapshot.Nodes[node.ID].retryRun
			if e.LatestRun != "" {
				if err := tx.QueryRowContext(ctx, `SELECT r.state,COALESCE(s.state,'') FROM flow_runs r LEFT JOIN flow_slots s ON s.project=r.project AND s.run_id=r.id WHERE r.project=? AND r.id=?`, b.Project, e.LatestRun).Scan(&e.RunState, &e.SlotState); err != nil {
					return err
				}
			}
			out.Nodes[node.ID] = e
		}
	}
	return nil
}
