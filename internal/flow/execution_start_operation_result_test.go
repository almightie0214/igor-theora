package flow

import (
	"crypto/sha256"
	"testing"
)

func TestRetiredWorkflowOperationConfirmsEffectWithoutAcceptingWork(t *testing.T) {
	for _, observed := range []bool{false, true} {
		t.Run(map[bool]string{false: "suspended", true: "observed"}[observed], func(t *testing.T) {
			r, q := ownerPrepareFixture(t)
			result := normalizedOwnerResult(t, r, q, DevelopmentPrepare)
			var source ExecutionOperationSource
			if observed {
				if ok, err := r.ReserveExecutionOperation(t.Context(), q, "prepare", q.Resources.OperationKeys[0]); !ok || err != nil {
					t.Fatal(ok, err)
				}
				if err := r.SettleExecutionOperation(t.Context(), q, "prepare", false); err != nil {
					t.Fatal(err)
				}
				joinExecutionFixture(t, r, q.Project, q.RunID)
				if _, err := r.ObserveExecution(t.Context(), result); err != nil {
					t.Fatal(err)
				}
				source = readOperationSource(t, r, q, "prepare")
			} else {
				source = stoppedOwnerResult(t, r, q, "prepare", false)
			}
			caller := claimFixtureCaller(q.Project)
			target := ExecutionTarget{Project: q.Project, Goal: q.Goal, Task: q.Task}
			if _, err := r.StopExecution(t.Context(), caller, StopExecutionCommand{Target: target, CommandID: "stop-old-owner", Reason: "new execution"}); err != nil {
				t.Fatal(err)
			}
			p := mustStartPreview(t, r, caller, target, StartExact)
			started := startFromPreview(t, r, caller, p, "new-owner-workflow")
			assertOldOperationOccupancy(t, r, q, 0)
			out, err := r.AcceptExecutionOperationResult(t.Context(), source, sha256.Sum256([]byte("owner receipt")), result, "")
			if err != nil || len(out.Artifacts) != 0 {
				t.Fatal("old owner result advanced work", out, err)
			}
			after := readOperationSource(t, r, q, "prepare")
			if after.Operation.State != "settled" {
				t.Fatal("old effect confirmation rolled back", after.Operation)
			}
			current, err := r.QueryCurrentWorkflow(t.Context(), q.Project, q.Task)
			if err != nil || current.ID != started.Workflows[0].WorkflowRun {
				t.Fatal("old result replaced current workflow", current, err)
			}
			assertLateOperationCapacity(t, r, q)
		})
	}
}

func assertOldOperationOccupancy(t *testing.T, r Root, q ExecutionRequest, want int) {
	t.Helper()
	live := runtimeExecutionLive(&r.store.runtime, ExecutionClaim{Project: q.Project, RunID: q.RunID})
	if live != (want != 0) {
		t.Fatal("old physical occupancy", live, want)
	}
	var records int
	if err := r.store.db.QueryRow(`SELECT count(*) FROM flow_execution_resources WHERE project=? AND run_id=?`, q.Project, q.RunID).Scan(&records); err != nil || records != 1 {
		t.Fatal("old resource history was lost", records, err)
	}
}

func assertLateOperationCapacity(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	assertOldOperationOccupancy(t, r, q, 0)
	work := currentFixtureWork(t, r, q, "seed")
	next, err := r.Claim(t.Context(), ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "fresh-capacity", Resources: map[WorkID]ExecutionResources{work: q.Resources}})
	if err != nil || next.Request == nil {
		t.Fatal("old owner stranded new capacity", next, err)
	}
	if next.Request.WorkflowRun == q.WorkflowRun {
		t.Fatal("old execution dispatched")
	}
}

func TestRetiredJoinedConfirmationPreservesHistoryWithoutOccupancy(t *testing.T) {
	for _, boundary := range []string{"settled", "operation", "call", "unknown-result"} {
		t.Run(boundary, func(t *testing.T) { testRetiredObservedConfirmation(t, boundary) })
	}
}

