package flow

import (
	"crypto/sha256"
	"sort"
)

// ScopePreviewRequest is a draft, not a command or admission token. Resources
// follow Claim's trusted-adapter contract; nil means a resource-free executor.
// An explicit map must cover every included dependency-ready Node's Goal/Node.
type ScopePreviewRequest struct {
	Project   ProjectKey
	Selection ExecutionScopeSelection
	Resources map[GoalID]map[NodeID]ExecutionResources
}

type ScopeGraphRevision struct {
	Goal  GoalID
	Graph GraphRevision
}

type ScopeChange struct {
	Kind     string
	Added    []ScopeTaskRef
	Removed  []ScopeTaskRef
	Retained []ScopeTaskRef
}

type ScopePreviewNode struct {
	Ref             ScopeTaskRef
	Node            NodeID
	State           NodeState
	Reasons         []DecisionReason
	Evidence        NodeRuntimeEvidence
	DependencyReady bool
}

type ScopeExistingRun struct {
	Ref       ScopeTaskRef
	Graph     GraphRevision
	Node      NodeID
	Run       string
	State     string
	SlotState string
	Included  bool
}

type ScopeParallelPair struct{ Left, Right ScopeTaskRef }

type ExecutionScopePreview struct {
	Decision        ExecutionScopeDecision
	Selection       ExecutionScopeSelection
	Graphs          []ScopeGraphRevision
	ScopeRevision   uint64
	Control         ExecutionControlReceipt
	Policy          ExecutionPolicyReceipt
	CandidateDigest [32]byte
	Change          ScopeChange
	ExistingRuns    []ScopeExistingRun
	Nodes           []ScopePreviewNode
	Parallel        []ScopeParallelPair
	ClaimCandidates []ScopePreviewNode
	Observation     DecisionObservation
}

// scopePreviewSnapshot is loaded under one owner transaction. Active scope
// revision/membership come from durable approval, never from a caller.
type scopePreviewSnapshot struct {
	Goals            []RuntimeQuery
	Graphs           []ScopeGraphRevision
	Observation      DecisionObservation
	Revision         uint64
	Control          ExecutionControlReceipt
	Policy           ExecutionPolicyReceipt
	ProjectAvailable int
	Members          []ScopeTaskRef
	Runs             []ScopeExistingRun
}

func buildScopePreview(request ScopePreviewRequest, s scopePreviewSnapshot) (ExecutionScopePreview, error) {
	var snapshots []DecisionSnapshot
	for _, g := range s.Goals {
		snapshots = append(snapshots, g.Snapshot)
	}
	d, err := DecideExecutionScope(request.Project, snapshots, request.Selection)
	if err != nil {
		return ExecutionScopePreview{}, err
	}
	p := ExecutionScopePreview{Decision: d, Selection: canonicalScopeSelection(request.Selection), ScopeRevision: s.Revision, Control: s.Control, Policy: s.Policy, Observation: s.Observation}
	members := make(map[ScopeTaskRef]bool)
	for _, task := range d.Required {
		members[task.Ref] = true
	}
	p.Change = scopeChange(s.Revision, s.Members, members)
	p.Graphs = append([]ScopeGraphRevision(nil), s.Graphs...)
	p.ExistingRuns = append([]ScopeExistingRun(nil), s.Runs...)
	for i := range p.ExistingRuns {
		p.ExistingRuns[i].Included = members[p.ExistingRuns[i].Ref]
	}
	index, _, err := indexScopeSnapshots(request.Project, snapshots)
	if err != nil {
		return ExecutionScopePreview{}, err
	}
	p.Parallel = scopeParallelPairs(members, index)
	p.CandidateDigest = scopePreviewDigest(p, s, request.Resources)
	return p, nil
}

func canonicalScopeSelection(s ExecutionScopeSelection) ExecutionScopeSelection {
	goals := make(map[GoalID]bool)
	for _, goal := range s.Goals {
		goals[goal] = true
	}
	s.Goals = nil
	for goal := range goals {
		s.Goals = append(s.Goals, goal)
	}
	sort.Slice(s.Goals, func(i, j int) bool { return s.Goals[i] < s.Goals[j] })
	refs := make(map[ScopeTaskRef]bool)
	for _, ref := range s.Endpoints {
		refs[ref] = true
	}
	s.Endpoints = sortedScopeRefs(refs)
	return s
}

