package flow

import "sort"

type ExecutionScopeMode string

const (
	ScopeProject      ExecutionScopeMode = "project"
	ScopeGoals        ExecutionScopeMode = "goals"
	ScopeThroughTasks ExecutionScopeMode = "through_tasks"
)

// ScopeTaskRef is a stable identity within the decision's Project, never a UI key.
type ScopeTaskRef struct {
	Goal GoalID
	Task TaskID
}

type ExecutionScopeSelection struct {
	Mode      ExecutionScopeMode
	Goals     []GoalID
	Endpoints []ScopeTaskRef
}

type ScopeEndpointMode string

const (
	ScopeUntil           ScopeEndpointMode = "until"
	ScopeOnly            ScopeEndpointMode = "only"
	ScopeAlreadyComplete ScopeEndpointMode = "already_complete"
)

type ScopeEndpointDecision struct {
	Ref  ScopeTaskRef
	Mode ScopeEndpointMode
}

type ScopeRunEvidence struct {
	WorkUnit WorkID
	Run      string
}

type ScopeRequiredTask struct {
	Ref         ScopeTaskRef
	WorkflowRun string
	State       TaskState
	Automatic   bool
	ActiveRuns  []ScopeRunEvidence
}

// ScopeCompletion retains all successful WorkUnit receipts and their accepted outputs,
// not just a historical Task state or one arbitrarily chosen completion WorkUnit.
type ScopeCompletion struct {
	Ref         ScopeTaskRef
	WorkflowRun string
	Units       map[WorkID]WorkSnapshot
}

type ExecutionScopeDecision struct {
	Project   ProjectKey
	Targets   []ScopeTaskRef
	Required  []ScopeRequiredTask
	Reused    []ScopeCompletion
	Endpoints []ScopeEndpointDecision
}

type scopeTask struct {
	ref     ScopeTaskRef
	task    Task
	nodes   map[WorkID]WorkSnapshot
	state   TaskState
	parents []ScopeTaskRef
}

// DecideExecutionScope is pure membership calculation, not preview approval or
// claim authority. snapshots must be the complete admitted current Project
// inventory from one owner read snapshot (no drafts/canceled/superseded work).
// DecisionSnapshot's accepted projections must already be fenced to current
// revision/input by storage, exactly as for DecideFrontier; historical runs must
// not be substituted. No capacity, lifecycle, Run or reservation is changed.
func DecideExecutionScope(project ProjectKey, snapshots []DecisionSnapshot, selection ExecutionScopeSelection) (ExecutionScopeDecision, error) {
	index, goals, err := indexScopeSnapshots(project, snapshots)
	if err != nil {
		return ExecutionScopeDecision{}, err
	}
	targets, err := selectScopeTargets(selection, index, goals)
	if err != nil {
		return ExecutionScopeDecision{}, err
	}
	selected := make(map[ScopeTaskRef]bool)
	for _, ref := range targets {
		selected[ref] = true
	}
	closure := scopeAncestors(targets, index)
	out := ExecutionScopeDecision{Project: project, Targets: targets}
	for _, ref := range sortedScopeRefs(closure) {
		t := index[ref]
		if t.state == TaskSucceeded {
			out.Reused = append(out.Reused, scopeCompletion(t))
			continue
		}
		out.Required = append(out.Required, ScopeRequiredTask{
			Ref: ref, WorkflowRun: t.task.Workflow.WorkflowRun, State: t.state,
			Automatic: !selected[ref], ActiveRuns: scopeActiveRuns(t),
		})
	}
	if selection.Mode == ScopeThroughTasks {
		for _, ref := range targets {
			out.Endpoints = append(out.Endpoints, ScopeEndpointDecision{Ref: ref, Mode: scopeEndpointMode(ref, index)})
		}
	}
	return out, nil
}

func scopeAncestors(targets []ScopeTaskRef, index map[ScopeTaskRef]scopeTask) map[ScopeTaskRef]bool {
	seen := make(map[ScopeTaskRef]bool)
	pending := append([]ScopeTaskRef(nil), targets...)
	for len(pending) > 0 {
		ref := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if seen[ref] {
			continue
		}
		seen[ref] = true
		pending = append(pending, index[ref].parents...)
	}
	return seen
}

func scopeEndpointMode(ref ScopeTaskRef, index map[ScopeTaskRef]scopeTask) ScopeEndpointMode {
	if index[ref].state == TaskSucceeded {
		return ScopeAlreadyComplete
	}
	for ancestor := range scopeAncestors(index[ref].parents, index) {
		if index[ancestor].state != TaskSucceeded {
			return ScopeUntil
		}
	}
	return ScopeOnly
}

func scopeActiveRuns(t scopeTask) []ScopeRunEvidence {
	var runs []ScopeRunEvidence
	for _, node := range t.task.Workflow.Units {
		if run := t.nodes[node.ID].ActiveRun; run != "" {
			runs = append(runs, ScopeRunEvidence{WorkUnit: node.ID, Run: run})
		}
	}
	sort.Slice(runs, func(i, j int) bool { return runs[i].WorkUnit < runs[j].WorkUnit })
	return runs
}

func scopeCompletion(t scopeTask) ScopeCompletion {
	out := ScopeCompletion{Ref: t.ref, WorkflowRun: t.task.Workflow.WorkflowRun, Units: make(map[WorkID]WorkSnapshot)}
	for _, node := range t.task.Workflow.Units {
		n := t.nodes[node.ID]
		if n.State != WorkSucceeded {
			continue
		}
		outputs := make(map[string]ArtifactBinding, len(n.Outputs))
		for key, value := range n.Outputs {
			outputs[key] = value
		}
		n.Outputs = outputs
		out.Units[node.ID] = n
	}
	return out
}

func sortedScopeRefs(refs map[ScopeTaskRef]bool) []ScopeTaskRef {
	var out []ScopeTaskRef
	for ref := range refs {
		out = append(out, ref)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Goal != out[j].Goal {
			return out[i].Goal < out[j].Goal
		}
		return out[i].Task < out[j].Task
	})
	return out
}
