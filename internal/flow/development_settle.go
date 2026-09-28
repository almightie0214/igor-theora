package flow

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"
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
		return r.planAcceptedDevelopmentWithAssignment(ctx, tx, c, assignment)
	})
}

func (r Root) planAcceptedDevelopment(ctx context.Context, tx *sql.Tx, c SettleCommand) (*DevelopmentExpansionApplication, error) {
	return r.planAcceptedDevelopmentWithAssignment(ctx, tx, c, "")
}

func (r Root) planAcceptedDevelopmentWithAssignment(ctx context.Context, tx *sql.Tx, c SettleCommand, assignment NodeID) (*DevelopmentExpansionApplication, error) {
	q, node, err := r.store.settlementRun(ctx, tx, c)
	if err != nil {
		return nil, fmt.Errorf("plan accepted development run: %w", err)
	}
	if c.Class != "success" || c.EffectState != "settled" {
		return nil, nil
	}
	if node.ReviewTriage != nil {
		application, err := planCorrectionAssignmentExpansion(ctx, tx, q, c)
		if err != nil {
			return nil, fmt.Errorf("plan accepted correction: %w", err)
		}
		return application, nil
	}
	_, graph, snapshot, err := loadDevelopmentSnapshot(ctx, tx, q)
	if err != nil {
		if err == ErrDevelopmentExpansion {
			return nil, nil
		}
		return nil, fmt.Errorf("load accepted development: %w", err)
	}
	if _, managed := developmentBinding(graph, q.Node); !managed {
		return nil, nil
	}
	plan, err := PlanDevelopmentExpansion(DevelopmentExpansionRequest{Graph: snapshot, Source: q.Node, Result: c})
	if err != nil {
		return nil, fmt.Errorf("plan accepted expansion: %w", err)
	}
	if assignment == "" {
		assignment = developmentArtifactProducer(graph, q.Node, "assignment", map[NodeID]bool{})
	}
	application, err := DevelopmentWorkflowApplication(graph, q.Node, plan, assignment)
	if err != nil {
		return nil, fmt.Errorf("bind accepted expansion: %w", err)
	}
	return &application, nil
}

func planCorrectionAssignmentExpansion(ctx context.Context, tx *sql.Tx, q ExecutionRequest, c SettleCommand) (*DevelopmentExpansionApplication, error) {
	_, graph, snapshot, err := loadDevelopmentSnapshot(ctx, tx, q)
	if err != nil {
		return nil, err
	}
	return planCorrectionAssignment(ctx, tx, q, c, graph, snapshot)
}

func planCorrectionAssignment(ctx context.Context, tx *sql.Tx, q ExecutionRequest, c SettleCommand, graph ExecutionGraph, snapshot DevelopmentExpansionSnapshot) (*DevelopmentExpansionApplication, error) {
	material, assignment, err := acceptedCorrectionAssignment(ctx, tx, q, c)
	if err != nil {
		return nil, err
	}
	sourceID, source, nodes, err := acceptedCorrectionSource(graph, snapshot, *material.Node.ReviewTriage, assignment)
	if err != nil {
		return nil, err
	}
	p := newAcceptedCorrectionPlan(snapshot, q.Node, sourceID, c)
	p, err = buildAcceptedDevelopmentCorrection(snapshot, nodes, source, p)
	if err != nil {
		return nil, fmt.Errorf("build accepted correction: %w", err)
	}
	return bindAcceptedCorrection(graph, p, q.Node, sourceID, *material.Node.ReviewTriage)
}

func acceptedCorrectionAssignment(ctx context.Context, tx *sql.Tx, q ExecutionRequest, c SettleCommand) (ClaimMaterial, FixAssignment, error) {
	material, err := readClaimDefinition(ctx, tx, q)
	if err == nil {
		material, err = readClaimInputs(ctx, tx, q, material)
	}
	if err != nil {
		return ClaimMaterial{}, FixAssignment{}, err
	}
	if material.Node.ReviewTriage == nil || len(c.Outputs) != 1 || c.Outputs[0].Port != "assignment" {
		return ClaimMaterial{}, FixAssignment{}, ErrDevelopmentExpansion
	}
	assignment, err := DecodeFixAssignment(c.Outputs[0].Payload)
	if err != nil {
		return ClaimMaterial{}, FixAssignment{}, err
	}
	expected, err := expectedTriageAssignment(q, material, assignment)
	if err != nil || !reflect.DeepEqual(expected, assignment) {
		return ClaimMaterial{}, FixAssignment{}, ErrInvalidResult
	}
	return material, assignment, nil
}

