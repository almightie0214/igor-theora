package flow

import (
	"context"
	"database/sql"
	"errors"
)

// Recovery follows the current attempt (or its explicit investigation source).
// An unbound historical Task can inspect its current implementation node's
// indexed latest attempt at explicit Start, never collect all old candidates.
func currentCompletionSource(ctx context.Context, tx *sql.Tx, b GoalBundle, task TaskID) (TaskCompletionRun, error) {
	g := lineageTask(b, task).Graph
	var run string
	var node NodeID
	err := tx.QueryRowContext(ctx, `SELECT r.id,r.node_id FROM flow_current_execution c JOIN flow_runs r ON r.project=c.project AND r.id=c.run_id WHERE c.project=? AND c.task_id=?`, b.Project, task).Scan(&run, &node)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return TaskCompletionRun{}, err
	}
	for _, definition := range g.Nodes {
		if definition.ID == node && definition.Investigation != nil {
			run, node = definition.Investigation.Source.Run, definition.Investigation.Source.Node
			break
		}
	}
	if run == "" {
		return historicalCompletionSource(ctx, tx, b.Project, g)
	}
	binding, ok := developmentBinding(g, node)
	if ok && binding.Retired {
		return TaskCompletionRun{}, ErrTaskCompletionStageUnsupported
	}
	return readCompletionSource(ctx, tx, b.Project, run, binding.Stage)
}

func historicalCompletionSource(ctx context.Context, tx *sql.Tx, project ProjectKey, g ExecutionGraph) (TaskCompletionRun, error) {
	for _, node := range g.Nodes {
		binding, _ := developmentBinding(g, node.ID)
		if binding.Retired || node.Investigation != nil {
			continue
		}
		var run string
		err := tx.QueryRowContext(ctx, `SELECT r.id FROM flow_runs r JOIN flow_nodes n ON n.project=r.project AND n.graph_id=r.graph_id AND n.id=r.node_id AND n.graph_revision=? WHERE r.project=? AND r.graph_id=? AND r.node_id=? AND n.state IN ('parked','failed') ORDER BY r.graph_revision DESC,r.ordinal DESC LIMIT 1`, g.Revision.Revision, project, g.Revision.ID, node.ID).Scan(&run)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return TaskCompletionRun{}, err
		}
		candidate, err := readCompletionSource(ctx, tx, project, run, binding.Stage)
		if err != nil {
			return TaskCompletionRun{}, err
		}
		if candidate.Class == "success" || candidate.ResultDigest == [32]byte{} {
			continue
		}
		return candidate, nil
	}
	return TaskCompletionRun{}, ErrNotFound
}

func readCompletionSource(ctx context.Context, tx *sql.Tx, project ProjectKey, run string, stage DevelopmentStage) (TaskCompletionRun, error) {
	out := TaskCompletionRun{Run: run, Stage: stage}
	var digest []byte
	err := tx.QueryRowContext(ctx, `SELECT r.node_id,r.graph_id,r.graph_revision,r.state,r.result_digest,COALESCE(json_extract(c.summary,'$.Class'),json_extract(r.result,'$.Class'),''),COALESCE(json_extract(c.summary,'$.Reason'),json_extract(r.result,'$.Reason'),''),COALESCE(json_extract(c.summary,'$.EffectState'),json_extract(r.result,'$.EffectState'),'') FROM flow_runs r LEFT JOIN flow_current_execution c ON c.project=r.project AND c.run_id=r.id WHERE r.project=? AND r.id=?`, project, run).Scan(&out.Node, &out.Graph.ID, &out.Graph.Revision, &out.State, &digest, &out.Class, &out.Reason, &out.EffectState)
	if err != nil {
		return out, err
	}
	if len(digest) != 32 {
		return out, ErrInvalidResult
	}
	copy(out.ResultDigest[:], digest)
	return out, nil
}

func recoverySourceRuns(ctx context.Context, tx *sql.Tx, project ProjectKey, graph GraphID, node string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM flow_runs WHERE project=? AND graph_id=? AND node_id=? ORDER BY id`, project, graph, node)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
