package flow

import (
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
)

var ErrDevelopmentExpansion = errors.New("invalid_development_expansion")

// DevelopmentExpansionWork is template topology/lineage, not a dispatchable WorkUnit.
// Stage refers to DevelopmentContract's ports. RunID and ResultDigest describe
// the source's active or accepted run. EffectState must be explicitly settled
// before replacing a pending/parked node, including nodes with no previous run.
// BranchID is the actual branch owner identity, preserved across its repair
// rounds. It is not a contract version or a selector for a different template.
type DevelopmentExpansionWork struct {
	ID           WorkID
	Stage        DevelopmentStage
	Round        uint32
	BranchID     string
	State        WorkState
	EffectState  string
	RunID        string
	ResultDigest [32]byte
}

// DevelopmentExpansionSnapshot is the complete current template control topology
// of one execution graph, including retired history and independent branches.
// Edges are control dependencies, not Artifact input bindings. The transaction
// owner must provide consistent ownership, state and effect observations.
type DevelopmentExpansionSnapshot struct {
	ReviewTriage *DevelopmentTriagePolicy
	WorkflowRun  string
	Units        []DevelopmentExpansionWork
	Requirements []WorkDependency
	Required     []WorkID
}

type DevelopmentExpansionRequest struct {
	Workflow DevelopmentExpansionSnapshot
	Source   WorkID
	Result   SettleCommand
}

// DevelopmentExpansionPlan is a pure semantic delta, never scheduler admission.
// The consumer must atomically settle ResultDigest's evidence, revalidate the
// expected revision AND snapshot digest, bind stage inputs, retire ReplaceUnits,
// and install completion/ready projections and an expansion receipt. Past runs
// and accepted results are not edited. No part may be applied independently.
// Identity excludes the observed revision so unrelated sibling CAS replanning
// preserves node IDs. The source result and its registered inputs remain fixed.
type DevelopmentExpansionPlan struct {
	Triage        WorkID
	Identity      string
	Source        WorkID
	ResultDigest  [32]byte
	WorkflowRun   string
	AddUnits      []DevelopmentExpansionWork
	AddEdges      []WorkDependency
	ReplaceUnits  []WorkID
	ReplaceReason string
	Required      []WorkID
	TaskState     TaskState
	ParkReason    string
}

// PlanDevelopmentExpansion plans finding repairs and head_changed reprepare rounds.
// Conflict and ref confirmation remain evidence-linked parks. Fixed
// continues an installed successor; other outcomes retain the stage decision. This
// does not accept a result, authenticate domain payloads, access a store or run
// an executor; Root.Settle and the static B2 graph API remain unchanged.
func PlanDevelopmentExpansion(r DevelopmentExpansionRequest) (DevelopmentExpansionPlan, error) {
	nodes, err := validateDevelopmentExpansion(r)
	if err != nil {
		return DevelopmentExpansionPlan{}, err
	}
	source := nodes[r.Source]
	decision, err := DecideDevelopmentResult(source.Stage, r.Result)
	if err != nil {
		return DevelopmentExpansionPlan{}, err
	}
	digest := commandDigest("result", canonicalResult(r.Result))
	if source.State == WorkSucceeded && source.ResultDigest != digest {
		return DevelopmentExpansionPlan{}, ErrDevelopmentExpansion
	}
	identity := commandDigest("development_expansion", struct {
		Project  ProjectKey
		Workflow string
		Source   WorkID
		Branch   string
		Result   [32]byte
	}{r.Result.Project, r.Workflow.WorkflowRun, r.Source, source.BranchID, digest})
	p := DevelopmentExpansionPlan{
		Identity: hex.EncodeToString(identity[:]), Source: r.Source, ResultDigest: digest,
		WorkflowRun: r.Workflow.WorkflowRun,
		Required:    sortValues(r.Workflow.Required), TaskState: decision.TaskState, ParkReason: decision.ParkReason,
	}
	if r.Result.Outcome == string(DevelopmentHeadChanged) {
		return planIntegrationHeadChange(r, source, p)
	}
	if r.Result.Outcome != string(DevelopmentChangesRequested) && r.Result.Outcome != string(DevelopmentGateViolation) {
		if r.Result.Outcome == string(DevelopmentSubmitted) && (source.Stage == DevelopmentFix || source.Stage == DevelopmentImplement) && !developmentFinalizerSuccessor(r.Workflow, nodes, source) {
			p.TaskState, p.ParkReason = TaskParked, "expansion_unavailable"
		}
		return p, nil
	}
	return planDevelopmentCorrection(r, nodes, source, p)
}

func planDevelopmentCorrection(r DevelopmentExpansionRequest, _ map[WorkID]DevelopmentExpansionWork, source DevelopmentExpansionWork, p DevelopmentExpansionPlan) (DevelopmentExpansionPlan, error) {
	if r.Workflow.ReviewTriage == nil {
		return DevelopmentExpansionPlan{}, ErrDevelopmentExpansion
	}
	// The source result records evidence only. The semantic correction is
	// installed when this deterministic producer's sealed assignment settles.
	p.Triage = WorkID(p.Identity + "/triage")
	p.TaskState, p.ParkReason = TaskActive, ""
	p.Required = sortValues(r.Workflow.Required)
	return p, nil
}