func scopeChange(revision uint64, previous []ScopeTaskRef, members map[ScopeTaskRef]bool) ScopeChange {
	change := ScopeChange{Kind: "add"}
	if revision > 0 {
		change.Kind = "replace"
	}
	old := make(map[ScopeTaskRef]bool)
	for _, ref := range previous {
		old[ref] = true
	}
	for _, ref := range sortedScopeRefs(members) {
		if old[ref] {
			change.Retained = append(change.Retained, ref)
		} else {
			change.Added = append(change.Added, ref)
		}
	}
	for _, ref := range sortedScopeRefs(old) {
		if !members[ref] {
			change.Removed = append(change.Removed, ref)
		}
	}
	return change
}

func scopeParallelPairs(members map[ScopeTaskRef]bool, index map[ScopeTaskRef]scopeTask) []ScopeParallelPair {
	refs := sortedScopeRefs(members)
	ancestors := make(map[ScopeTaskRef]map[ScopeTaskRef]bool)
	for _, ref := range refs {
		ancestors[ref] = scopeAncestors(index[ref].parents, index)
	}
	var pairs []ScopeParallelPair
	for i, left := range refs {
		for _, right := range refs[i+1:] {
			if !ancestors[left][right] && !ancestors[right][left] {
				pairs = append(pairs, ScopeParallelPair{Left: left, Right: right})
			}
		}
	}
	return pairs
}

// The digest deliberately excludes global/Project capacity, policy attribution,
// physical lease occupancy, observed retry time and claim ordering. Policy approval
// presence and budget limits are semantic fences, not a refill authorization.
// Definitions, durable recovery evidence, accepted inputs and Run identities remain
// semantic fences. JSON string-key maps have
// deterministic encoding; all set-like slices are canonicalized before hashing.
func scopePreviewDigest(p ExecutionScopePreview, s scopePreviewSnapshot, resources map[GoalID]map[NodeID]ExecutionResources) [32]byte {
	type semanticNode struct {
		Node       NodeID
		Snapshot   NodeSnapshot
		Reasons    []DecisionReason
		RetryCount int
		RetryDelay int64
		LatestRun  string
		RunState   string
	}
	type semanticGoal struct {
		Bundle GoalBundle
		Nodes  []semanticNode
	}
	var goals []semanticGoal
	for _, g := range s.Goals {
		goal := semanticGoal{Bundle: canonicalBundle(g.Snapshot.Bundle)}
		for id, n := range g.Snapshot.Nodes {
			n.RetryNotBefore = 0
			e := g.Nodes[id]
			goal.Nodes = append(goal.Nodes, semanticNode{id, n, sortValues(e.Reasons), e.RetryCount, int64(e.RetryDelay), e.LatestRun, e.RunState})
		}
		sort.Slice(goal.Nodes, func(i, j int) bool { return goal.Nodes[i].Node < goal.Nodes[j].Node })
		goals = append(goals, goal)
	}
	sort.Slice(goals, func(i, j int) bool { return goals[i].Bundle.ID < goals[j].Bundle.ID })
	runs := append([]ScopeExistingRun(nil), p.ExistingRuns...)
	for i := range runs {
		runs[i].SlotState = ""
	}
	return sha256.Sum256(canonicalJSON(struct {
		Domain         string
		Project        ProjectKey
		Selection      ExecutionScopeSelection
		Revision       uint64
		Control        ExecutionControlReceipt
		Change         ScopeChange
		Goals          []semanticGoal
		Graphs         []ScopeGraphRevision
		Runs           []ScopeExistingRun
		Resources      map[GoalID]map[NodeID]ExecutionResources
		PolicyApproved bool
		Budget         ExecutionBudget
	}{"scope-preview", p.Decision.Project, p.Selection, p.ScopeRevision, p.Control, p.Change, goals, sortValues(s.Graphs), sortValues(runs), resources, s.Policy.Revision != 0, s.Policy.Limits.Budget}))
}
