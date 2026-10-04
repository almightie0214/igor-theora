package flow

import (
	"reflect"
	"testing"
	"time"
)

func TestTaskCompletionNewStartRejectsStaleAdmissionWithoutMutation(t *testing.T) {
	for _, field := range []string{"scope", "hold", "preview", "graph", "caller"} {
		t.Run(field, func(t *testing.T) {
			r, b, caller := scopedControlFixture(t)
			p := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project}, StartExact)
			c := startCommand(p, "invalid-start")
			switch field {
			case "scope":
				c.ExpectedScopeRevision++
			case "hold":
				c.ExpectedHoldGeneration++
			case "preview":
				c.PreviewDigest[0]++
			case "graph":
				c.ExpectedGraphs = nil
			case "caller":
				caller.Operator = false
				caller.Principal = ""
			}
			before := developmentCounts(t, r)
			if _, err := r.StartExecution(t.Context(), caller, c); err == nil {
				t.Fatal("stale or unauthorized Start admitted", field)
			}
			if !reflect.DeepEqual(before, developmentCounts(t, r)) {
				t.Fatal("rejected Start changed registered work")
			}
		})
	}
}

func TestTaskCompletionNewStartReceiptFailureRollsBackWorkflow(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	prior, err := r.QueryCurrentWorkflow(t.Context(), b.Project, b.Tasks[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	p := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project}, StartExact)
	if _, err = r.store.db.Exec("CREATE TRIGGER reject_start_receipt BEFORE INSERT ON flow_receipts WHEN NEW.command_id='atomic-start' BEGIN SELECT RAISE(ABORT,'receipt fault'); END"); err != nil {
		t.Fatal(err)
	}
	before := developmentCounts(t, r)
	if _, err = r.StartExecution(t.Context(), caller, startCommand(p, "atomic-start")); err == nil {
		t.Fatal("receipt fault admitted")
	}
	current, err := r.QueryCurrentWorkflow(t.Context(), b.Project, b.Tasks[0].ID)
	if err != nil || current.ID != prior.ID || !reflect.DeepEqual(before, developmentCounts(t, r)) {
		t.Fatal("Start escaped receipt rollback", current, err)
	}
}

func TestStartReplayStateAfterRestartGrantsNoDispatchAuthority(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	p := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project}, StartExact)
	startFromPreview(t, r, caller, p, "before-reopen")
	r = reopenDevelopmentDatabase(t, r)
	if err := r.Initialize(t.Context(), RuntimePolicy{LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	state, err := r.QueryExecutionStartReplayState(t.Context(), b.Project, "before-reopen")
	if err != nil || state.Scope.Active || len(state.PendingRecoveryPaths) != 0 {
		t.Fatal(state, err)
	}
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "cannot-dispatch-old"})
	if err != nil || claim.Request != nil {
		t.Fatal("reopen revived old Start", claim, err)
	}
}

func TestStartReplayDoesNotSelectReplacementWorkflow(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	target := ExecutionTarget{Project: b.Project, Goal: b.ID, Task: b.Tasks[0].ID}
	p := mustStartPreview(t, r, caller, target, StartExact)
	firstCommand := startCommand(p, "first")
	first, err := r.StartExecution(t.Context(), caller, firstCommand)
	if err != nil {
		t.Fatal(err)
	}
	mustStopExecution(t, r, caller, StopExecutionCommand{Target: target, CommandID: "stop-first", ExpectedGeneration: p.HoldGeneration, Reason: "new attempt"})
	p = mustStartPreview(t, r, caller, target, StartExact)
	second := startFromPreview(t, r, caller, p, "second")
	replay, err := r.StartExecution(t.Context(), caller, firstCommand)
	if err != nil || !reflect.DeepEqual(first, replay) {
		t.Fatal(replay, err)
	}
	current, err := r.QueryCurrentWorkflow(t.Context(), b.Project, target.Task)
	if err != nil || current.ID != second.Workflows[0].WorkflowRun || current.ID == first.Workflows[0].WorkflowRun {
		t.Fatal(current, err)
	}
}
