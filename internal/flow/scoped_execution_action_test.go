package flow

import (
	"testing"
)

func TestExecutionTargetActionIgnoresCompletedHistory(t *testing.T) {
	done := ScopeTaskRef{Goal: "goal", Task: "done"}
	fresh := ScopeTaskRef{Goal: "goal", Task: "fresh"}
	lifecycles := map[ScopeTaskRef]TaskLifecycle{done: TaskCompleted, fresh: TaskRegistered}
	runs := []ExecutionTargetRun{{Ref: done, Run: "old", Reason: "cancelled", EffectState: "settled"}}
	action, reason, _ := executionTargetAction(ExecutionTarget{Kind: TargetGoal, Project: "project", Goal: "goal"}, false, nil, lifecycles, runs)
	if action != "start" || reason != "scope_required" {
		t.Fatal(action, reason)
	}
}

func TestExecutionTargetActionSuppressesSiblingDuringCurrentExecution(t *testing.T) {
	current := ScopeTaskRef{Goal: "goal", Task: "current"}
	sibling := ScopeTaskRef{Goal: "goal", Task: "sibling"}
	lifecycles := map[ScopeTaskRef]TaskLifecycle{current: TaskRunning, sibling: TaskRegistered}
	action, reason, through := executionTargetAction(ExecutionTarget{Kind: TargetTask, Project: "project", Goal: sibling.Goal, Task: sibling.Task}, true, []ScopeTaskRef{current}, lifecycles, nil)
	if action != "none" || reason != "project_execution_active" || through {
		t.Fatal(action, reason, through)
	}
}

func TestSessionRecoveryRequiresCurrentWorkflow(t *testing.T) {
	candidate := executionStartCandidate{WorkflowRun: "workflow"}
	if !validSessionRecovery(SessionRecoveryEvidence{WorkflowRun: "workflow", Session: "session"}, candidate) {
		t.Fatal("portable Session rejected")
	}
	for _, evidence := range []SessionRecoveryEvidence{{WorkflowRun: "other", Session: "session"}, {Session: "session"}, {WorkflowRun: "workflow"}} {
		if validSessionRecovery(evidence, candidate) {
			t.Fatal("invalid Session binding accepted", evidence)
		}
	}
}
