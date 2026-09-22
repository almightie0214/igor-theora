package flow

import (
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
)

var ErrDevelopmentExpansion = errors.New("invalid_development_expansion")

// DevelopmentTemplatePolicy is pinned with the graph, not selected by a result.
// MaxRounds includes round 1; the current stage contract is updated in place.
// RetryPolicy still controls attempts within a node, independently of this budget.
type DevelopmentTemplatePolicy struct {
	MaxRounds uint32
}

// DevelopmentExpansionNode is template topology/lineage, not a dispatchable Node.
// Stage refers to DevelopmentContract's ports. RunID and ResultDigest describe
// the source's active or accepted run. EffectState must be explicitly settled
// before replacing a pending/parked node, including nodes with no previous run.
// BranchID is the actual branch owner identity, preserved across its repair
// rounds. It is not a contract version or a selector for a different template.
type DevelopmentExpansionNode struct {
	ID           NodeID
	Stage        DevelopmentStage
	Round        uint32
	BranchID     string
	State        NodeState
	EffectState  string
	RunID        string
	ResultDigest [32]byte
}

// DevelopmentExpansionSnapshot is the complete current template control topology
// of one execution graph, including retired history and independent branches.
// Edges are control dependencies, not Artifact input bindings. The transaction
// owner must provide consistent ownership, state and effect observations.
type DevelopmentExpansionSnapshot struct {
	ReviewTriage    *DevelopmentTriagePolicy
	Revision        GraphRevision
	Template        DevelopmentTemplatePolicy
	Nodes           []DevelopmentExpansionNode
	Edges           []Edge
	CompletionNodes []NodeID
}

type DevelopmentExpansionRequest struct {
	Graph  DevelopmentExpansionSnapshot
	Source NodeID
	Result SettleCommand
}

// DevelopmentExpansionPlan is a pure semantic delta, never scheduler admission.
// The consumer must atomically settle ResultDigest's evidence, revalidate the
// expected revision AND snapshot digest, bind stage inputs, retire ReplaceNodes,
// and install completion/ready projections and an expansion receipt. Past runs
// and accepted results are not edited. No part may be applied independently.
// Identity excludes the observed revision so unrelated sibling CAS replanning
// preserves node IDs. SnapshotDigest includes policy, topology and observations.
type DevelopmentExpansionPlan struct {
	Triage           NodeID
	Identity         string
	Source           NodeID
	ResultDigest     [32]byte
	Template         DevelopmentTemplatePolicy
	ExpectedRevision GraphRevision
	SnapshotDigest   [32]byte
	NextRevision     uint64
	AddNodes         []DevelopmentExpansionNode
	AddEdges         []Edge
	ReplaceNodes     []NodeID
	ReplaceReason    string
	CompletionNodes  []NodeID
	TaskState        TaskState
	ParkReason       string
}

// PlanDevelopmentExpansion plans finding repairs and head_changed reprepare rounds.
// Conflict, exhausted rounds and ref confirmation remain evidence-linked parks. Fixed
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
	if source.State == NodeSucceeded && source.ResultDigest != digest {
		return DevelopmentExpansionPlan{}, ErrDevelopmentExpansion
	}
	identity := commandDigest("development_expansion", struct {
		Project  ProjectKey
		Graph    GraphID
		Source   NodeID
		Branch   string
		Result   [32]byte
		Template DevelopmentTemplatePolicy
	}{r.Result.Project, r.Graph.Revision.ID, r.Source, source.BranchID, digest, r.Graph.Template})
	p := DevelopmentExpansionPlan{
		Identity: hex.EncodeToString(identity[:]), Source: r.Source, ResultDigest: digest,
		Template: r.Graph.Template, ExpectedRevision: r.Graph.Revision,
		SnapshotDigest: developmentSnapshotDigest(r.Graph), NextRevision: r.Graph.Revision.Revision + 1,
		CompletionNodes: sortValues(r.Graph.CompletionNodes), TaskState: decision.TaskState, ParkReason: decision.ParkReason,
	}
	if r.Result.Outcome == string(DevelopmentHeadChanged) {
		return planIntegrationHeadChange(r, source, p)
	}
	if r.Result.Outcome != string(DevelopmentChangesRequested) && r.Result.Outcome != string(DevelopmentGateViolation) {
		if r.Result.Outcome == string(DevelopmentSubmitted) && (source.Stage == DevelopmentFix || source.Stage == DevelopmentImplement) && !developmentFinalizerSuccessor(r.Graph, nodes, source) {
			p.TaskState, p.ParkReason = TaskParked, "expansion_unavailable"
		}
		return p, nil
	}
	return planDevelopmentCorrection(r, nodes, source, p)
}