func testRetiredObservedConfirmation(t *testing.T, boundary string) {
	r, q, result := retiredConfirmationFixture(t, boundary)
	before := integrationCurrentTaskEvidence(t, r, q.Project, q.Task)
	confirmRetiredOperationFixture(t, r, q, "prepare")
	if boundary == "operation" {
		assertOldOperationOccupancy(t, r, q, 0)
		confirmRetiredOperationFixture(t, r, q, "workspace")
	}
	if integrationCurrentTaskEvidence(t, r, q.Project, q.Task) != before {
		t.Fatal("old confirmation changed new work")
	}
	assertLateOperationCapacity(t, r, q)
	if _, err := r.ObserveExecution(t.Context(), result); err != nil {
		t.Fatal("original observation replay changed", err)
	}
	var reserved bool
	if err := r.store.db.QueryRow("SELECT reserved FROM flow_integration_queue WHERE identity=?", q.Integration.Identity).Scan(&reserved); err != nil || reserved {
		t.Fatal("old reservation release mismatch", reserved, err)
	}
}

func retiredConfirmationFixture(t *testing.T, boundary string) (Root, ExecutionRequest, SettleCommand) {
	t.Helper()
	r := integrationRoot(t)
	b := integrationBundle("owner-project", "owner-target", 0)
	integrationReadyBundle(t, r, b)
	work := currentFixtureWork(t, r, ExecutionRequest{Project: b.Project, Goal: b.ID, Task: b.Tasks[0].ID}, WorkID(DevelopmentPrepare))
	q := claimOperation(t, r, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "owner-prepare", Resources: map[WorkID]ExecutionResources{work: {WritePaths: []string{t.TempDir()}, OperationKeys: []string{"owner-repository", "second-repository"}}}})
	result := normalizedOwnerResult(t, r, q, DevelopmentPrepare)
	reserveOperation(t, r, q, "prepare", q.Resources.OperationKeys[0])
	if boundary == "operation" {
		reserveOperation(t, r, q, "workspace", q.Resources.OperationKeys[1])
	}
	if boundary == "unknown-result" {
		result.Class, result.EffectState, result.Outcome, result.Outputs = "effect_unknown", "unknown", "", nil
	}
	if boundary == "call" {
		result.AgentRun, result.AssignedAgent, result.CrewRevision = "old-agent-run", "old-agent", 1
		result.CrewDigest, result.ManifestDigest = [32]byte{1}, [32]byte{2}
		result.Calls = []ExecutionCallObservation{{AgentRun: result.AgentRun, Invocation: "inv", Dispatch: "dispatch", Provider: "provider", Account: "account", Model: "model", Purpose: "worker", State: "effect_unknown", Reference: "owner-intent", EvidenceDigest: [32]byte{3}}}
	}
	if err := r.SettleExecutionOperation(t.Context(), q, "prepare", false); err != nil {
		t.Fatal(err)
	}
	if boundary == "operation" {
		if err := r.SettleExecutionOperation(t.Context(), q, "workspace", false); err != nil {
			t.Fatal(err)
		}
	}
	joinExecutionFixture(t, r, q.Project, q.RunID)
	if _, err := r.ObserveExecution(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	caller := ownerWakeCaller(q)
	if _, err := r.StopExecution(t.Context(), caller, StopExecutionCommand{Target: ExecutionTarget{Project: q.Project, Goal: q.Goal, Task: q.Task}, CommandID: "stop-before-confirmation", Reason: "new attempt"}); err != nil {
		t.Fatal(err)
	}
	requestOwnerStart(t, r, q, "start-before-confirmation")
	return r, q, result
}

func confirmRetiredOperationFixture(t *testing.T, r Root, q ExecutionRequest, id string) {
	t.Helper()
	source := readOperationSource(t, r, q, id)
	c := ConfirmExecutionOperationCommand{Project: q.Project, CommandID: "confirm-retired-" + id, RunID: q.RunID, Operation: source.Operation, Receipt: sha256.Sum256([]byte("owner-" + id)), Source: &source}
	if _, err := r.ConfirmExecutionOperation(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	if replay, err := r.ConfirmExecutionOperation(t.Context(), c); err != nil || !replay.Replayed {
		t.Fatal(replay, err)
	}
}
