package flow

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"slices"
)

func loadTaskRecoverySnapshot(ctx context.Context, tx *sql.Tx, q ExecutionRequest) (GoalBundle, ExecutionGraph, DevelopmentExpansionSnapshot, error) {
	var bundle GoalBundle
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT g.definition FROM flow_goals o JOIN flow_graphs g ON g.project=o.project AND g.id=o.graph_id AND g.revision=o.graph_revision WHERE o.project=? AND o.id=?`, q.Project, q.Goal).Scan(&raw)
	if err == nil {
		err = json.Unmarshal(raw, &bundle)
	}
	g := lineageTask(bundle, q.Task).Graph
	snapshot := DevelopmentExpansionSnapshot{Revision: g.Revision, CompletionNodes: g.CompletionNodes, Edges: g.Edges}
	return bundle, g, snapshot, err
}

// A fresh execution copies the authored unfinished closure at its current work
// boundary. Accepted ancestors and their exact artifact inputs remain retained;
// recovery does not invent a new workflow template or discard earlier proof.
func buildTaskCompletionRestart(ctx context.Context, tx *sql.Tx, q ExecutionRequest, b GoalBundle, g ExecutionGraph, snapshot DevelopmentExpansionSnapshot, digest [32]byte, noSend bool) (GoalBundle, DevelopmentExpansionPlan, error) {
	p := DevelopmentExpansionPlan{Identity: hex.EncodeToString(digest[:]), Source: q.Node, ExpectedRevision: g.Revision, NextRevision: g.Revision.Revision + 1, SnapshotDigest: developmentSnapshotDigest(snapshot), TaskState: TaskActive, ReplaceReason: "task_completion_restart"}
	closure, err := taskCompletionClosure(ctx, tx, q, g, noSend)
	if err != nil {
		return b, p, err
	}
	p.ReplaceNodes = closure
	ids := make(map[NodeID]NodeID)
	// Put the next work first for the recovery receipt; all other identities
	// derive deterministically from the original node, independently of order.
	for _, id := range append([]NodeID{q.Node}, closure...) {
		if ids[id] != "" || id != q.Node && restartAnalysisNode(g, id, q.RunID) {
			continue
		}
		ids[id] = NodeID(p.Identity + "/" + string(id))
		binding, _ := developmentBinding(g, id)
		state := NodePending
		if binding.Stage == DevelopmentPublish {
			state = NodeParked
		}
		p.AddNodes = append(p.AddNodes, DevelopmentExpansionNode{ID: ids[id], Stage: binding.Stage, Round: binding.Round, BranchID: binding.BranchID, State: state, EffectState: "settled"})
	}
	next := canonicalBundle(b)
	for i := range next.Tasks {
		if next.Tasks[i].ID == q.Task {
			graph := &next.Tasks[i].Graph
			cloneRecoveryNodes(graph, g, ids)
			graph.Revision.Revision++
			graph.Edges = append(graph.Edges, recoveryCloneEdges(g, q.Node, ids, closure)...)
			for j, id := range graph.CompletionNodes {
				if ids[id] != "" {
					graph.CompletionNodes[j] = ids[id]
				}
			}
			p.CompletionNodes = graph.CompletionNodes
		}
	}
	next.Graph.Revision++
	next = canonicalBundle(next)
	return next, p, ValidateBundle(next.Project, next)
}

func cloneRecoveryNodes(next *ExecutionGraph, prior ExecutionGraph, ids map[NodeID]NodeID) {
	for _, original := range prior.Nodes {
		if id := ids[original.ID]; id != "" {
			original.ID, original.Key = id, NodeKey(id)
			next.Nodes = append(next.Nodes, original)
		}
	}
	if next.Development == nil {
		return
	}
	for i, binding := range next.Development.Nodes {
		if id := ids[binding.ID]; id != "" {
			next.Development.Nodes[i].Retired = true
			binding.ID = id
			binding.Retired = false
			next.Development.Nodes = append(next.Development.Nodes, binding)
		}
	}
}

func recoveryCloneEdges(g ExecutionGraph, source NodeID, ids map[NodeID]NodeID, retired []NodeID) []Edge {
	var out []Edge
	for _, edge := range g.Edges {
		if ids[edge.To] == "" {
			continue
		}
		edge.To = ids[edge.To]
		if ids[edge.From] != "" {
			edge.From = ids[edge.From]
		} else if edge.Kind != Consumes {
			edge.To = ids[source]
			if slices.Contains(retired, edge.From) && edge.Kind == RequiresSuccess {
				edge.Kind = RequiresTerminal
			}
		}
		if !slices.Contains(out, edge) {
			out = append(out, edge)
		}
	}
	if g.Development == nil {
		// The prior generic closure is retained as terminal history. Its leaves
		// precede the replacement work without satisfying its success criterion.
		for _, leaf := range g.CompletionNodes {
			if ids[leaf] != "" {
				out = append(out, Edge{From: leaf, To: ids[source], Kind: RequiresTerminal})
			}
		}
	}
	return out
}
