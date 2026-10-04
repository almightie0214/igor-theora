package flow

import (
	"crypto/sha256"
	"errors"
	"testing"
)

func TestExecutionOperationUnknownTakeoverKeepsMutationFence(t *testing.T) {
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
			c.CommandID = "observe-unknown"
			blocked, err := r.Claim(t.Context(), c)
			if err != nil || blocked.Request != nil || blocked.Reason != "resource_wait" {
				t.Fatal("unknown native owner was redispatched", blocked, err)
			}
			source := readOperationSource(t, r, q, "process-original")
			if source.Request.RunID != q.RunID || source.Request.ClaimToken != q.ClaimToken || source.Operation.State != state {
				t.Fatal("original native owner or uncertainty was rewritten", source)
			}
			if err = r.ValidateExecutionOperationRecovery(t.Context(), source, q.Resources); err != nil {
				t.Fatal("original owner reconciliation was blocked", err)
			}
			independent := c
			independent.CommandID = "independent-native-sibling"
			resource := independent.Resources["n-b"]
			resource.OperationKeys = []string{"independent-repository"}
			independent.Resources["n-b"] = resource
			other, err := r.Claim(t.Context(), independent)
			if err != nil || other.Request == nil || other.Request.WorkUnit != "n-b" {
				t.Fatal("exact native fence blocked independent sibling", other, err)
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

func TestExecutionOperationLocalReleaseRetainsRemoteFence(t *testing.T) {
	r, _, c := operationFixture(t)
	q := claimOperation(t, r, c)
	reserveOperation(t, r, q, "process-original", "repo")
	r = reopenOperationRuntime(t, r)
	approveClaimFixture(t, r, q.Project)
	c.CommandID = "observe-cleanup"
	current := claimOperation(t, r, c)
	command := releaseOperationCommand(q, "process-original", "repo")
	if err := r.ReleaseExecutionOperationResources(t.Context(), command); err != nil {
		t.Fatal(err)
	}
	if err := r.ValidateExecutionOperationAvailable(t.Context(), current, "repo"); err != nil {
		t.Fatal("local cleanup retained file fence", err)
	}
	for _, id := range []string{"process-new-identity", "gate"} {
		if ok, err := r.ReserveExecutionOperation(t.Context(), current, id, "repo"); ok || !errors.Is(err, ErrOperationProtected) {
			t.Fatal("unknown remote effect replayed", id, ok, err)
		}
	}
	if err := r.ValidateExecutionProcessAvailable(t.Context(), current, "process-next", "repo"); !errors.Is(err, ErrOperationProtected) {
		t.Fatal("process preflight escaped remote fence", err)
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
	if source.Operation.State != "unknown" || source.Request.ClaimToken != q.ClaimToken {
		t.Fatal("original uncertainty replaced", source.Operation)
	}
	if err := r.ReleaseExecutionOperationResources(t.Context(), command); err != nil {
		t.Fatal("late duplicate cleanup failed", err)
	}
	if ok, err := r.ReserveExecutionOperation(t.Context(), source.Request, command.OperationID, command.Key); ok || !errors.Is(err, ErrStaleRun) {
		t.Fatal("old claim regained authority", ok, err)
	}
}
