package flow

import (
	"context"
	"database/sql"
	"reflect"
)

func (r Root) ApplyPrerequisite(ctx context.Context, c PrerequisiteCommand) (out PrerequisiteReceipt, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err = validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	if err = validateUTF8Value(reflect.ValueOf(c), "prerequisite"); err != nil {
		return out, err
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	digest := commandDigest("prerequisite_apply", c)
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		found, e := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if e != nil || found {
			return e
		}
		item, e := readPrerequisite(ctx, tx, c.Project, c.Source)
		if e != nil {
			return e
		}
		if item.Applied != nil {
			return ErrIdempotencyConflict
		}
		if r.store.runtime.epoch == 0 {
			return ErrRuntimeUnavailable
		}
		if e = readPrerequisiteProposal(ctx, tx, &item); e != nil {
			return e
		}
		if item.Proposal == nil || item.AcceptedRun != c.AnalysisRun || item.Proposal.Binding.ID != c.ProposalArtifact || item.Proposal.Digest != c.ProposalDigest {
			return ErrPrerequisite
		}
		design, e := prerequisiteDesignPayload(*item.Proposal)
		if e != nil {
			return e
		}
		if design != c.Design {
			return ErrPrerequisite
		}
		out, e = applyPrerequisiteGraph(ctx, tx, c, item, r.store.runtime.policy.Capacity)
		if e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, `UPDATE flow_prerequisites SET applied=? WHERE project=? AND source=?`, canonicalJSON(out), c.Project, c.Source); e != nil {
			return e
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, c.Source, c.Source, digest, out)
	})
	return
}

// The replay probe precedes current owner authority queries in Bridge.
func (r Root) PrerequisiteReceiptFor(ctx context.Context, c PrerequisiteCommand) (out PrerequisiteReceipt, found bool, err error) {
	if r.store == nil {
		return out, false, ErrRuntimeUnavailable
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var e error
		found, e = loadCommandReceipt(ctx, tx, c.Project, c.CommandID, commandDigest("prerequisite_apply", c), &out)
		return e
	})
	return
}

func applyPrerequisiteGraph(ctx context.Context, tx *sql.Tx, c PrerequisiteCommand, item PrerequisiteQuery, capacity int) (out PrerequisiteReceipt, err error) {
	n := item.Source
	q := ExecutionRequest{Project: n.Project, Goal: n.Goal, Task: n.Task, Node: n.Node, RunID: n.Run}
	b, g, s, err := loadDevelopmentSnapshot(ctx, tx, q, capacity)
	if err != nil {
		return out, err
	}
	if g.Revision != c.Design.ExpectedRevision {
		return out, ErrRevisionConflict
	}
	if err = prerequisitePolicy(ctx, tx, b, g, q); err != nil {
		return out, err
	}
	if err = prerequisiteSourceEffects(ctx, tx, q, g, s); err != nil {
		return out, err
	}
	if TaskIntentDigest(b, lineageTask(b, n.Task)) != n.Intent {
		return out, ErrPrerequisite
	}
	next, plan, err := buildPrerequisiteGraph(b, g, c, item)
	if err != nil {
		return out, err
	}
	q.ExecutionGraph = g.Revision
	if err = persistDevelopmentRevision(ctx, tx, q, next, plan); err != nil {
		return out, err
	}
	if err = settleProjections(ctx, tx, q, capacity); err != nil {
		return out, err
	}
	return PrerequisiteReceipt{Source: n.Run, Node: plan.AddNodes[0].ID, Revision: lineageTask(next, n.Task).Graph.Revision}, nil
}

