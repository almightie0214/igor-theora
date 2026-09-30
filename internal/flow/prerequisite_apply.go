package flow

import (
	"context"
	"database/sql"
)

func applyPrerequisiteGraph(ctx context.Context, tx *sql.Tx, identity string, design PrerequisiteDesign, item PrerequisiteQuery) (out PrerequisiteReceipt, err error) {
	n := item.Source
	q := ExecutionRequest{Project: n.Project, Goal: n.Goal, Task: n.Task, WorkUnit: n.WorkUnit, RunID: n.Run}
	b, g, s, err := loadDevelopmentSnapshot(ctx, tx, q)
	if err != nil {
		return out, err
	}
	if g.WorkflowRun != design.ExpectedWorkflowRun {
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
	next, plan, err := buildPrerequisiteGraph(b, g, identity, design, item)
	if err != nil {
		return out, err
	}
	q.WorkflowRun = g.WorkflowRun
	if err = persistDevelopmentRevision(ctx, tx, q, next, plan); err != nil {
		return out, err
	}
	if err = settleProjections(ctx, tx, q); err != nil {
		return out, err
	}
	return PrerequisiteReceipt{Source: n.Run, WorkUnit: plan.AddUnits[0].ID, WorkflowRun: lineageTask(next, n.Task).Workflow.WorkflowRun}, nil
}

func buildPrerequisiteGraph(b GoalBundle, g WorkflowSpecification, identity string, d PrerequisiteDesign, item PrerequisiteQuery) (GoalBundle, DevelopmentExpansionPlan, error) {
	n := item.Source
	plan := DevelopmentExpansionPlan{Identity: identity, Source: n.WorkUnit, WorkflowRun: g.WorkflowRun, TaskState: TaskActive}
	if err := validatePrerequisiteDesign(d, n); err != nil {
		return b, plan, ErrPrerequisite
	}
	var source WorkUnit
	for _, node := range g.Units {
		if node.ID == n.WorkUnit {
			source = node
		}
	}
	if source.PrerequisiteContinuation != nil {
		return b, plan, ErrPrerequisite
	}
	var input WorkDependency
	for _, edge := range g.Requirements {
		if edge.To == n.WorkUnit && edge.Kind == Consumes && edge.Input == d.Input {
			input = edge
		}
	}
	if input.From != d.After {
		return b, plan, ErrPrerequisite
	}
	binding, ok := developmentBinding(g, n.WorkUnit)
	if !ok || binding.Stage != DevelopmentImplement {
		return b, plan, ErrPrerequisite
	}
	id := WorkID(n.Run + "/prerequisite")
	finalizeID := WorkID(n.Run + "/prerequisite-finalize")
	added := DevelopmentExpansionWork{ID: id, Stage: DevelopmentImplement, Round: binding.Round, BranchID: binding.BranchID, State: WorkParked}
	finalizer := DevelopmentExpansionWork{ID: finalizeID, Stage: DevelopmentFinalize, Round: binding.Round, BranchID: binding.BranchID, State: WorkPending, EffectState: "settled"}
	definition := source
	definition.SourceWork = n.WorkUnit
	definition.ID = id
	definition.Key = WorkKey(id)
	definition.PrerequisiteWork = &d
	definition.PrerequisiteContinuation = nil
	plan.AddUnits = []DevelopmentExpansionWork{added, finalizer}
	next := canonicalBundle(b)
	for i := range next.Tasks {
		if next.Tasks[i].ID != n.Task {
			continue
		}
		graph := &next.Tasks[i].Workflow
		graph.Units = append(graph.Units, definition)
		graph.Development.Units = append(graph.Development.Units, DevelopmentWorkBinding{ID: id, Stage: binding.Stage, Round: binding.Round, BranchID: binding.BranchID})
		finalizerDefinition := developmentNodeFor(*graph, finalizer)
		finalizerDefinition.PrerequisiteWork = &d
		graph.Units = append(graph.Units, finalizerDefinition)
		graph.Development.Units = append(graph.Development.Units, DevelopmentWorkBinding{ID: finalizeID, Stage: DevelopmentFinalize, Round: binding.Round, BranchID: binding.BranchID})
		root, retired := registerMaterialSuccessors(graph, n.WorkUnit, identity)
		plan.ReplaceUnits, plan.ReplaceReason = retired, "input_superseded"
		n.WorkUnit = root
		connectPrerequisite(graph, identity, d, n, id, finalizeID)
		plan.Required = graph.Required

	}
	next = canonicalBundle(next)
	return next, plan, ValidateBundle(b.Project, next)
}

func validatePrerequisiteDesign(d PrerequisiteDesign, n PrerequisiteSource) error {
	if d.Source != n.Run || d.Before != n.WorkUnit || d.After != n.After {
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

func connectPrerequisite(g *WorkflowSpecification, identity string, d PrerequisiteDesign, n PrerequisiteSource, id, finalizeID WorkID) {
	for i := range g.Units {
		if g.Units[i].ID == n.WorkUnit {
			g.Units[i].Inputs = append(g.Units[i].Inputs, developmentPort("prerequisite", "implementation"))
			g.Units[i].PrerequisiteContinuation = &PrerequisiteContinuation{SourceRun: n.Run, Command: identity, WorkUnit: id, Input: "prerequisite"}
		}
	}
	var edges []WorkDependency
	for _, edge := range g.Requirements {

		edges = append(edges, edge)
		if edge.To == n.WorkUnit && edge.Kind == Consumes {
			edge.To = id
			edges = append(edges, edge)
		}
	}
	g.Requirements = append(edges,
		WorkDependency{From: d.After, To: id, Kind: RequiresSuccess},
		WorkDependency{From: id, To: finalizeID, Kind: OnOutcome, Outcome: string(DevelopmentSubmitted)},
		WorkDependency{From: id, To: finalizeID, Kind: Consumes, Output: "submission", Input: "submission"},
		WorkDependency{From: finalizeID, To: n.WorkUnit, Kind: RequiresSuccess},
		WorkDependency{From: finalizeID, To: n.WorkUnit, Kind: Consumes, Output: d.Output, Input: "prerequisite"},
	)
}
