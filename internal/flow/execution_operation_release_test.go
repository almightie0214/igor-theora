package flow

import (
	"crypto/sha256"
	"errors"
	"testing"
)

func TestExecutionOperationRestartPreservesHistoryWithoutOccupancy(t *testing.T) {
	for _, state := range []string{"active", "unknown"} {
		t.Run(state, func(t *testing.T) {
			r, _, c := operationFixture(t)
			q := claimOperation(t, r, c)
			reserveOperation(t, r, q, "process-original", "repo")
			if state == "unknown" {
				if err := r.SettleExecutionOperation(t.Context(), q, "process-original", false); err != nil {
					t.Fatal(err)
				}
			}
			r = reopenOperationRuntime(t, r)
			approveClaimFixture(t, r, q.Project)
			c.CommandID = "after-native-startup-barrier"
			current := claimOperation(t, r, c)
			if current.RunID == q.RunID {
				t.Fatal("old execution identity reused")
			}
			reserveOperation(t, r, current, "new-process", "repo")
			source := readOperationSource(t, r, q, "process-original")
			if source.Operation.State != state || source.Request.RunID != q.RunID {
				t.Fatal("old uncertain history changed", source)
			}
			if ok, err := r.ReserveExecutionOperation(t.Context(), q, "process-original", "repo"); ok || !errors.Is(err, ErrStaleRun) {
				t.Fatal("old execution replayed", ok, err)
			}
			if err := r.ValidateExecutionOperationRecovery(t.Context(), source, q.Resources); err == nil {
				t.Fatal("old effect regained authority after successor")
			}
		})
	}
}
func reserveOperation(t *testing.T, r Root, q ExecutionRequest, id, key string) {
	t.Helper()
	if ok, err := r.ReserveExecutionOperation(t.Context(), q, id, key); !ok || err != nil {
		t.Fatal("reserve", id, ok, err)
	}
}

func TestExecutionOperationLocalReleaseAllowsNewProcess(t *testing.T) {
	r, _, c := operationFixture(t)
	q := claimOperation(t, r, c)
	reserveOperation(t, r, q, "process-original", "repo")
	r = reopenOperationRuntime(t, r)
	approveClaimFixture(t, r, q.Project)
	c.CommandID = "observe-cleanup"
	command := releaseOperationCommand(q, "process-original", "repo")
	if err := r.ReleaseExecutionOperationResources(t.Context(), command); err != nil {
		t.Fatal(err)
	}
	current := claimOperation(t, r, c)
	if err := r.ValidateExecutionOperationAvailable(t.Context(), current, "repo"); err != nil {
		t.Fatal("local cleanup retained file fence", err)
	}
	for _, id := range []string{"process-new-identity", "gate"} {
		if err := r.ValidateExecutionProcessAvailable(t.Context(), current, id, "repo"); err != nil {
			t.Fatal("released writer retained process fence", id, err)
		}
		reserveOperation(t, r, current, id, "repo")
		if err := r.SettleExecutionOperation(t.Context(), current, id, true); err != nil {
			t.Fatal(err)
		}
	}
	// The current claim can belong to a different Run. Replay identity includes
	// the original Run, whose old claim must not regain execution authority.
	if ok, err := r.ReserveExecutionOperation(t.Context(), q, "process-original", "repo"); ok || !errors.Is(err, ErrStaleRun) {
		t.Fatal("original stale claim replayed", ok, err)
	}
	reserveOperation(t, r, current, "file-next", "repo")
	assertReleasedOperationHistory(t, r, q, command)
	if err := r.SettleExecutionOperation(t.Context(), current, "file-next", true); err != nil {
		t.Fatal(err)
	}
	confirmation := ConfirmExecutionOperationCommand{Project: q.Project, CommandID: "confirm-after-cleanup", RunID: q.RunID,
		Operation: ExecutionOperation{ID: command.OperationID, Key: command.Key, State: "unknown"}, Receipt: sha256.Sum256([]byte("later conclusive result"))}
	if _, err := r.ConfirmExecutionOperation(t.Context(), confirmation); err != nil {
		t.Fatal("cleanup prevented later settlement", err)
	}
	reserveOperation(t, r, current, "process-after-confirmation", "repo")
}

func TestReleasedProcessExactIdentityCannotReplayWithLiveClaim(t *testing.T) {
	r, _, c := operationFixture(t)
	q := claimOperation(t, r, c)
	reserveOperation(t, r, q, "process-original", "repo")
	if err := r.ReleaseExecutionOperationResources(t.Context(), releaseOperationCommand(q, "process-original", "repo")); err != nil {
		t.Fatal(err)
	}
	if ok, err := r.ReserveExecutionOperation(t.Context(), q, "process-original", "repo"); ok || !errors.Is(err, ErrOperationReplayed) {
		t.Fatal("released exact original identity replayed with live claim", ok, err)
	}
	reserveOperation(t, r, q, "process-distinct", "repo")
}

func releaseOperationCommand(q ExecutionRequest, id, key string) ReleaseExecutionOperationResourcesCommand {
	return ReleaseExecutionOperationResourcesCommand{Request: q, CommandID: "cleanup-" + id, OperationID: id, Key: key,
		Receipt: sha256.Sum256([]byte("trusted original Studio cleanup receipt"))}
}

func assertReleasedOperationHistory(t *testing.T, r Root, q ExecutionRequest, command ReleaseExecutionOperationResourcesCommand) {
	t.Helper()
	pending, err := r.PendingExecutionOperations(t.Context(), q.Project)
	if err != nil || len(pending) != 2 {
		t.Fatal("historical unknown was hidden", pending, err)
	}
	source := readOperationSource(t, r, q, command.OperationID)
	if source.Operation.State != "unknown" || source.Request.RunID != q.RunID {
		t.Fatal("original uncertainty replaced", source.Operation)
	}
	if err := r.ReleaseExecutionOperationResources(t.Context(), command); err != nil {
		t.Fatal("late duplicate cleanup failed", err)
	}
	if ok, err := r.ReserveExecutionOperation(t.Context(), source.Request, command.OperationID, command.Key); ok || !errors.Is(err, ErrStaleRun) {
		t.Fatal("old claim regained authority", ok, err)
	}
}
