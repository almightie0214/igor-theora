package flow

func executionTargetAction(target ExecutionTarget, projectActive bool, members []ScopeTaskRef, lifecycles map[ScopeTaskRef]TaskLifecycle, runs []ExecutionTargetRun, continuations map[string]ContinuationReceipt) (action, reason string, through bool) {
	refs := executionTargetRefs(target, lifecycles)
	incomplete := incompleteExecutionRefs(refs, lifecycles)
	if len(refs) == 0 {
		return "none", StartEmpty, false
	}
	if len(incomplete) == 0 {
		return "none", StartCompleted, false
	}
	selected := containsExecutionRef(incomplete, members)
	if targetHasLifecycle(incomplete, lifecycles, TaskRunning) {
		return "stop", "running", false
	}
	if selected {
		return "none", "preparing", false
	}
	if projectActive {
		return "none", "project_execution_active", false
	}
	attempted, resumable := executionHistory(incomplete, runs, continuations)
	through = target.Kind == TargetTask
	if resumable {
		return "continue", "continuation_ready", through
	}
	if attempted {
		return "fresh_start", "fresh_start", through
	}
	return "start", "scope_required", through
}

func executionTargetRefs(target ExecutionTarget, lifecycles map[ScopeTaskRef]TaskLifecycle) []ScopeTaskRef {
	out := make([]ScopeTaskRef, 0, len(lifecycles))
	for ref := range lifecycles {
		if targetIncludes(target, ref) {
			out = append(out, ref)
		}
	}
	return sortedScopeRefs(func() map[ScopeTaskRef]bool {
		set := make(map[ScopeTaskRef]bool, len(out))
		for _, ref := range out {
			set[ref] = true
		}
		return set
	}())
}

func incompleteExecutionRefs(refs []ScopeTaskRef, lifecycles map[ScopeTaskRef]TaskLifecycle) []ScopeTaskRef {
	out := make([]ScopeTaskRef, 0, len(refs))
	for _, ref := range refs {
		if lifecycles[ref] != TaskCompleted {
			out = append(out, ref)
		}
	}
	return out
}

func containsExecutionRef(refs, members []ScopeTaskRef) bool {
	set := make(map[ScopeTaskRef]bool, len(members))
	for _, ref := range members {
		set[ref] = true
	}
	for _, ref := range refs {
		if set[ref] {
			return true
		}
	}
	return false
}

func targetHasLifecycle(refs []ScopeTaskRef, lifecycles map[ScopeTaskRef]TaskLifecycle, wanted TaskLifecycle) bool {
	for _, ref := range refs {
		if lifecycles[ref] == wanted {
			return true
		}
	}
	return false
}

func executionHistory(refs []ScopeTaskRef, runs []ExecutionTargetRun, continuations map[string]ContinuationReceipt) (attempted, resumable bool) {
	set := make(map[ScopeTaskRef]bool, len(refs))
	for _, ref := range refs {
		set[ref] = true
	}
	for _, run := range runs {
		if !set[run.Ref] {
			continue
		}
		attempted = true
		candidate := executionStartCandidate{Source: ExecutionStartSource{Run: run.Run}, Result: SettleCommand{AgentRun: run.AgentRun, ManifestDigest: run.ManifestDigest}, CheckpointDigest: run.CheckpointDigest}
		if run.EffectState == "settled" && (run.Reason == "cancelled" || RuntimeContinuationReason(run.Reason)) && validContinuationReceipt(continuations[run.Run], candidate) {
			resumable = true
		}
	}
	return attempted, resumable
}