func acceptedCorrectionSource(g ExecutionGraph, snapshot DevelopmentExpansionSnapshot, triage ReviewTriageMaterial, assignment FixAssignment) (NodeID, DevelopmentExpansionNode, map[NodeID]DevelopmentExpansionNode, error) {
	sourceID, err := correctionSourceNode(g, triage)
	if err != nil {
		return "", DevelopmentExpansionNode{}, nil, err
	}
	nodes := make(map[NodeID]DevelopmentExpansionNode)
	var source DevelopmentExpansionNode
	for _, node := range snapshot.Nodes {
		nodes[node.ID] = node
		if node.ID == sourceID {
			source = node
		}
	}
	if source.ID == "" || source.Round+1 != assignment.Round {
		return "", DevelopmentExpansionNode{}, nil, ErrDevelopmentExpansion
	}
	return sourceID, source, nodes, nil
}

func newAcceptedCorrectionPlan(snapshot DevelopmentExpansionSnapshot, triage, sourceID NodeID, c SettleCommand) DevelopmentExpansionPlan {
	digest := commandDigest("result", canonicalResult(c))
	identity := commandDigest("development_correction", struct {
		Graph  GraphRevision
		Triage NodeID
		Source NodeID
		Result [32]byte
	}{snapshot.Revision, triage, sourceID, digest})
	return DevelopmentExpansionPlan{Identity: hex.EncodeToString(identity[:]), Source: sourceID, ResultDigest: digest, ExpectedRevision: snapshot.Revision, SnapshotDigest: developmentSnapshotDigest(snapshot), NextRevision: snapshot.Revision.Revision + 1, TaskState: TaskActive}
}

func bindAcceptedCorrection(graph ExecutionGraph, p DevelopmentExpansionPlan, triage, sourceID NodeID, material ReviewTriageMaterial) (*DevelopmentExpansionApplication, error) {
	prepare, err := correctionPrepare(graph, sourceID)
	if err != nil {
		return nil, err
	}
	bindingPlan := p
	bindingPlan.Triage = triage
	bindings, err := developmentAttemptBindings(graph, bindingPlan, prepare)
	if err != nil {
		return nil, fmt.Errorf("bind accepted correction: %w", err)
	}
	return &DevelopmentExpansionApplication{Plan: p, Bindings: bindings}, nil
}

func correctionPrepare(g ExecutionGraph, source NodeID) (NodeID, error) {
	binding, ok := developmentBinding(g, source)
	if !ok {
		return "", ErrDevelopmentExpansion
	}
	if binding.Stage == DevelopmentPrepare {
		return source, nil
	}
	for _, edge := range g.Edges {
		if edge.To == source && edge.Kind == Consumes && edge.Input == "preparation" {
			prepare, ok := developmentBinding(g, edge.From)
			if ok && prepare.Stage == DevelopmentPrepare && prepare.BranchID == binding.BranchID && prepare.Round == binding.Round {
				return prepare.ID, nil
			}
		}
	}
	return "", ErrDevelopmentExpansion
}

func expectedTriageAssignment(q ExecutionRequest, material ClaimMaterial, assignment FixAssignment) (FixAssignment, error) {
	if material.Node.ReviewTriage.Conflict != nil {
		return prepareConflictFixAssignment(q, material, assignment.Lineage.PreviousRun, assignment.Lineage.PreviousNodeRun)
	}
	if material.Node.ReviewTriage.Gate != "" {
		return prepareGateFixAssignment(q, material, assignment.Lineage.PreviousRun, assignment.Lineage.PreviousNodeRun)
	}
	return prepareReviewFixAssignment(q, material, assignment.Lineage.PreviousRun, assignment.Lineage.PreviousNodeRun)
}

