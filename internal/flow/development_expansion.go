package flow

import (
	"encoding/hex"
	"errors"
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
		if r.Result.Outcome == string(DevelopmentFixed) && developmentFixedSuccessor(r.Graph, nodes, source) {
			p.TaskState, p.ParkReason = TaskActive, ""
		}
		return p, nil
	}
	if source.Round >= r.Graph.Template.MaxRounds {
		p.TaskState, p.ParkReason = TaskParked, "round_exhausted"
		return p, nil
	}
	replaced, err := developmentReplacement(r.Graph, nodes, r.Source)
	if err != nil {
		return DevelopmentExpansionPlan{}, err
	}
	p.ReplaceNodes, p.ReplaceReason = replaced, "template_replaced"
	p.TaskState, p.ParkReason = TaskActive, ""
	p.AddNodes, p.AddEdges = developmentRepairRound(p.Identity, source)
	if source.Stage == DevelopmentReview && r.Graph.ReviewTriage != nil {
		p.Triage = NodeID(p.Identity + "/triage")
	}
	p.CompletionNodes = developmentCompletion(r.Graph.CompletionNodes, replaced, p.AddNodes[len(p.AddNodes)-1].ID)
	if err := validateDevelopmentDelta(r.Graph, p); err != nil {
		return DevelopmentExpansionPlan{}, err
	}
	return p, nil
}

func developmentSnapshotDigest(g DevelopmentExpansionSnapshot) [32]byte {
	g.Nodes = sortValues(g.Nodes)
	g.Edges = sortValues(g.Edges)
	g.CompletionNodes = sortValues(g.CompletionNodes)
	return commandDigest("development_snapshot", g)
}

func developmentRepairRound(identity string, source DevelopmentExpansionNode) ([]DevelopmentExpansionNode, []Edge) {
	stages := []DevelopmentStage{DevelopmentFix, DevelopmentPrepare, DevelopmentGate, DevelopmentReview, DevelopmentPublish}
	outcomes := []DevelopmentOutcome{DevelopmentFixed, DevelopmentClean, DevelopmentGatePassed, DevelopmentReviewPassed}
	nodes := make([]DevelopmentExpansionNode, 0, len(stages))
	edges := make([]Edge, 0, len(stages))
	previous := source.ID
	for i, stage := range stages {
		id := NodeID(identity + "/" + string(stage))
		node := DevelopmentExpansionNode{ID: id, Stage: stage, Round: source.Round + 1, BranchID: source.BranchID, State: NodePending, EffectState: "settled"}
		if stage == DevelopmentPublish {
			node.State = NodeParked
		}
		edge := Edge{From: previous, To: id, Kind: OnOutcome}
		if i == 0 {
			edge.Outcome = string(DevelopmentChangesRequested)
			if source.Stage == DevelopmentGate {
				edge.Outcome = string(DevelopmentGateViolation)
			}
		} else {
			edge.Outcome = string(outcomes[i-1])
		}
		nodes, edges = append(nodes, node), append(edges, edge)
		previous = id
	}
	return nodes, edges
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
