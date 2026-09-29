package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
)

func completionLineageFromSnapshot(ctx context.Context, tx *sql.Tx, snapshot scopePreviewSnapshot, ref ScopeTaskRef) (TaskCompletionLineage, error) {
	for _, goal := range snapshot.Goals {
		if goal.Snapshot.Bundle.ID == ref.Goal {
			b := goal.Snapshot.Bundle
			task := lineageTask(b, ref.Task)
			out := TaskCompletionLineage{Project: b.Project, Ref: ref, Graph: task.Graph.Revision, IntentDigest: TaskIntentDigest(b, task)}
			source, err := currentCompletionSource(ctx, tx, b, ref.Task)
			if err == nil {
				out.Runs = []TaskCompletionRun{source}
			} else if !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrTaskCompletionStageUnsupported) && !errors.Is(err, ErrInvalidResult) {
				return out, err
			}
			return out, nil
		}
	}
	return TaskCompletionLineage{}, ErrNotFound
}

func loadTaskCompletionLineage(ctx context.Context, tx *sql.Tx, bundle GoalBundle, task TaskID) (TaskCompletionLineage, error) {
	out := TaskCompletionLineage{Project: bundle.Project, Ref: ScopeTaskRef{Goal: bundle.ID, Task: task}}
	for _, candidate := range bundle.Tasks {
		if candidate.ID == task {
			out.Graph, out.IntentDigest = candidate.Graph.Revision, TaskIntentDigest(bundle, candidate)
		}
	}
	if out.Graph.ID == "" {
		return out, ErrNotFound
	}
	rows, err := tx.QueryContext(ctx, `SELECT r.id,r.node_id,r.graph_id,r.graph_revision,r.state,r.result_digest,r.result,g.definition
 FROM flow_runs r JOIN flow_graphs g ON g.project=r.project AND g.id=r.graph_id AND g.revision=r.graph_revision
 WHERE r.project=? AND g.goal_id=? AND g.task_id=? AND g.kind='execution'
 ORDER BY r.graph_revision,r.node_id,r.ordinal,r.id`, bundle.Project, bundle.ID, task)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		run, err := scanTaskCompletionRun(rows)
		if err != nil {
			return out, err
		}
		out.Runs = append(out.Runs, run)
	}
	return out, rows.Err()
}

func scanTaskCompletionRun(rows *sql.Rows) (TaskCompletionRun, error) {
	var run TaskCompletionRun
	var digest, raw, definition []byte
	if err := rows.Scan(&run.Run, &run.Node, &run.Graph.ID, &run.Graph.Revision, &run.State, &digest, &raw, &definition); err != nil {
		return run, err
	}
	if len(raw) != 0 {
		var result SettleCommand
		if len(digest) != len(run.ResultDigest) || json.Unmarshal(raw, &result) != nil {
			return run, ErrInvalidResult
		}
		copy(run.ResultDigest[:], digest)
		run.Class, run.Reason, run.EffectState = result.Class, result.Reason, result.EffectState
		if len(result.Checkpoint) != 0 {
			run.CheckpointDigest = sha256.Sum256(result.Checkpoint)
		}
	}
	var graph ExecutionGraph
	if err := json.Unmarshal(definition, &graph); err != nil {
		return run, err
	}
	for _, node := range graph.Nodes {
		if node.ID == run.Node {
			run.ExecutorKey = node.ExecutorKey
		}
	}
	if binding, ok := developmentBinding(graph, run.Node); ok {
		run.Stage = binding.Stage
	}
	return run, nil
}

func loadTaskCompletionPaths(ctx context.Context, tx *sql.Tx, project ProjectKey) ([]TaskCompletionPath, error) {
	rows, err := tx.QueryContext(ctx, `SELECT evidence FROM flow_events WHERE project=? AND json_extract(evidence,'$.Kind')='execution_start' ORDER BY sequence DESC`, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	latest := make(map[ScopeTaskRef]TaskCompletionPath)
	refs := make(map[ScopeTaskRef]bool)
	for rows.Next() {
		var raw []byte
		var receipt ExecutionStartReceipt
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &receipt); err != nil {
			return nil, err
		}
		for _, path := range receipt.Paths {
			if !refs[path.Ref] {
				latest[path.Ref], refs[path.Ref] = path, true
			}
		}
	}
	var out []TaskCompletionPath
	for _, ref := range sortedScopeRefs(refs) {
		out = append(out, latest[ref])
	}
	return out, rows.Err()
}
