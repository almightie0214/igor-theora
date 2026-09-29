package flow

import (
	"errors"
	"testing"
)

func TestStoppedSnapshotPreservesWithoutRestartOrCompletion(t *testing.T) {
	r, _, command := operationFixture(t)
	q := claimOperation(t, r, command)
	target := ExecutionTarget{Kind: TargetTask, Project: q.Project, Goal: q.Goal, Task: q.Task}
	snapshot := StoppedSnapshotCommand{Request: q, CommandID: "stop-snapshot", StopTarget: target, StopGeneration: 1, Path: q.Resources.WritePaths[0], Repository: "repo", StoppedWriterEvidence: "studio:joined-writers"}
	if _, err := r.ReserveStoppedSnapshot(t.Context(), snapshot); !errors.Is(err, ErrExecutionStartStale) {
		t.Fatal("snapshot without stop", err)
	}
	stop, err := r.StopExecution(t.Context(), claimFixtureCaller(q.Project), StopExecutionCommand{Target: target, CommandID: "stop", Reason: "user requested stop"})
	if err != nil {
		t.Fatal(err)
	}
	snapshot.StopGeneration = stop.Generation
	permit, err := r.ReserveStoppedSnapshot(t.Context(), snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.ValidateStoppedSnapshot(t.Context(), permit); err != nil {
		t.Fatal(err)
	}
	if err = r.ValidateExecutionOperation(t.Context(), q, permit.Operation.ID, "repo"); !errors.Is(err, ErrExecutionHeld) {
		t.Fatal("snapshot revived ordinary execution", err)
	}
	forged := permit
	forged.Command.Path = t.TempDir()
	if err = r.ValidateStoppedSnapshot(t.Context(), forged); err == nil {
		t.Fatal("snapshot escaped retained path")
	}
	if err = r.SettleStoppedSnapshot(t.Context(), permit, [32]byte{}); err != nil {
		t.Fatal(err)
	}
	if err = r.ValidateStoppedSnapshot(t.Context(), permit); err != nil {
		t.Fatal("ambiguous preservation lost recovery authority", err)
	}
	if err = r.SettleStoppedSnapshot(t.Context(), permit, [32]byte{1}); err != nil {
		t.Fatal(err)
	}
	if err = r.SettleStoppedSnapshot(t.Context(), permit, [32]byte{1}); err != nil {
		t.Fatal("preservation replay", err)
	}
	if err = r.SettleStoppedSnapshot(t.Context(), permit, [32]byte{2}); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal("preservation evidence rebound", err)
	}
	if err = r.ValidateStoppedSnapshot(t.Context(), permit); !errors.Is(err, ErrOperationReplayed) {
		t.Fatal("completed preservation authorized another effect", err)
	}
	workflow, err := r.QueryCurrentWorkflow(t.Context(), q.Project, q.Task)
	if err != nil || workflow.LastCheckpoint != "" {
		t.Fatal("snapshot advanced completion", workflow, err)
	}
}