func planDevelopmentCorrection(r DevelopmentExpansionRequest, _ map[NodeID]DevelopmentExpansionNode, source DevelopmentExpansionNode, p DevelopmentExpansionPlan) (DevelopmentExpansionPlan, error) {
	if source.Round >= r.Graph.Template.MaxRounds {
		p.TaskState, p.ParkReason = TaskParked, "round_exhausted"
		return p, nil
	}
	if r.Graph.ReviewTriage == nil {
		return DevelopmentExpansionPlan{}, ErrDevelopmentExpansion
	}
	// The source result records evidence only. The semantic correction is
	// installed when this deterministic producer's sealed assignment settles.
	p.Triage = NodeID(p.Identity + "/triage")
	p.TaskState, p.ParkReason = TaskActive, ""
	p.CompletionNodes = sortValues(r.Graph.CompletionNodes)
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
	if source.State == NodeSucceeded && source.ResultDigest != digest {
		return DevelopmentExpansionPlan{}, ErrDevelopmentExpansion
	}
	identity := commandDigest("development_expansion", struct {
		Project  ProjectKey
		Graph    GraphID
		Source   NodeID
		Branch   string
		Result   [32]byte
		Template DevelopmentTemplatePolicy
	}{r.Result.Project, r.Graph.Revision.ID, r.Source, source.BranchID, digest, r.Graph.Template})
	p := DevelopmentExpansionPlan{Identity: hex.EncodeToString(identity[:]), Source: r.Source, ResultDigest: digest, Template: r.Graph.Template, ExpectedRevision: r.Graph.Revision, SnapshotDigest: developmentSnapshotDigest(r.Graph), NextRevision: r.Graph.Revision.Revision + 1, TaskState: TaskActive}
	return buildAcceptedDevelopmentCorrection(r.Graph, nodes, source, p)
}

func buildAcceptedDevelopmentCorrection(snapshot DevelopmentExpansionSnapshot, nodes map[NodeID]DevelopmentExpansionNode, source DevelopmentExpansionNode, p DevelopmentExpansionPlan) (DevelopmentExpansionPlan, error) {
	if source.Round >= snapshot.Template.MaxRounds {
		return DevelopmentExpansionPlan{}, ErrDevelopmentExpansion
	}
	replaced, err := developmentReplacement(snapshot, nodes, source.ID)
	if err != nil {
		return DevelopmentExpansionPlan{}, fmt.Errorf("replace accepted correction: %w", err)
	}
	p.ReplaceNodes, p.ReplaceReason = replaced, "template_replaced"
	p.AddNodes, p.AddEdges, err = developmentRound(p.Identity, source, DevelopmentFix)
	if err != nil {
		return DevelopmentExpansionPlan{}, err
	}
	if source.Stage == DevelopmentReview || source.Stage == DevelopmentGate {
		p.AddEdges = append([]Edge{{From: source.ID, To: p.AddNodes[0].ID, Kind: OnOutcome, Outcome: correctionOutcome(source.Stage)}}, p.AddEdges...)
	}
	p.CompletionNodes = developmentCompletion(snapshot.CompletionNodes, replaced, p.AddNodes[len(p.AddNodes)-1].ID)
	if err := validateDevelopmentDelta(snapshot, p); err != nil {
		return DevelopmentExpansionPlan{}, fmt.Errorf("validate accepted correction: %w", err)
	}
	return p, nil
}

func developmentSnapshotDigest(g DevelopmentExpansionSnapshot) [32]byte {
	g.Nodes = sortValues(g.Nodes)
	g.Edges = sortValues(g.Edges)
	g.CompletionNodes = sortValues(g.CompletionNodes)
	return commandDigest("development_snapshot", g)
}

func developmentRound(identity string, source DevelopmentExpansionNode, start DevelopmentStage) ([]DevelopmentExpansionNode, []Edge, error) {
	return developmentAttemptNodes(identity, source.Round+1, source.BranchID, start)
}

func developmentOperationalAttempt(identity string, round uint32, branchID string) ([]DevelopmentExpansionNode, []Edge, error) {
	return developmentAttemptNodes(identity, round, branchID, DevelopmentPrepare)
}

func developmentAttemptNodes(identity string, round uint32, branchID string, start DevelopmentStage) ([]DevelopmentExpansionNode, []Edge, error) {
	stages, outcomes, err := developmentWorkflowPath(start)
	if err != nil {
		return nil, nil, err
	}
	nodes := make([]DevelopmentExpansionNode, 0, len(stages))
	edges := make([]Edge, 0, len(stages)-1)
	for i, stage := range stages {
		id := NodeID(identity + "/" + string(stage))
		node := DevelopmentExpansionNode{ID: id, Stage: stage, Round: round, BranchID: branchID, State: NodePending, EffectState: "settled"}
		if i == len(stages)-1 {
			node.State = NodeParked
		}
		if i > 0 {
			edges = append(edges, Edge{From: nodes[i-1].ID, To: id, Kind: OnOutcome, Outcome: string(outcomes[i-1])})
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

func developmentCompletion(current, replaced []NodeID, next NodeID) []NodeID {
	retired := make(map[NodeID]bool)
	for _, id := range replaced {
		retired[id] = true
	}
	leaves := []NodeID{next}
	for _, id := range current {
		if !retired[id] {
			leaves = append(leaves, id)
		}
	}
	return sortValues(leaves)
}
