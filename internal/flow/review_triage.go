package flow

import (
	"context"
	"database/sql"
	"reflect"
)

// ReviewTriage is a pinned automatic assignment executor, separate from the model
// Reviewer. Flow generates one instance per source Review failure; accepted
// assignments and earlier round inputs are never rebound or reused.
type DevelopmentTriagePolicy struct {
	ExecutorKey string
	Policy      RetryPolicy
}
type ReviewTriageMaterial struct {
	Review NodeID
	Round  uint32
}

func reviewTriageNode(id NodeID, p DevelopmentTriagePolicy, m ReviewTriageMaterial) Node {
	return Node{ID: id, Key: NodeKey(id), ExecutorKey: p.ExecutorKey, Policy: &p.Policy, ReviewTriage: &m, Outcomes: []string{"assigned"}, Inputs: []Port{developmentPort("review", "review_result"), developmentPort("implementation", "implementation")}, Outputs: []Port{developmentPort("assignment", "fix_assignment")}}
}

func validateReviewTriageGraph(g ExecutionGraph) error {
	var policy *DevelopmentTriagePolicy
	if g.Development != nil {
		policy = g.Development.ReviewTriage
	}
	if policy != nil {
		if blank(policy.ExecutorKey) {
			return ErrDevelopmentContract
		}
		if err := validatePolicy(&policy.Policy, "review_triage"); err != nil {
			return err
		}
	}
	for _, n := range g.Nodes {
		if n.ReviewTriage == nil {
			continue
		}
		if policy == nil {
			return ErrDevelopmentContract
		}
		b, ok := developmentBinding(g, n.ReviewTriage.Review)
		if !ok || b.Stage != DevelopmentReview || n.ReviewTriage.Round != b.Round+1 {
			return ErrDevelopmentContract
		}
		expected := reviewTriageNode(n.ID, *policy, *n.ReviewTriage)
		expected.Inputs = sortValues(expected.Inputs)
		if !reflect.DeepEqual(n, expected) {
			return ErrDevelopmentContract
		}
	}
	return nil
}

func appendReviewTriage(next *ExecutionGraph, previous ExecutionGraph, p DevelopmentExpansionPlan) error {
	if p.Triage == "" {
		return nil
	}
	if previous.Development.ReviewTriage == nil || len(p.AddNodes) == 0 {
		return ErrDevelopmentExpansion
	}
	var producer NodeID
	for _, edge := range previous.Edges {
		if edge.To == p.Source && edge.Kind == Consumes && edge.Input == "implementation" {
			producer = edge.From
		}
	}
	if producer == "" {
		return ErrDevelopmentExpansion
	}
	m := ReviewTriageMaterial{Review: p.Source, Round: p.AddNodes[0].Round}
	next.Nodes = append(next.Nodes, reviewTriageNode(p.Triage, *previous.Development.ReviewTriage, m))
	next.Edges = append(next.Edges,
		Edge{From: p.Source, To: p.Triage, Kind: OnOutcome, Outcome: string(DevelopmentChangesRequested)},
		Edge{From: p.Source, To: p.Triage, Kind: Consumes, Input: "review", Output: "review"},
		Edge{From: producer, To: p.Triage, Kind: Consumes, Input: "implementation", Output: "implementation"})
	return nil
}

func persistReviewTriage(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g ExecutionGraph, p DevelopmentExpansionPlan) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO flow_nodes(project,graph_id,graph_revision,id,node_key,task_id,state,reason) VALUES(?,?,?,?,?,?,'pending',?)`, q.Project, g.Revision.ID, g.Revision.Revision, p.Triage, p.Triage, q.Task, canonicalJSON([]DecisionReason{{Code: "review_corrections_assignment", SourceNode: p.Source}}))
	return err
}
