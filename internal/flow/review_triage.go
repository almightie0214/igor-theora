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
	Review   NodeID                  `json:",omitempty"`
	Conflict *ConflictTriageMaterial `json:",omitempty"`
	Round    uint32
}

// ConflictTriageMaterial is the Flow-sealed source for the same deterministic
// fix-assignment producer used by Review corrections. It contains no Review
// verdict or findings; the accepted common Investigation remains its authority.
type ConflictTriageMaterial struct {
	Analysis   NodeID
	Assignment FixAssignment
}

func reviewTriageNode(id NodeID, p DevelopmentTriagePolicy, m ReviewTriageMaterial) Node {
	inputs := []Port{developmentPort("implementation", "implementation")}
	if m.Conflict != nil {
		inputs = append(inputs, Port{Name: "proposal", Type: "repair_proposal"})
	} else {
		inputs = append(inputs, developmentPort("review", "review_result"))
	}
	return Node{ID: id, Key: NodeKey(id), ExecutorKey: p.ExecutorKey, Policy: &p.Policy, ReviewTriage: &m, Outcomes: []string{"assigned"}, Inputs: inputs, Outputs: []Port{developmentPort("assignment", "fix_assignment")}}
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
		m := n.ReviewTriage
		if (m.Review == "") == (m.Conflict == nil) {
			return ErrDevelopmentContract
		}
		if m.Conflict == nil {
			b, ok := developmentBinding(g, m.Review)
			if !ok || b.Stage != DevelopmentReview || m.Round != b.Round+1 {
				return ErrDevelopmentContract
			}
		} else if err := validateConflictTriageMaterial(g, *m); err != nil {
			return err
		}
		expected := reviewTriageNode(n.ID, *policy, *m)
		expected.Inputs = sortValues(expected.Inputs)
		if !reflect.DeepEqual(n, expected) {
			return ErrDevelopmentContract
		}
	}
	return nil
}

func validateConflictTriageMaterial(g ExecutionGraph, m ReviewTriageMaterial) error {
	c := m.Conflict
	if c == nil || c.Analysis == "" || c.Assignment.Conflict == nil || c.Assignment.Review != nil || c.Assignment.Round != m.Round {
		return ErrConflictRepair
	}
	expected, err := NewConflictFixAssignment(*c.Assignment.Conflict, c.Assignment.Lineage, m.Round, c.Assignment.Mode)
	if err != nil || !reflect.DeepEqual(expected, c.Assignment) {
		return ErrConflictRepair
	}
	for _, node := range g.Nodes {
		if node.ID != c.Analysis || node.Investigation == nil || node.Investigation.Source.Conflict == nil {
			continue
		}
		source := node.Investigation.Source
		if source.Incident != c.Assignment.Conflict.Incident || source.Conflict.Identity != c.Assignment.Conflict.Notification {
			return ErrConflictRepair
		}
		return nil
	}
	return ErrConflictRepair
}

func appendReviewTriage(next *ExecutionGraph, previous ExecutionGraph, p DevelopmentExpansionPlan, repair *ConflictRepairMaterial) error {
	if p.Triage == "" {
		if repair != nil && repair.Command.Action != ConflictReprepare {
			return ErrConflictRepair
		}
		return nil
	}
	if previous.Development.ReviewTriage == nil || len(p.AddNodes) == 0 {
		return ErrDevelopmentExpansion
	}
	if repair != nil {
		return appendConflictReviewTriage(next, previous, p, *repair)
	}
	return appendReviewCorrectionTriage(next, previous, p)
}

func appendConflictReviewTriage(next *ExecutionGraph, previous ExecutionGraph, p DevelopmentExpansionPlan, repair ConflictRepairMaterial) error {
	c := repair.Command
	if c.Assignment == nil || repair.Analysis == "" {
		return ErrConflictRepair
	}
	a, err := NewConflictFixAssignment(FixAssignmentConflict{
		Source: repair.Source.RunID, Incident: c.Incident, Notification: c.Notification, AnalysisRun: c.AnalysisRun,
		ProposalArtifact: c.ProposalArtifact, ProposalDigest: c.ProposalDigest,
	}, c.Assignment.Lineage, p.AddNodes[0].Round, c.Assignment.Mode)
	if err != nil {
		return ErrConflictRepair
	}
	producer := developmentArtifactProducer(previous, p.Source, "implementation", map[NodeID]bool{})
	if producer == "" {
		return ErrConflictRepair
	}
	m := ReviewTriageMaterial{Round: a.Round, Conflict: &ConflictTriageMaterial{Analysis: repair.Analysis, Assignment: a}}
	next.Nodes = append(next.Nodes, reviewTriageNode(p.Triage, *previous.Development.ReviewTriage, m))
	next.Edges = append(next.Edges,
		Edge{From: repair.Analysis, To: p.Triage, Kind: RequiresSuccess},
		Edge{From: repair.Analysis, To: p.Triage, Kind: Consumes, Input: "proposal", Output: "repair_proposal"},
		Edge{From: producer, To: p.Triage, Kind: Consumes, Input: "implementation", Output: "implementation"})
	return nil
}

func appendReviewCorrectionTriage(next *ExecutionGraph, previous ExecutionGraph, p DevelopmentExpansionPlan) error {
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
	_, err := tx.ExecContext(ctx, `INSERT INTO flow_nodes(project,graph_id,graph_revision,id,node_key,task_id,state,reason) VALUES(?,?,?,?,?,?,'pending',?)`, q.Project, g.Revision.ID, g.Revision.Revision, p.Triage, p.Triage, q.Task, canonicalJSON([]DecisionReason{{Code: "fix_assignment", SourceNode: p.Source}}))
	return err
}
