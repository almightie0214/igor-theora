package flow

import (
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
	Review   WorkID                  `json:",omitempty"`
	Gate     WorkID                  `json:",omitempty"`
	Conflict *ConflictTriageMaterial `json:",omitempty"`
	Round    uint32
}

// ConflictTriageMaterial is the Flow-sealed source for the same deterministic
// fix-assignment producer used by Review corrections. It contains no Review
// verdict or findings; the accepted common Investigation remains its authority.
type ConflictTriageMaterial struct {
	Analysis   WorkID
	Assignment FixAssignment
}

func reviewTriageNode(id WorkID, p DevelopmentTriagePolicy, m ReviewTriageMaterial) WorkUnit {
	inputs := []Port{developmentPort("implementation", "implementation")}
	if m.Conflict != nil {
		inputs = append(inputs, Port{Name: "proposal", Type: "repair_proposal"})
	} else if m.Gate != "" {
		inputs = append(inputs, developmentPort("gate", "gate_report"))
	} else {
		inputs = append(inputs, developmentPort("review", "review_result"))
	}
	return WorkUnit{ID: id, Key: WorkKey(id), ExecutorKey: p.ExecutorKey, Policy: &p.Policy, ReviewTriage: &m, Outcomes: []string{"assigned"}, Inputs: inputs, Outputs: []Port{developmentPort("assignment", "fix_assignment")}}
}

func validateReviewTriageGraph(g WorkflowSpecification) error {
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
	for _, n := range g.Units {
		if n.ReviewTriage == nil {
			continue
		}
		if err := validateReviewTriageNode(g, policy, n); err != nil {
			return err
		}
	}
	return nil
}

func validateReviewTriageNode(g WorkflowSpecification, policy *DevelopmentTriagePolicy, n WorkUnit) error {
	if policy == nil || triageSourceCount(*n.ReviewTriage) != 1 {
		return ErrDevelopmentContract
	}
	m := n.ReviewTriage
	if m.Conflict != nil {
		if err := validateConflictTriageMaterial(g, *m); err != nil {
			return err
		}
	} else if !validReviewTriageSource(g, *m) {
		return ErrDevelopmentContract
	}
	expected := reviewTriageNode(n.ID, *policy, *m)
	if n.WorkflowRun != "" {
		expected = registeredSpecification(WorkflowSpecification{Units: []WorkUnit{expected}, Development: g.Development}, g.WorkflowRun).Units[0]
	}
	expected.Inputs = sortValues(expected.Inputs)
	if !reflect.DeepEqual(n, expected) {
		return ErrDevelopmentContract
	}
	return nil
}

func validReviewTriageSource(g WorkflowSpecification, m ReviewTriageMaterial) bool {
	source, stage := m.Review, DevelopmentReview
	if m.Gate != "" {
		source, stage = m.Gate, DevelopmentGate
	}
	b, ok := developmentBinding(g, source)
	return ok && b.Stage == stage && m.Round == b.Round+1
}

func triageSourceCount(m ReviewTriageMaterial) int {
	count := 0
	for _, present := range []bool{m.Review != "", m.Gate != "", m.Conflict != nil} {
		if present {
			count++
		}
	}
	return count
}

func validateConflictTriageMaterial(g WorkflowSpecification, m ReviewTriageMaterial) error {
	c := m.Conflict
	if c == nil || c.Analysis == "" || c.Assignment.Conflict == nil || c.Assignment.Review != nil || c.Assignment.Gate != nil || c.Assignment.Round != m.Round {
		return ErrConflictRepair
	}
	expected, err := NewConflictFixAssignment(*c.Assignment.Conflict, c.Assignment.Lineage, m.Round, c.Assignment.Mode)
	if err != nil || !reflect.DeepEqual(expected, c.Assignment) {
		return ErrConflictRepair
	}
	for _, node := range g.Units {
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

func appendReviewTriage(next *WorkflowSpecification, previous WorkflowSpecification, p DevelopmentExpansionPlan, repair *ConflictRepairMaterial) error {
	if p.Triage == "" {
		if repair != nil && repair.Command.Action != ConflictReprepare {
			return ErrConflictRepair
		}
		return nil
	}
	if previous.Development.ReviewTriage == nil {
		return ErrDevelopmentExpansion
	}
	if repair != nil {
		return appendConflictReviewTriage(next, previous, p, *repair)
	}
	return appendReviewCorrectionTriage(next, previous, p)
}

func appendConflictReviewTriage(next *WorkflowSpecification, previous WorkflowSpecification, p DevelopmentExpansionPlan, repair ConflictRepairMaterial) error {
	c := repair.Command
	if c.Assignment == nil || repair.Analysis == "" {
		return ErrConflictRepair
	}
	source, ok := developmentBinding(previous, p.Source)
	if !ok {
		return ErrConflictRepair
	}
	a, err := NewConflictFixAssignment(FixAssignmentConflict{
		Source: repair.Source.RunID, Incident: c.Incident, Notification: c.Notification, AnalysisRun: c.AnalysisRun,
		ProposalArtifact: c.ProposalArtifact, ProposalDigest: c.ProposalDigest,
	}, c.Assignment.Lineage, source.Round+1, c.Assignment.Mode)
	if err != nil {
		return ErrConflictRepair
	}
	producer := developmentArtifactProducer(previous, p.Source, "implementation", map[WorkID]bool{})
	if producer == "" {
		return ErrConflictRepair
	}
	m := ReviewTriageMaterial{Round: a.Round, Conflict: &ConflictTriageMaterial{Analysis: repair.Analysis, Assignment: a}}
	next.Units = append(next.Units, reviewTriageNode(p.Triage, *previous.Development.ReviewTriage, m))
	next.Requirements = append(next.Requirements,
		WorkDependency{From: repair.Analysis, To: p.Triage, Kind: RequiresSuccess},
		WorkDependency{From: repair.Analysis, To: p.Triage, Kind: Consumes, Input: "proposal", Output: "repair_proposal"},
		WorkDependency{From: producer, To: p.Triage, Kind: Consumes, Input: "implementation", Output: "implementation"})
	return nil
}

func appendReviewCorrectionTriage(next *WorkflowSpecification, previous WorkflowSpecification, p DevelopmentExpansionPlan) error {
	producer := developmentArtifactProducer(previous, p.Source, "implementation", map[WorkID]bool{})
	if producer == "" {
		return ErrDevelopmentExpansion
	}
	source, ok := developmentBinding(previous, p.Source)
	if !ok {
		return ErrDevelopmentExpansion
	}
	m := ReviewTriageMaterial{Round: source.Round + 1}
	input, output := "review", "review"
	if source.Stage == DevelopmentGate {
		m.Gate, input, output = p.Source, "gate", "gate"
	} else {
		m.Review = p.Source
	}
	outcome, err := developmentOutcomeTo(source.Stage, DevelopmentFix)
	if err != nil {
		return err
	}
	next.Units = append(next.Units, reviewTriageNode(p.Triage, *previous.Development.ReviewTriage, m))
	next.Requirements = append(next.Requirements,
		WorkDependency{From: p.Source, To: p.Triage, Kind: OnOutcome, Outcome: string(outcome)},
		WorkDependency{From: p.Source, To: p.Triage, Kind: Consumes, Input: input, Output: output},
		WorkDependency{From: producer, To: p.Triage, Kind: Consumes, Input: "implementation", Output: "implementation"})
	return nil
}
