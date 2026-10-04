package flow

import (
	"reflect"
	"testing"
)

func currentCompletionCommandFixture(t *testing.T, r Root, q ExecutionRequest) TaskCompletionRecoveryCommand {
	t.Helper()
	c, err := r.PlanTaskCompletionRecovery(t.Context(), q.Project, q.Goal, q.Task)
	if err != nil {
		t.Fatal("current Start recovery plan", err)
	}
	binding, err := r.QueryTaskCompletionRecoveryBinding(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	c.OwnerEvidence = &TaskCompletionOwnerEvidence{FreshEligible: true, Sources: binding.Sources}
	return c
}

func TestSameStartCompletionUsesAcceptedWorkflowWithoutPaths(t *testing.T) {
	r, meta, analysis := taskCompletionRestartFixture(t)
	q := restartFixtureSource(meta)
	before := mustExecutionScope(t, r, q.Project)
	c := currentCompletionCommandFixture(t, r, q)
	if c.PathReference != before.CommandID || c.SourceRun != q.RunID || c.ExpectedWorkflowRun != q.WorkflowRun {
		t.Fatal(c)
	}
	out, err := r.RecoverTaskCompletion(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	if out.WorkflowRun != q.WorkflowRun || out.WorkUnit == q.WorkUnit || out.Continued {
		t.Fatal("same Start lost replacement identity", out)
	}
	replay, err := r.RecoverTaskCompletion(t.Context(), c)
	if err != nil || !reflect.DeepEqual(out, replay) {
		t.Fatal("replay replaced work twice", replay, err)
	}
	competing := c
	competing.CommandID += "-competing"
	if _, err := r.RecoverTaskCompletion(t.Context(), competing); err == nil {
		t.Fatal("competing decision reused old source")
	}
	assertSameStartCompletionClaimAndHistory(t, r, q, before, out, analysis)
}

func assertSameStartCompletionClaimAndHistory(t *testing.T, r Root, q ExecutionRequest, before ExecutionScopeReceipt, out TaskCompletionRecoveryReceipt, analysis WorkID) {
	t.Helper()
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "same-start-replacement"})
	if err != nil || claim.Request == nil || claim.Request.WorkUnit != out.WorkUnit || !reflect.DeepEqual(claim.Request.FreshRecovery, &out.Recovery) {
		t.Fatal(claim, err)
	}
	if after := mustExecutionScope(t, r, q.Project); after.CommandID != before.CommandID || after.Revision != before.Revision {
		t.Fatal("replacement changed accepted Start", after)
	}
	var state WorkState
	if err = r.store.db.QueryRow("SELECT state FROM flow_work_progress WHERE project=? AND workflow_id=? AND id=?", q.Project, q.WorkflowRun, analysis).Scan(&state); err != nil || state != WorkSkipped {
		t.Fatal(state, err)
	}
	detail, err := r.QueryRunDetail(t.Context(), q.Project, q.Goal, q.RunID)
	if err != nil || detail.Class != "parked" {
		t.Fatal("original result rewritten", detail, err)
	}
}

