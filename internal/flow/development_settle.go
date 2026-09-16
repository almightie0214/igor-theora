package flow

import (
	"context"
	"database/sql"
	"reflect"
)

// DevelopmentExpansionApplication supplies only new nodes' Artifact bindings.
// Stage executors/policies come from the pinned template. Assignment producers
// must supply the fix_assignment contract; Flow does not choose a Fixer here.
// No callback or external effect runs in the transaction.
type DevelopmentExpansionApplication struct {
	Plan     DevelopmentExpansionPlan
	Bindings []Edge
}

// SettleDevelopment is the low-level adversarial-test seam for a supplied plan.
// Normal execution uses SettleDevelopmentResult. The kernel still revalidates a
// supplied plan and returns a sealed replay receipt before fresh acceptance.
func (r Root) SettleDevelopment(ctx context.Context, c SettleCommand, application DevelopmentExpansionApplication) (SettleReceipt, error) {
	return r.settle(ctx, c, &application, nil)
}

// SettleDevelopmentResult lets the workflow plan its Graph delta only after the
// kernel has ruled out an exact replay. Fresh acceptance still happens in the
// same transaction; a lost response returns the original receipt without
// consuming another semantic round.
func (r Root) SettleDevelopmentResult(ctx context.Context, c SettleCommand, assignment NodeID) (SettleReceipt, error) {
	return r.settle(ctx, c, nil, func(ctx context.Context, tx *sql.Tx, c SettleCommand) (*DevelopmentExpansionApplication, error) {
		q, _, err := r.store.settlementRun(ctx, tx, c)
		if err != nil {
			return nil, err
		}
		_, graph, snapshot, err := loadDevelopmentSnapshot(ctx, tx, q, r.store.runtime.policy.Capacity)
		if err != nil {
			return nil, err
		}
		plan, err := PlanDevelopmentExpansion(DevelopmentExpansionRequest{Graph: snapshot, Source: q.Node, Result: c})
		if err != nil {
			return nil, err
		}
		application, err := DevelopmentWorkflowApplication(graph, q.Node, plan, assignment)
		return &application, err
	})
}

func prepareDevelopmentSettlement(ctx context.Context, tx *sql.Tx, q ExecutionRequest, c SettleCommand, a *DevelopmentExpansionApplication, capacity int) (*GoalBundle, error) {
	s, _, err := loadClaimSnapshot(ctx, tx, ClaimCommand{Project: q.Project, Goal: q.Goal}, capacity)
	if err != nil {
		return nil, err
	}
	_, managed := developmentBinding(lineageTask(s.Bundle, q.Task).Graph, q.Node)
	if !managed {
		if a != nil {
			return nil, ErrDevelopmentExpansion
		}
		return nil, nil
	}
	// Ref acceptance belongs to the trusted intent reconciliation command, never
	// an executor/model's generic success assertion.
	if c.Outcome == string(DevelopmentRefConfirmed) {
		return nil, ErrIntegrationReconciliationRequired
	}
	if c.Class != "success" || c.EffectState != "settled" {
		if a != nil {
			return nil, ErrDevelopmentExpansion
		}
		return nil, nil
	}
	if a == nil {
		return nil, ErrDevelopmentExpansion
	}
	if err := validateDevelopmentReview(ctx, tx, s.Bundle, q, c); err != nil {
		return nil, err
	}
	b, g, snapshot, err := loadDevelopmentSnapshot(ctx, tx, q, capacity)
	if err != nil {
		return nil, err
	}
	if err := validateIntegrationHeadChange(ctx, tx, q, c, g); err != nil {
		return nil, err
	}
	if err := replanDevelopmentSettlement(g, snapshot, q.Node, c, a); err != nil {
		return nil, err
	}
	if c.Outcome == string(DevelopmentHeadChanged) {
		if err := integrationReprepareBindings(ctx, tx, q, g, a); err != nil {
			return nil, err
		}
	}
	next, err := buildDevelopmentRevision(b, g, q.Task, *a, nil)
	return &next, err
}

func replanDevelopmentSettlement(g ExecutionGraph, snapshot DevelopmentExpansionSnapshot, source NodeID, c SettleCommand, a *DevelopmentExpansionApplication) error {
	if a.Plan.ExpectedRevision == snapshot.Revision && a.Plan.SnapshotDigest != developmentSnapshotDigest(snapshot) {
		return ErrRevisionConflict
	}
	plan, err := PlanDevelopmentExpansion(DevelopmentExpansionRequest{Graph: snapshot, Source: source, Result: c})
	if err != nil {
		return err
	}
	if err := validateDevelopmentReplacementBindings(g, plan); err != nil {
		return err
	}
	if err := checkDevelopmentPreconditions(snapshot, plan, a.Plan); err != nil {
		return err
	}
	a.Plan = plan
	return nil
}

