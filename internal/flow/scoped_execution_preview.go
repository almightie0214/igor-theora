package flow

import (
	"context"
	"database/sql"
	"slices"
)

type executionStartMembership struct {
	members                             []ScopeTaskRef
	exists, completed, waiting, running bool
}

func buildExecutionStartPreview(ctx context.Context, tx *sql.Tx, request ExecutionStartPreviewRequest, rt *runtimeState) (ExecutionStartPreview, error) {
	snapshot, index, goals, err := executionStartSnapshot(ctx, tx, request, rt)
	if err != nil {
		return ExecutionStartPreview{}, err
	}
	membership := startTargetMembership(request, index, goals)
	if !membership.exists {
		return ExecutionStartPreview{}, ErrNotFound
	}
	hold, err := loadExecutionHold(ctx, tx, request.Target)
	if err != nil {
		return ExecutionStartPreview{}, err
	}
	holds, err := loadEffectiveExecutionHolds(ctx, tx, request.Target)
	if err != nil {
		return ExecutionStartPreview{}, err
	}
	holds = slices.DeleteFunc(holds, func(blocker ExecutionTarget) bool { return blocker == request.Target })
	preview := ExecutionStartPreview{
		Target: request.Target, Mode: request.Mode, HoldGeneration: hold.Generation,
		ScopeRevision: snapshot.Revision, Graphs: sortValues(snapshot.Graphs), Members: membership.members,
		Added: addedStartMembers(snapshot.Members, membership.members), HoldBlockers: holds,
	}
	preview.Blockers = executionStartBlockers(len(holds) != 0, snapshot.Control.Paused, membership.waiting)
	preview.Disposition = executionStartDisposition(request.Target, len(index), membership, preview.Blockers)
	_, current, err := currentExecutionScope(ctx, tx, request.Target.Project)
	if err != nil {
		return ExecutionStartPreview{}, err
	}
	preview.Disposition = executionStartCurrentDisposition(preview.Disposition, current, hold.Active, startHasInterruptedWork(index, membership.members))
	if current && membership.running && !hold.Active {
		preview.Disposition = StartAlreadyRunning
	}
	preview.Digest = commandDigest("execution_start_preview", preview)
	return preview, nil
}

// A held or interrupted target requires a real Start command, even while a
// sibling keeps the project scope active. Terminal observations stay read-only.
func executionStartCurrentDisposition(disposition string, current, held, interrupted bool) string {
	if disposition == StartEmpty || disposition == StartCompleted {
		return disposition
	}
	if !current || held || interrupted {
		if disposition == StartAlreadyRunning {
			return StartAccepted
		}
		return disposition
	}
	return StartAlreadyRunning
}

func executionStartSnapshot(ctx context.Context, tx *sql.Tx, request ExecutionStartPreviewRequest, rt *runtimeState) (scopePreviewSnapshot, map[ScopeTaskRef]scopeTask, map[GoalID]bool, error) {
	selection := ExecutionScopeSelection{Mode: ScopeProject}
	if request.Target.Kind != TargetProject {
		selection = ExecutionScopeSelection{Mode: ScopeGoals, Goals: []GoalID{request.Target.Goal}}
	}
	snapshot, err := loadScopePreviewSnapshot(ctx, tx, request.Target.Project, selection, rt)
	if err != nil {
		return snapshot, nil, nil, err
	}
	decisions := make([]DecisionSnapshot, 0, len(snapshot.Goals))
	for _, goal := range snapshot.Goals {
		decisions = append(decisions, goal.Snapshot)
	}
	index, goals, err := indexScopeSnapshots(request.Target.Project, decisions)
	return snapshot, index, goals, err
}

func addedStartMembers(previous, members []ScopeTaskRef) []ScopeTaskRef {
	approved := make(map[ScopeTaskRef]bool, len(previous))
	for _, ref := range previous {
		approved[ref] = true
	}
	var added []ScopeTaskRef
	for _, ref := range members {
		if !approved[ref] {
			added = append(added, ref)
		}
	}
	return added
}

func executionStartBlockers(held, paused, waiting bool) []string {
	var blockers []string
	if held {
		blockers = append(blockers, "execution_held")
	}
	if paused {
		blockers = append(blockers, "execution_paused")
	}
	if waiting {
		blockers = append(blockers, "waiting_dependency")
	}
	slices.Sort(blockers)
	return blockers
}

func executionStartDisposition(target ExecutionTarget, inventory int, membership executionStartMembership, blockers []string) string {
	switch {
	case target.Kind == TargetProject && inventory == 0:
		return StartEmpty
	case membership.completed:
		return StartCompleted
	case len(blockers) != 0:
		return StartAcceptedBlocked
	case membership.running:
		return StartAlreadyRunning
	default:
		return StartAccepted
	}
}

func startTargetMembership(request ExecutionStartPreviewRequest, index map[ScopeTaskRef]scopeTask, goals map[GoalID]bool) executionStartMembership {
	switch request.Target.Kind {
	case TargetProject:
		return startProjectMembership(index)
	case TargetGoal:
		return startGoalMembership(request.Target.Goal, index, goals[request.Target.Goal])
	case TargetTask:
		return startTaskMembership(request, index)
	default:
		return executionStartMembership{}
	}
}

func startProjectMembership(index map[ScopeTaskRef]scopeTask) executionStartMembership {
	result := startAggregateMembership("", index)
	result.exists = true
	result.completed = len(index) != 0 && len(result.members) == 0
	return result
}

func startGoalMembership(goal GoalID, index map[ScopeTaskRef]scopeTask, exists bool) executionStartMembership {
	result := startAggregateMembership(goal, index)
	result.exists = exists
	result.completed = exists && len(result.members) == 0
	return result
}

func startAggregateMembership(goal GoalID, index map[ScopeTaskRef]scopeTask) executionStartMembership {
	result := executionStartMembership{}
	set := make(map[ScopeTaskRef]bool)
	for ref, task := range index {
		if goal != "" && ref.Goal != goal {
			continue
		}
		if task.state != TaskSucceeded {
			set[ref] = true
		}
		result.running = result.running || len(scopeActiveRuns(task)) != 0
	}
	result.members = sortedScopeRefs(set)
	return result
}

func startTaskMembership(request ExecutionStartPreviewRequest, index map[ScopeTaskRef]scopeTask) executionStartMembership {
	ref := ScopeTaskRef{Goal: request.Target.Goal, Task: request.Target.Task}
	task, exists := index[ref]
	result := executionStartMembership{exists: exists}
	if !exists {
		return result
	}
	result.running = len(scopeActiveRuns(task)) != 0
	result.completed = task.state == TaskSucceeded
	set := make(map[ScopeTaskRef]bool)
	if !result.completed {
		set[ref] = true
	}
	for ancestor := range scopeAncestors(task.parents, index) {
		unfinished := index[ancestor].state != TaskSucceeded
		if request.Mode == StartThroughTask && unfinished {
			set[ancestor] = true
		}
		result.waiting = result.waiting || request.Mode == StartExact && unfinished
	}
	result.members = sortedScopeRefs(set)
	return result
}

// An active sibling does not absorb an explicit Start of stopped work in the
// same Task. The command still revalidates all owner effects and exact sources.
func startHasInterruptedWork(index map[ScopeTaskRef]scopeTask, members []ScopeTaskRef) bool {
	for _, ref := range members {
		t := index[ref]
		for _, u := range t.task.Workflow.Units {
			v := t.nodes[u.ID]
			if v.HasHistory && (v.State == WorkParked || v.State == WorkFailed) {
				return true
			}
		}
	}
	return false
}
