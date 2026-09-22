package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
)

// A Run keeps its claim revision forever. Only the settlement projection moves:
// every intervening immutable bundle must preserve its definition and authority.
func settlementLineage(ctx context.Context, tx *sql.Tx, q ExecutionRequest, s DecisionSnapshot) (ExecutionRequest, Node, error) {
	var fixedInputs map[string]ArtifactBinding
	var policy RetryPolicy
	var inputs, rawPolicy []byte
	if err := tx.QueryRowContext(ctx, "SELECT fixed_inputs,fixed_policy FROM flow_runs WHERE project=? AND id=?", q.Project, q.RunID).Scan(&inputs, &rawPolicy); err != nil {
		return q, Node{}, err
	}
	if err := json.Unmarshal(inputs, &fixedInputs); err != nil {
		return q, Node{}, err
	}
	if err := json.Unmarshal(rawPolicy, &policy); err != nil {
		return q, Node{}, err
	}
	bundles, err := lineageBundles(ctx, tx, q, s.Bundle.Graph.Revision)
	if err != nil {
		return q, Node{}, err
	}
	if len(bundles) == 0 {
		return q, Node{}, ErrStaleRun
	}
	original := bundles[0]
	node, err := settlementDefinition(original, q)
	if err != nil || node.Policy == nil || !reflect.DeepEqual(*node.Policy, policy) {
		return q, Node{}, ErrStaleRun
	}
	for _, b := range bundles {
		if !sameRunBinding(original, b, q) {
			return q, Node{}, ErrStaleRun
		}
	}
	if !sameRunBinding(original, s.Bundle, q) {
		return q, Node{}, ErrStaleRun
	}
	task := lineageTask(s.Bundle, q.Task)
	d, err := incomingDecision(task.Graph, node, s.Nodes, q.Project)
	if err != nil {
		return q, Node{}, err
	}
	if len(d.Reasons) != 0 || !reflect.DeepEqual(d.Inputs, fixedInputs) {
		return q, Node{}, ErrStaleRun
	}
	q.Inputs = fixedInputs
	q.ExecutorKey = node.ExecutorKey
	q.ExecutionGraph, q.TaskGraph = task.Graph.Revision, s.Bundle.Graph
	return q, node, nil
}

func lineageBundles(ctx context.Context, tx *sql.Tx, q ExecutionRequest, current uint64) ([]GoalBundle, error) {
	rows, err := tx.QueryContext(ctx, `SELECT definition,content_digest FROM flow_graphs WHERE project=? AND id=? AND kind='task' AND goal_id=? AND revision>=? AND revision<=? ORDER BY revision`, q.Project, q.TaskGraph.ID, q.Goal, q.TaskGraph.Revision, current)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GoalBundle
	expected := q.TaskGraph.Revision
	for rows.Next() {
		var raw, digest []byte
		var b GoalBundle
		if err := rows.Scan(&raw, &digest); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &b); err != nil {
			return nil, err
		}
		if b.Graph.Revision != expected || !equalDigest(digest, canonicalBundle(b).Graph.ContentDigest) {
			return nil, ErrStaleRun
		}
		out = append(out, b)
		expected++
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if expected != current+1 {
		return nil, ErrStaleRun
	}
	return out, nil
}

func sameRunBinding(before, after GoalBundle, q ExecutionRequest) bool {
	if before.Project != after.Project || before.ID != after.ID || before.Objective != after.Objective || before.Graph.ID != after.Graph.ID || !reflect.DeepEqual(before.Edges, after.Edges) {
		return false
	}
	oldTask, newTask := lineageTask(before, q.Task), lineageTask(after, q.Task)
	if oldTask.ID == "" || newTask.ID == "" || oldTask.Objective != newTask.Objective || oldTask.Graph.Revision.ID != newTask.Graph.Revision.ID {
		return false
	}
	return sameNodeBinding(oldTask.Graph, newTask.Graph, q.Node)
}

func sameNodeBinding(oldGraph, newGraph ExecutionGraph, id NodeID) bool {
	oldNode, newNode := lineageNode(oldGraph, id), lineageNode(newGraph, id)
	if oldNode.ID == "" || !reflect.DeepEqual(oldNode, newNode) || !reflect.DeepEqual(runIncoming(oldGraph, id), runIncoming(newGraph, id)) {
		return false
	}
	oldBinding, oldManaged := developmentBinding(oldGraph, id)
	newBinding, newManaged := developmentBinding(newGraph, id)
	if oldManaged != newManaged || oldBinding != newBinding || newBinding.Retired {
		return false
	}
	if oldGraph.Development != nil {
		if newGraph.Development == nil || oldGraph.Development.IntegrationGitTargetKey != newGraph.Development.IntegrationGitTargetKey || !reflect.DeepEqual(oldGraph.Development.Policy, newGraph.Development.Policy) || !reflect.DeepEqual(oldGraph.Development.Executors, newGraph.Development.Executors) {
			return false
		}
	}
	return true
}

func lineageTask(b GoalBundle, id TaskID) Task {
	for _, task := range b.Tasks {
		if task.ID == id {
			return task
		}
	}
	return Task{}
}

func lineageNode(g ExecutionGraph, id NodeID) Node {
	for _, node := range g.Nodes {
		if node.ID == id {
			return node
		}
	}
	return Node{}
}

func runIncoming(g ExecutionGraph, id NodeID) []Edge {
	var edges []Edge
	for _, e := range g.Edges {
		if e.To == id {
			edges = append(edges, e)
		}
	}
	return edges
}