func checkDevelopmentPreconditions(snapshot DevelopmentExpansionSnapshot, fresh, supplied DevelopmentExpansionPlan) error {
	if supplied.ExpectedRevision != snapshot.Revision {
		if supplied.ExpectedRevision.ID != snapshot.Revision.ID || supplied.ExpectedRevision.Revision >= snapshot.Revision.Revision {
			return ErrRevisionConflict
		}
		// Only the snapshot-dependent preconditions and sibling completion leaves
		// may change. The source-owned delta and Artifact binding IDs stay fixed.
		supplied.ExpectedRevision = fresh.ExpectedRevision
		supplied.SnapshotDigest = fresh.SnapshotDigest
		supplied.NextRevision = fresh.NextRevision
		supplied.CompletionNodes = fresh.CompletionNodes
	}
	if !reflect.DeepEqual(fresh, supplied) {
		return ErrDevelopmentExpansion
	}
	return nil
}

// The planner sees only control edges between managed nodes. Check the full
// runtime boundary so omitted dependencies cannot propagate skips outside the
// replacement closure, including paths through ordinary nodes.
func validateDevelopmentReplacementBindings(g ExecutionGraph, plan DevelopmentExpansionPlan) error {
	retired := make(map[NodeID]bool)
	source, _ := developmentBinding(g, plan.Source)
	for _, id := range plan.ReplaceNodes {
		retired[id] = true
	}
	for _, edge := range g.Edges {
		if retired[edge.From] && !retired[edge.To] {
			return ErrDevelopmentExpansion
		}
		if !retired[edge.To] || retired[edge.From] || edge.From == plan.Source {
			continue
		}
		// Only Artifact context producers have an existing boundary contract.
		// Control dependencies from outside the closure are not source-owned.
		if edge.Kind != Consumes {
			return ErrDevelopmentExpansion
		}
		if binding, managed := developmentBinding(g, edge.From); managed && binding.BranchID != source.BranchID {
			return ErrDevelopmentExpansion
		}
	}
	return nil
}

func buildDevelopmentRevision(b GoalBundle, g ExecutionGraph, task TaskID, a DevelopmentExpansionApplication, repair *ConflictRepairMaterial) (GoalBundle, error) {
	b = canonicalBundle(b)
	for i := range b.Tasks {
		if b.Tasks[i].ID != task {
			continue
		}
		next := &b.Tasks[i].Graph
		next.Revision.Revision = a.Plan.NextRevision
		next.CompletionNodes = a.Plan.CompletionNodes
		for _, id := range a.Plan.ReplaceNodes {
			for j := range next.Development.Nodes {
				if next.Development.Nodes[j].ID == id {
					next.Development.Nodes[j].Retired = true
				}
			}
		}
		added := make(map[NodeID]bool)
		if err := appendReviewTriage(next, g, a.Plan); err != nil {
			return b, err
		}
		for _, node := range a.Plan.AddNodes {
			added[node.ID] = true
			definition := developmentNodeFor(g, node)
			if repair != nil && node.Stage == DevelopmentFix {
				definition.ConflictRepair = repair
				definition.Inputs[0] = Port{Name: "assignment", Type: "repair_proposal"}
			}
			next.Nodes = append(next.Nodes, definition)
			next.Development.Nodes = append(next.Development.Nodes, DevelopmentNodeBinding{ID: node.ID, Stage: node.Stage, Round: node.Round, BranchID: node.BranchID})
		}
		next.Edges = append(next.Edges, a.Plan.AddEdges...)
		if err := appendDevelopmentInputs(next, a, added); err != nil {
			return b, err
		}
	}
	b.Graph.Revision++
	b = canonicalBundle(b)
	if err := validatePublishUTF8(PublishCommand{Bundle: b}); err != nil {
		return b, err
	}
	if err := ValidateBundle(b.Project, b); err != nil {
		return b, err
	}
	return b, nil
}

func appendDevelopmentInputs(next *ExecutionGraph, a DevelopmentExpansionApplication, added map[NodeID]bool) error {
	for _, edge := range a.Bindings {
		if a.Plan.Triage != "" && edge.Input == "assignment" && edge.From != a.Plan.Triage {
			return ErrDevelopmentExpansion
		}
		if edge.Kind != Consumes || !added[edge.To] {
			return ErrDevelopmentExpansion
		}
		next.Edges = append(next.Edges, edge)
	}
	return nil
}