func correctionSourceNode(g ExecutionGraph, triage ReviewTriageMaterial) (NodeID, error) {
	if triage.Review != "" {
		return triage.Review, nil
	}
	if triage.Gate != "" {
		return triage.Gate, nil
	}
	for _, node := range g.Nodes {
		if triage.Conflict != nil && node.ID == triage.Conflict.Analysis && node.Investigation != nil {
			return node.Investigation.Source.Node, nil
		}
	}
	return "", ErrConflictRepair
}

func triageMaterial(g ExecutionGraph, id NodeID) *ReviewTriageMaterial {
	for i := range g.Nodes {
		if g.Nodes[i].ID == id {
			return g.Nodes[i].ReviewTriage
		}
	}
	return nil
}

func prepareDevelopmentSettlement(ctx context.Context, tx *sql.Tx, q ExecutionRequest, c SettleCommand, a *DevelopmentExpansionApplication) (*GoalBundle, error) {
	s, _, err := loadClaimSnapshot(ctx, tx, ClaimCommand{Project: q.Project, Goal: q.Goal})
	if err != nil {
		return nil, err
	}
	_, managed := developmentBinding(lineageTask(s.Bundle, q.Task).Graph, q.Node)
	if !managed {
		return prepareTriageSettlement(ctx, tx, q, c, a, s.Bundle)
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
	b, g, snapshot, err := loadDevelopmentSnapshot(ctx, tx, q)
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

func prepareTriageSettlement(ctx context.Context, tx *sql.Tx, q ExecutionRequest, c SettleCommand, a *DevelopmentExpansionApplication, snapshot GoalBundle) (*GoalBundle, error) {
	apply, err := validateTriageSettlement(lineageTask(snapshot, q.Task).Graph, q.Node, c, a)
	if err != nil || !apply {
		return nil, err
	}
	b, graph, observed, err := loadDevelopmentSnapshot(ctx, tx, q)
	if err != nil {
		return nil, err
	}
	if a.Plan.ExpectedRevision == observed.Revision && a.Plan.SnapshotDigest != developmentSnapshotDigest(observed) {
		return nil, ErrRevisionConflict
	}
	fresh, err := planCorrectionAssignment(ctx, tx, q, c, graph, observed)
	if err != nil {
		return nil, err
	}
	if a.Plan.ExpectedRevision == fresh.Plan.ExpectedRevision && a.Plan.SnapshotDigest != fresh.Plan.SnapshotDigest {
		return nil, ErrRevisionConflict
	}
	if err = checkDevelopmentPreconditions(DevelopmentExpansionSnapshot{Revision: fresh.Plan.ExpectedRevision}, fresh.Plan, a.Plan); err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(sortValues(fresh.Bindings), sortValues(a.Bindings)) {
		return nil, ErrDevelopmentExpansion
	}
	if err = validateDevelopmentReplacementBindings(graph, a.Plan); err != nil {
		return nil, err
	}
	next, err := buildDevelopmentRevision(b, graph, q.Task, *a, nil)
	return &next, err
}

func validateTriageSettlement(g ExecutionGraph, node NodeID, c SettleCommand, a *DevelopmentExpansionApplication) (bool, error) {
	if triageMaterial(g, node) == nil {
		if a != nil {
			return false, ErrDevelopmentExpansion
		}
		return false, nil
	}
	assigned := c.Class == "success" && c.EffectState == "settled" && c.Outcome == "assigned"
	if a == nil {
		if assigned {
			return false, ErrDevelopmentExpansion
		}
		return false, nil
	}
	if !assigned {
		return false, ErrDevelopmentExpansion
	}
	return true, nil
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
		if edge.Kind == RequiresSuccess && triageMaterial(g, edge.From) != nil {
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
		if err := appendReviewTriage(next, g, a.Plan, repair); err != nil {
			return b, err
		}
		for _, node := range a.Plan.AddNodes {
			added[node.ID] = true
			definition := developmentNodeFor(g, node)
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