func TestSameStartCompletionStopAndNewStartRejectOldSource(t *testing.T) {
	r, meta, _ := taskCompletionRestartFixture(t)
	q := restartFixtureSource(meta)
	c := currentCompletionCommandFixture(t, r, q)
	caller := ownerWakeCaller(q)
	target := ExecutionTarget{Project: q.Project, Goal: q.Goal, Task: q.Task}
	if _, err := r.StopExecution(t.Context(), caller, StopExecutionCommand{Target: target, CommandID: "stop-before-recovery", Reason: "stop"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RecoverTaskCompletion(t.Context(), c); err == nil {
		t.Fatal("Stop allowed automatic replacement")
	}
	if _, err := r.PlanTaskCompletionRecovery(t.Context(), q.Project, q.Goal, q.Task); err == nil {
		t.Fatal("Stop granted new recovery plan")
	}
	p := mustStartPreview(t, r, caller, target, StartExact)
	start := startFromPreview(t, r, caller, p, "explicit-fresh-start")
	if _, err := r.RecoverTaskCompletion(t.Context(), c); err == nil {
		t.Fatal("new Start authorized old source")
	}
	source := InvestigationSource{Project: q.Project, Goal: q.Goal, Task: q.Task, WorkUnit: q.WorkUnit, Run: q.RunID, ResultDigest: c.ResultDigest}
	if _, err := r.PlanInvestigationTaskCompletionRecovery(t.Context(), source); err == nil {
		t.Fatal("old investigation acquired new Start")
	}
	current, err := r.QueryCurrentWorkflow(t.Context(), q.Project, q.Task)
	if err != nil || current.ID != start.Workflows[0].WorkflowRun {
		t.Fatal(current, err)
	}
}

func TestSameStartCompletionRejectsChangedOwnerAndIntent(t *testing.T) {
	for _, field := range []string{"start", "scope", "hold", "workflow", "result", "intent", "owner", "sources"} {
		t.Run(field, func(t *testing.T) {
			r, meta, _ := taskCompletionRestartFixture(t)
			c := currentCompletionCommandFixture(t, r, restartFixtureSource(meta))
			switch field {
			case "start":
				c.PathReference += "-foreign"
			case "scope":
				c.ScopeRevision++
			case "hold":
				c.HoldGeneration++
			case "workflow":
				c.ExpectedWorkflowRun += "-foreign"
			case "result":
				c.ResultDigest[0]++
			case "intent":
				c.IntentDigest[0]++
			case "owner":
				c.OwnerEvidence = nil
			case "sources":
				c.OwnerEvidence.Sources = nil
			}
			before := developmentCounts(t, r)
			if _, err := r.RecoverTaskCompletion(t.Context(), c); err == nil {
				t.Fatal("untrusted recovery admitted", field)
			}
			if !reflect.DeepEqual(before, developmentCounts(t, r)) {
				t.Fatal("rejection changed current work")
			}
		})
	}
}

func TestSameStartCompletionDifferentTaskStartReplacesAuthority(t *testing.T) {
	r, meta, _ := taskCompletionRestartFixture(t)
	q := restartFixtureSource(meta)
	c := currentCompletionCommandFixture(t, r, q)
	other := validBundle()
	other.Project, other.ID, other.Key, other.Graph.ID = q.Project, "other-goal", "other-goal", "other-graph"
	other.Tasks[0].ID, other.Tasks[0].Key, other.Tasks[0].Workflow.WorkflowRun = "other-task", "other-task", "other-workflow"
	if _, err := r.Publish(t.Context(), PublishCommand{Project: q.Project, CommandID: "publish-other", Bundle: other}); err != nil {
		t.Fatal(err)
	}
	scope := mustExecutionScope(t, r, q.Project)
	if err := r.AbortExecutionStart(t.Context(), q.Project, scope.CommandID, nil); err != nil {
		t.Fatal(err)
	}
	caller := ownerWakeCaller(q)
	p := mustStartPreview(t, r, caller, ExecutionTarget{Project: q.Project, Goal: other.ID, Task: other.Tasks[0].ID}, StartExact)
	startFromPreview(t, r, caller, p, "other-task-start")
	if _, err := r.RecoverTaskCompletion(t.Context(), c); err == nil {
		t.Fatal("different Task Start retained old authority")
	}
	if _, err := r.PlanTaskCompletionRecovery(t.Context(), q.Project, q.Goal, q.Task); err == nil {
		t.Fatal("nonmember Task planned recovery")
	}
}

func TestSameStartCompletionAcceptedBlockedBecomesRecoverable(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	pause, err := r.SetExecutionPaused(t.Context(), caller, SetExecutionPausedCommand{Project: b.Project, CommandID: "pause-before-start", Paused: true, Reason: "wait for operator"})
	if err != nil {
		t.Fatal(err)
	}
	p := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project, Goal: b.ID, Task: b.Tasks[0].ID}, StartExact)
	start := startFromPreview(t, r, caller, p, "accepted-while-paused")
	if start.Disposition != StartAcceptedBlocked {
		t.Fatal("fixture was not blocked accepted Start", start)
	}
	if _, err = r.SetExecutionPaused(t.Context(), caller, SetExecutionPausedCommand{Project: b.Project, CommandID: "unpause-same-start", ExpectedRevision: pause.Revision, ExpectedScopeRevision: start.ScopeRevision, Paused: false, Reason: "ready"}); err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "run-after-unpause"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	q := *claim.Request
	result := successResult(q)
	result.Class, result.Outcome, result.Outputs = "fatal_failure", "", nil
	if _, err = r.Settle(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	c := currentCompletionCommandFixture(t, r, q)
	out, err := r.RecoverTaskCompletion(t.Context(), c)
	if err != nil || out.WorkflowRun != q.WorkflowRun || c.PathReference != start.CommandID {
		t.Fatal("blocked receipt lost same Start authority", out, err)
	}
}