func buildPrerequisiteGraph(b GoalBundle, g ExecutionGraph, c PrerequisiteCommand, item PrerequisiteQuery) (GoalBundle, DevelopmentExpansionPlan, error) {
	n, d := item.Source, c.Design
	plan := DevelopmentExpansionPlan{Identity: c.CommandID, Source: n.Node, ExpectedRevision: g.Revision, NextRevision: g.Revision.Revision + 1, TaskState: TaskActive}
	if err := validatePrerequisiteDesign(d, n); err != nil {
		return b, plan, ErrPrerequisite
	}
	var source Node
	for _, node := range g.Nodes {
		if node.ID == n.Node {
			source = node
		}
	}
	if source.PrerequisiteContinuation != nil {
		return b, plan, ErrPrerequisite
	}
	var input Edge
	for _, edge := range g.Edges {
		if edge.To == n.Node && edge.Kind == Consumes && edge.Input == d.Input {
			input = edge
		}
	}
	if input.From != d.After {
		return b, plan, ErrPrerequisite
	}
	binding, ok := developmentBinding(g, n.Node)
	if !ok || binding.Stage != DevelopmentImplement {
		return b, plan, ErrPrerequisite
	}
	id := NodeID(n.Run + "/prerequisite")
	finalizeID := NodeID(n.Run + "/prerequisite-finalize")
	added := DevelopmentExpansionNode{ID: id, Stage: DevelopmentImplement, Round: binding.Round, BranchID: binding.BranchID, State: NodeParked}
	finalizer := DevelopmentExpansionNode{ID: finalizeID, Stage: DevelopmentFinalize, Round: binding.Round, BranchID: binding.BranchID, State: NodePending, EffectState: "settled"}
	definition := source
	definition.ID = id
	definition.Key = NodeKey(id)
	definition.PrerequisiteWork = &d
	definition.PrerequisiteContinuation = nil
	plan.AddNodes = []DevelopmentExpansionNode{added, finalizer}
	next := canonicalBundle(b)
	for i := range next.Tasks {
		if next.Tasks[i].ID != n.Task {
			continue
		}
		graph := &next.Tasks[i].Graph
		graph.Nodes = append(graph.Nodes, definition)
		graph.Development.Nodes = append(graph.Development.Nodes, DevelopmentNodeBinding{ID: id, Stage: binding.Stage, Round: binding.Round, BranchID: binding.BranchID})
		graph.Nodes = append(graph.Nodes, developmentNodeFor(*graph, finalizer))
		graph.Development.Nodes = append(graph.Development.Nodes, DevelopmentNodeBinding{ID: finalizeID, Stage: DevelopmentFinalize, Round: binding.Round, BranchID: binding.BranchID})
		connectPrerequisite(graph, c, n, id, finalizeID)
		graph.Revision.Revision++
	}
	next.Graph.Revision++
	next = canonicalBundle(next)
	return next, plan, ValidateBundle(b.Project, next)
}

func validatePrerequisiteDesign(d PrerequisiteDesign, n PrerequisiteSource) error {
	if d.Source != n.Run || d.Before != n.Node || d.After != n.After {
		return ErrPrerequisite
	}
	if d.Role != "implementer" || d.Input != "specification" || d.Output != "implementation" {
		return ErrPrerequisite
	}
	for _, value := range []string{d.Reason, d.Work, d.Result} {
		if blank(value) {
			return ErrPrerequisite
		}
	}
	return nil
}

func connectPrerequisite(g *ExecutionGraph, c PrerequisiteCommand, n PrerequisiteSource, id, finalizeID NodeID) {
	for i := range g.Nodes {
		if g.Nodes[i].ID == n.Node {
			g.Nodes[i].Inputs = append(g.Nodes[i].Inputs, developmentPort("prerequisite", "implementation"))
			g.Nodes[i].PrerequisiteContinuation = &PrerequisiteContinuation{SourceRun: n.Run, Command: c.CommandID, Node: id, Input: "prerequisite"}
		}
	}
	var edges []Edge
	for _, edge := range g.Edges {
		if edge.From == c.Design.After && edge.To == n.Node && edge.Kind != Consumes {
			continue
		}
		edges = append(edges, edge)
		if edge.To == n.Node && edge.Kind == Consumes {
			edge.To = id
			edges = append(edges, edge)
		}
	}
	g.Edges = append(edges,
		Edge{From: c.Design.After, To: id, Kind: RequiresSuccess},
		Edge{From: id, To: finalizeID, Kind: OnOutcome, Outcome: string(DevelopmentSubmitted)},
		Edge{From: id, To: finalizeID, Kind: Consumes, Output: "submission", Input: "submission"},
		Edge{From: finalizeID, To: n.Node, Kind: RequiresSuccess},
		Edge{From: finalizeID, To: n.Node, Kind: Consumes, Output: c.Design.Output, Input: "prerequisite"},
	)
}
