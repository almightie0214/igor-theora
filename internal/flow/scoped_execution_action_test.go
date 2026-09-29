package flow

import (
	"crypto/sha256"
	"testing"
)

func TestExecutionTargetActionIgnoresCompletedHistory(t *testing.T) {
	done := ScopeTaskRef{Goal: "goal", Task: "done"}
	fresh := ScopeTaskRef{Goal: "goal", Task: "fresh"}
	lifecycles := map[ScopeTaskRef]TaskLifecycle{done: TaskCompleted, fresh: TaskRegistered}
	runs := []ExecutionTargetRun{{Ref: done, Run: "old", Reason: "cancelled", EffectState: "settled"}}
	action, reason, _ := executionTargetAction(ExecutionTarget{Kind: TargetGoal, Project: "project", Goal: "goal"}, false, nil, lifecycles, runs, nil)
	if action != "start" || reason != "scope_required" {
		t.Fatal(action, reason)
	}
}

func TestExecutionTargetActionSuppressesSiblingDuringCurrentExecution(t *testing.T) {
	current := ScopeTaskRef{Goal: "goal", Task: "current"}
	sibling := ScopeTaskRef{Goal: "goal", Task: "sibling"}
	lifecycles := map[ScopeTaskRef]TaskLifecycle{current: TaskRunning, sibling: TaskRegistered}
	action, reason, through := executionTargetAction(ExecutionTarget{Kind: TargetTask, Project: "project", Goal: sibling.Goal, Task: sibling.Task}, true, []ScopeTaskRef{current}, lifecycles, nil, nil)
	if action != "none" || reason != "project_execution_active" || through {
		t.Fatal(action, reason, through)
	}
}

func TestContinuationReceiptRejectsMismatchedIdentity(t *testing.T) {
	valid := ContinuationReceipt{Run: "run", AgentRun: "agent", ManifestDigest: [32]byte{1}, Workspace: "workspace", CheckpointDigest: [32]byte{2}}
	candidate := executionStartCandidate{Source: ExecutionStartSource{Run: "run"}, Result: SettleCommand{AgentRun: "agent", ManifestDigest: [32]byte{1}}, CheckpointDigest: [32]byte{2}}
	if !validContinuationReceipt(valid, candidate) {
		t.Fatal("valid receipt rejected")
	}
	cases := []ContinuationReceipt{
		{Run: "other", AgentRun: "agent", ManifestDigest: [32]byte{1}, Workspace: "workspace", CheckpointDigest: [32]byte{2}},
		{Run: "run", ManifestDigest: [32]byte{1}, Workspace: "workspace", CheckpointDigest: [32]byte{2}},
		{Run: "run", AgentRun: "agent", Workspace: "workspace", CheckpointDigest: [32]byte{2}},
		{Run: "run", AgentRun: "agent", ManifestDigest: [32]byte{1}, CheckpointDigest: [32]byte{2}},
		{Run: "run", AgentRun: "agent", ManifestDigest: [32]byte{1}, Workspace: "workspace"},
	}
	for _, receipt := range cases {
		if validContinuationReceipt(receipt, candidate) {
			t.Fatal("mismatched receipt accepted", receipt)
		}
	}
	candidate.CheckpointDigest = sha256.Sum256([]byte("different"))
	if validContinuationReceipt(valid, candidate) {
		t.Fatal("stale checkpoint receipt accepted")
	}
	candidate.CheckpointDigest = [32]byte{2}
	candidate.Result.AgentRun = "other-agent"
	if validContinuationReceipt(valid, candidate) {
		t.Fatal("wrong AgentRun receipt accepted")
	}
	candidate.Result.AgentRun = "agent"
	candidate.Result.ManifestDigest = [32]byte{3}
	if validContinuationReceipt(valid, candidate) {
		t.Fatal("wrong manifest receipt accepted")
	}
}