func planAcceptedDevelopmentCorrection(r DevelopmentExpansionRequest) (DevelopmentExpansionPlan, error) {
	nodes, err := validateDevelopmentExpansion(r)
	if err != nil {
		return DevelopmentExpansionPlan{}, err
	}
	source := nodes[r.Source]
	if _, err := DecideDevelopmentResult(source.Stage, r.Result); err != nil {
		return DevelopmentExpansionPlan{}, err
	}
	if r.Result.Outcome != string(DevelopmentChangesRequested) && r.Result.Outcome != string(DevelopmentGateViolation) {
		return DevelopmentExpansionPlan{}, ErrDevelopmentExpansion
	}
	digest := commandDigest("result", canonicalResult(r.Result))
	if source.State == WorkSucceeded && source.ResultDigest != digest {
		return DevelopmentExpansionPlan{}, ErrDevelopmentExpansion
	}
	identity := commandDigest("development_expansion", struct {
		Project  ProjectKey
		Workflow string
		Source   WorkID
		Branch   string
		Result   [32]byte
	}{r.Result.Project, r.Workflow.WorkflowRun, r.Source, source.BranchID, digest})
	p := DevelopmentExpansionPlan{Identity: hex.EncodeToString(identity[:]), Source: r.Source, ResultDigest: digest, WorkflowRun: r.Workflow.WorkflowRun, TaskState: TaskActive}
	return buildAcceptedDevelopmentCorrection(r.Workflow, nodes, source, p)
}

func buildAcceptedDevelopmentCorrection(snapshot DevelopmentExpansionSnapshot, nodes map[WorkID]DevelopmentExpansionWork, source DevelopmentExpansionWork, p DevelopmentExpansionPlan) (DevelopmentExpansionPlan, error) {
	replaced, err := developmentReplacement(snapshot, nodes, source.ID)
	if err != nil {
		return DevelopmentExpansionPlan{}, fmt.Errorf("replace accepted correction: %w", err)
	}
	p.ReplaceUnits, p.ReplaceReason = replaced, "template_replaced"
	p.AddUnits, p.AddEdges, err = developmentRound(p.Identity, source, DevelopmentFix)
	if err != nil {
		return DevelopmentExpansionPlan{}, err
	}
	if source.Stage == DevelopmentReview || source.Stage == DevelopmentGate {
		outcome, err := developmentOutcomeTo(source.Stage, DevelopmentFix)
		if err != nil {
			return DevelopmentExpansionPlan{}, err
		}
		p.AddEdges = append([]WorkDependency{{From: source.ID, To: p.AddUnits[0].ID, Kind: OnOutcome, Outcome: string(outcome)}}, p.AddEdges...)
	}
	p.Required = developmentCompletion(snapshot.Required, replaced, p.AddUnits[len(p.AddUnits)-1].ID)
	if err := validateDevelopmentDelta(snapshot, p); err != nil {
		return DevelopmentExpansionPlan{}, fmt.Errorf("validate accepted correction: %w", err)
	}
	return p, nil
}

func developmentRound(identity string, source DevelopmentExpansionWork, start DevelopmentStage) ([]DevelopmentExpansionWork, []WorkDependency, error) {
	return developmentAttemptNodes(identity, source.Round+1, source.BranchID, start)
}

func developmentOperationalAttempt(identity string, round uint32, branchID string) ([]DevelopmentExpansionWork, []WorkDependency, error) {
	return developmentAttemptNodes(identity, round, branchID, DevelopmentPrepare)
}

func developmentAttemptNodes(identity string, round uint32, branchID string, start DevelopmentStage) ([]DevelopmentExpansionWork, []WorkDependency, error) {
	stages, outcomes, err := developmentWorkflowPath(start)
	if err != nil {
		return nil, nil, err
	}
	nodes := make([]DevelopmentExpansionWork, 0, len(stages))
	edges := make([]WorkDependency, 0, len(stages)-1)
	for i, stage := range stages {
		id := WorkID(identity + "/" + string(stage))
		node := DevelopmentExpansionWork{ID: id, Stage: stage, Round: round, BranchID: branchID, State: WorkPending, EffectState: "settled"}
		if i == len(stages)-1 {
			node.State = WorkParked
		}
		if i > 0 {
			edges = append(edges, WorkDependency{From: nodes[i-1].ID, To: id, Kind: OnOutcome, Outcome: string(outcomes[i-1])})
		}
		nodes = append(nodes, node)
	}
	return nodes, edges, nil
}

func developmentWorkflowPath(start DevelopmentStage) ([]DevelopmentStage, []DevelopmentOutcome, error) {
	stages := []DevelopmentStage{start}
	outcomes := make([]DevelopmentOutcome, 0, 4)
	for {
		definition, err := developmentDefinition(stages[len(stages)-1])
		if err != nil {
			return nil, nil, err
		}
		if definition.Contract.CompletionLeaf {
			return stages, outcomes, nil
		}
		decision, ok := definition.Decisions[definition.Advance]
		if !ok || decision.Next == "" || slices.Contains(stages, decision.Next) {
			return nil, nil, ErrDevelopmentContract
		}
		outcomes = append(outcomes, definition.Advance)
		stages = append(stages, decision.Next)
	}
}

func developmentOutcomeTo(stage, next DevelopmentStage) (DevelopmentOutcome, error) {
	definition, err := developmentDefinition(stage)
	if err != nil {
		return "", err
	}
	var matched DevelopmentOutcome
	for _, outcome := range definition.Contract.Outcomes {
		if definition.Decisions[outcome].Next != next {
			continue
		}
		if matched != "" {
			return "", ErrDevelopmentContract
		}
		matched = outcome
	}
	if matched == "" {
		return "", ErrDevelopmentContract
	}
	return matched, nil
}

func developmentCompletion(current, replaced []WorkID, next WorkID) []WorkID {
	retired := make(map[WorkID]bool)
	for _, id := range replaced {
		retired[id] = true
	}
	leaves := []WorkID{next}
	for _, id := range current {
		if !retired[id] {
			leaves = append(leaves, id)
		}
	}
	return sortValues(leaves)
}
