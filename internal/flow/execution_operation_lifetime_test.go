package flow

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"testing"
)

func TestJoinedUnknownOperationReleasesOnlyItsLiveWriter(t *testing.T) {
	r, _, c := operationFixture(t)
	original := claimOperation(t, r, c)
	c.CommandID = "next-executor"
	next := claimOperation(t, r, c)
	reserveOperation(t, r, original, "process-original", "repo")
	if err := r.SettleExecutionOperation(t.Context(), original, "process-original", false); err != nil {
		t.Fatal(err)
	}
	reserveOperation(t, r, next, "process-next", "repo")
	source := readOperationSource(t, r, original, "process-original")
	if source.Operation.State != "unknown" {
		t.Fatal("unknown outcome was rewritten", source.Operation)
	}
	receipt := ConfirmExecutionOperationCommand{Project: original.Project, RunID: original.RunID, CommandID: "late-original", Operation: source.Operation, Receipt: sha256.Sum256([]byte("exact original joined receipt")), Source: &source}
	if _, err := r.ConfirmExecutionOperation(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if err := r.ValidateExecutionOperation(t.Context(), next, "process-next", "repo"); err != nil {
		t.Fatal("late original receipt released successor", err)
	}
	if ok, err := r.ReserveExecutionOperation(t.Context(), original, "process-original", "repo"); ok || !errors.Is(err, ErrOperationReplayed) {
		t.Fatal("original call replayed", ok, err)
	}
}

func TestStoppedAuthorityDoesNotReleaseUnjoinedOperation(t *testing.T) {
	r, _, c := operationFixture(t)
	original := claimOperation(t, r, c)
	c.CommandID = "next-executor"
	next := claimOperation(t, r, c)
	reserveOperation(t, r, original, "process-original", "repo")
	// A local fixture isolates authority withdrawal from physical joining.
	if _, err := r.store.db.Exec("UPDATE flow_work_progress SET state='pending' WHERE project=? AND current_execution=?", original.Project, original.RunID); err != nil {
		t.Fatal(err)
	}
	if ok, err := r.ReserveExecutionOperation(t.Context(), next, "process-next", "repo"); ok || err != nil {
		t.Fatal("ended authority released a live writer", ok, err)
	}
	if err := r.ReleaseExecutionResources(t.Context(), ExecutionClaim{Project: original.Project, RunID: original.RunID}); err == nil {
		t.Fatal("outer completion released unjoined operation")
	}
	if err := r.SettleExecutionOperation(t.Context(), original, "process-original", false); err != nil {
		t.Fatal(err)
	}
	reserveOperation(t, r, next, "process-next", "repo")
}

func TestNoIntentRejectsObservedButStillAuthoritativeExecution(t *testing.T) {
	r, _, c := operationFixture(t)
	q := claimOperation(t, r, c)
	reserveOperation(t, r, q, "file-original", "repo")
	result := successResult(q)
	result.CommandID, result.ResultID = "observed", "observed"
	if _, err := r.ObserveExecution(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	source := readOperationSource(t, r, q, "file-original")
	if source.RunState != "observed" {
		t.Fatal(source.RunState)
	}
	command := ConfirmExecutionOperationCommand{Project: q.Project, RunID: q.RunID, CommandID: "no-intent", Operation: source.Operation, Receipt: sha256.Sum256([]byte("no-intent")), NotStarted: true, Source: &source}
	if _, err := r.ConfirmExecutionOperation(t.Context(), command); !errors.Is(err, ErrOperationOwnerActive) {
		t.Fatal("observation was mistaken for ended authority", err)
	}
	if _, err := r.store.db.Exec(`UPDATE flow_work_progress SET state='pending' WHERE project=? AND current_execution=?`, q.Project, q.RunID); err != nil {
		t.Fatal(err)
	}
	refreshed := readOperationSource(t, r, q, "file-original")
	command.Source = &refreshed
	if _, err := r.ConfirmExecutionOperation(t.Context(), command); !errors.Is(err, ErrOperationOwnerActive) {
		t.Fatal("withdrawn progress was mistaken for native termination", err)
	}
}

// The unit fixture's executor has returned and every simulated native call has
// joined. Preserve the production order: join notification precedes settlement.
func joinExecutionFixture(t *testing.T, r Root, project ProjectKey, run string) {
	t.Helper()
	if err := r.ReleaseExecutionResources(t.Context(), ExecutionClaim{Project: project, RunID: run}); err != nil {
		t.Fatal("fixture executor did not join", err)
	}
}

func TestLateOriginalReceiptCannotEndNativeRecoveryLifetime(t *testing.T) {
	for _, kind := range []string{"confirmation", "local-release", "settlement"} {
		t.Run(kind, func(t *testing.T) {
			r, _, c := operationFixture(t)
			q := claimOperation(t, r, c)
			reserveOperation(t, r, q, "process-original", "repo")
			r = reopenOperationRuntime(t, r)
			approveClaimFixture(t, r, q.Project)
			source := readOperationSource(t, r, q, "process-original")
			if err := r.BeginExecutionOperationRecovery(t.Context(), source, q.Resources); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "confirmation":
				if _, err := r.ConfirmExecutionOperation(t.Context(), operationConfirmation(source)); err != nil {
					t.Fatal(err)
				}
			case "local-release":
				if err := r.ReleaseExecutionOperationResources(t.Context(), releaseOperationCommand(q, "process-original", "repo")); err != nil {
					t.Fatal(err)
				}
			case "settlement":
				if err := r.SettleExecutionOperation(t.Context(), q, "process-original", false); err != nil {
					t.Fatal(err)
				}
			}
			identity := executionOperationIdentity{q.Project, q.RunID, "process-original"}
			if !r.store.runtime.liveOperations[identity].recovering {
				t.Fatal("late original receipt released native recovery")
			}
			c.CommandID = "during-recovery"
			blocked, err := r.Claim(t.Context(), operationClaimScope(t, r, c))
			if err != nil || blocked.Request != nil || blocked.Reason != "resource_wait" {
				t.Fatal("recovery writer overlapped", blocked, err)
			}
			if err := r.EndExecutionOperationRecovery(t.Context(), source); err != nil {
				t.Fatal(err)
			}
			c.CommandID = "after-native-join"
			next := claimOperation(t, r, c)
			reserveOperation(t, r, next, "next-process", "repo")
			if err := r.EndExecutionOperationRecovery(t.Context(), source); err != nil {
				t.Fatal(err)
			}
			if err := r.ValidateExecutionOperation(t.Context(), next, "next-process", "repo"); err != nil {
				t.Fatal("old End released E2", err)
			}
		})
	}
}

func TestSuspendedOwnerReceiptCannotAdvanceSameWorkflowSuccessor(t *testing.T) {
	r, q := ownerPrepareFixture(t)
	result := normalizedOwnerResult(t, r, q, DevelopmentPrepare)
	source := stoppedOwnerResult(t, r, q, "prepare", false)
	if _, err := r.store.db.Exec(`UPDATE flow_work_progress SET state='pending' WHERE project=? AND workflow_id=? AND id=?`, q.Project, q.WorkflowRun, q.WorkUnit); err != nil {
		t.Fatal(err)
	}
	next := claimOperation(t, r, ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "successor-after-stop", Resources: map[WorkID]ExecutionResources{q.WorkUnit: q.Resources}})
	if next.RunID == q.RunID || next.WorkflowRun != q.WorkflowRun {
		t.Fatal("fixture lacks same-workflow successor", next)
	}
	source = readOperationSource(t, r, q, "prepare")
	digest := sha256.Sum256([]byte("late original Prepare"))
	out, err := r.AcceptExecutionOperationResult(t.Context(), source, digest, result, "")
	if err != nil || len(out.Artifacts) != 0 {
		t.Fatal("late original receipt advanced successor", out, err)
	}
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_execution_operation_confirmations WHERE project=? AND run_id=?`, q.Project, q.RunID), 1, "old receipt was not retained")
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_artifacts WHERE project=? AND producer_run_id=?`, q.Project, q.RunID), 0, "old receipt became accepted producer")
	var current, state, accepted string
	if err := r.store.db.QueryRow(`SELECT current_execution,state,coalesce(accepted_run_id,'') FROM flow_work_progress WHERE project=? AND workflow_id=? AND id=?`, q.Project, q.WorkflowRun, q.WorkUnit).Scan(&current, &state, &accepted); err != nil || current != next.RunID || state != "running" || accepted != "" {
		t.Fatal(current, state, accepted, err)
	}
	after := readOperationSource(t, r, q, "prepare")
	if !bytes.Equal(source.Result, after.Result) || source.ResultDigest != after.ResultDigest {
		t.Fatal("old unknown result rewritten")
	}
}
