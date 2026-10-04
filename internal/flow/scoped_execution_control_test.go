package flow

import (
	"database/sql"
	"errors"
	"reflect"
	"testing"
)

func scopedControlFixture(t *testing.T) (Root, GoalBundle, ExecutionControlCaller) {
	t.Helper()
	r, b := previewFixture(t)
	caller := ExecutionControlCaller{Project: b.Project, Principal: "operator", Operator: true, AuthorityRevision: "control-test"}
	return r, b, caller
}

func startFromPreview(t *testing.T, r Root, caller ExecutionControlCaller, preview ExecutionStartPreview, id string) ExecutionStartReceipt {
	t.Helper()
	receipt, err := r.StartExecution(t.Context(), caller, startCommand(preview, id))
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func startCommand(preview ExecutionStartPreview, id string) StartExecutionCommand {
	return StartExecutionCommand{
		Target:                 preview.Target,
		CommandID:              id,
		Mode:                   preview.Mode,
		ExpectedHoldGeneration: preview.HoldGeneration,
		ExpectedScopeRevision:  preview.ScopeRevision,
		ExpectedGraphs:         preview.Graphs,
		PreviewDigest:          preview.Digest,
		Reason:                 "operator start",
	}
}

func installEndedScope(t *testing.T, r Root, request ScopePreviewRequest, id string) {
	t.Helper()
	if _, err := r.ApproveExecutionScope(t.Context(), scopeApprovalDraft(t, r, request, id)); err != nil {
		t.Fatal(err)
	}
}

func TestScopeApprovalDoesNotGrantExecutionAuthority(t *testing.T) {
	r, b := previewFixture(t)
	request := ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}
	if _, err := r.ApproveExecutionScope(t.Context(), scopeApprovalDraft(t, r, request, "approval-only")); err != nil {
		t.Fatal(err)
	}
	claim, err := r.ClaimProject(t.Context(), ProjectClaimCommand{Project: b.Project, CommandID: "approval-cannot-claim"})
	if err != nil || claim.Request != nil || claim.Reason != "execution_scope_required" {
		t.Fatal(claim, err)
	}
}

func TestAbortExecutionStartEndsOnlyExactAuthority(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	preview := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project}, StartExact)
	start := startFromPreview(t, r, caller, preview, "abortable-start")
	if err := r.AbortExecutionStart(t.Context(), b.Project, "other-start", nil); !errors.Is(err, ErrExecutionStartStale) {
		t.Fatal(err)
	}
	if scope := mustExecutionScope(t, r, b.Project); !scope.Active {
		t.Fatal("mismatched abort ended current execution", scope)
	}
	if err := r.AbortExecutionStart(t.Context(), b.Project, start.CommandID, nil); err != nil {
		t.Fatal(err)
	}
	if scope := mustExecutionScope(t, r, b.Project); scope.Active {
		t.Fatal("exact abort left current execution active", scope)
	}
}

func TestAbortExecutionStartPreservesSafeChildFailure(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	preview := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project}, StartExact)
	start := startFromPreview(t, r, caller, preview, "failed-recovery")
	failure := &ExecutionStartFailure{ChildCall: "RecoverTaskCompletion", Owner: "flow", ErrorKind: "development_expansion"}
	if err := r.AbortExecutionStart(t.Context(), b.Project, start.CommandID, failure); err != nil {
		t.Fatal(err)
	}
	var call, owner, kind string
	if err := r.store.db.QueryRow(`SELECT json_extract(evidence,'$.Failure.ChildCall'),json_extract(evidence,'$.Failure.Owner'),json_extract(evidence,'$.Failure.ErrorKind') FROM flow_events WHERE project=? AND entity_id=? AND json_extract(evidence,'$.Kind')='execution_start_aborted'`, b.Project, start.CommandID).Scan(&call, &owner, &kind); err != nil {
		t.Fatal(err)
	}
	if call != failure.ChildCall || owner != failure.Owner || kind != failure.ErrorKind {
		t.Fatal("abort lost safe failure", call, owner, kind)
	}
	if err := r.AbortExecutionStart(t.Context(), b.Project, start.CommandID, &ExecutionStartFailure{ChildCall: "private/path"}); !errors.Is(err, ErrInvalidResult) {
		t.Fatal("unbounded failure accepted", err)
	}
}

func TestOldExecutionCannotDeactivateReplacement(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	firstPreview := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project}, StartExact)
	first := startFromPreview(t, r, caller, firstPreview, "first-execution")
	oldScope := mustExecutionScope(t, r, b.Project)
	if err := r.AbortExecutionStart(t.Context(), b.Project, first.CommandID, nil); err != nil {
		t.Fatal(err)
	}
	secondPreview := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project}, StartExact)
	startFromPreview(t, r, caller, secondPreview, "replacement-execution")
	err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		return deactivateExecutionScope(t.Context(), tx, oldScope, "old_runner")
	})
	if !errors.Is(err, ErrExecutionStartStale) {
		t.Fatal(err)
	}
	if scope := mustExecutionScope(t, r, b.Project); !scope.Active || scope.CommandID != "replacement-execution" {
		t.Fatal("old execution deactivated replacement", scope)
	}
}

func TestAbortRecordsOutcomeAfterConcurrentCompletion(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	preview := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project}, StartExact)
	start := startFromPreview(t, r, caller, preview, "completed-before-abort")
	scope := mustExecutionScope(t, r, b.Project)
	if err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		return deactivateExecutionScope(t.Context(), tx, scope, "quiescent")
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.AbortExecutionStart(t.Context(), b.Project, start.CommandID, nil); err != nil {
		t.Fatal(err)
	}
	aborted, err := r.ExecutionStartAborted(t.Context(), b.Project, start.CommandID)
	if err != nil || !aborted {
		t.Fatal("concurrent completion dropped abort outcome", aborted, err)
	}
}

func TestAbortOldStartRecordsOutcomeWithoutEndingReplacement(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	firstPreview := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project}, StartExact)
	first := startFromPreview(t, r, caller, firstPreview, "abort-after-replacement")
	firstScope := mustExecutionScope(t, r, b.Project)
	if err := r.store.write(t.Context(), func(tx *sql.Tx) error { return deactivateExecutionScope(t.Context(), tx, firstScope, "quiescent") }); err != nil {
		t.Fatal(err)
	}
	secondPreview := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project}, StartExact)
	startFromPreview(t, r, caller, secondPreview, "replacement-before-abort")
	if err := r.AbortExecutionStart(t.Context(), b.Project, first.CommandID, nil); err != nil {
		t.Fatal(err)
	}
	aborted, err := r.ExecutionStartAborted(t.Context(), b.Project, first.CommandID)
	if err != nil || !aborted {
		t.Fatal(aborted, err)
	}
	if scope := mustExecutionScope(t, r, b.Project); !scope.Active || scope.CommandID != "replacement-before-abort" {
		t.Fatal("old abort ended replacement", scope)
	}
}

func TestScopedExecutionStartReplacesPriorScopeAndIsFenced(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	other := otherScopeGoal().Bundle
	if _, err := r.Publish(t.Context(), PublishCommand{Project: b.Project, CommandID: "publish-other", Bundle: other}); err != nil {
		t.Fatal(err)
	}
	request := ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeGoals, Goals: []GoalID{other.ID}}}
	installEndedScope(t, r, request, "approve-other")
	goalPreview := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project, Goal: b.ID}, StartExact)
	projectPreview := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project}, StartExact)
	if len(goalPreview.Members) != len(b.Tasks) || len(projectPreview.Members) != len(b.Tasks)+len(other.Tasks) {
		t.Fatal(goalPreview.Members, projectPreview.Members)
	}

	exact := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project, Goal: b.ID, Task: "d"}, StartExact)
	if !reflect.DeepEqual(exact.Members, []ScopeTaskRef{{Goal: b.ID, Task: "d"}}) || len(exact.Added) != 1 {
		t.Fatal(exact)
	}
	started := startFromPreview(t, r, caller, exact, "start-exact-d")
	if started.Disposition != StartAcceptedBlocked || !reflect.DeepEqual(started.Blockers, []string{"waiting_dependency"}) {
		t.Fatal(started)
	}
	replayed, err := r.StartExecution(t.Context(), caller, startCommand(exact, "start-exact-d"))
	if err != nil || !reflect.DeepEqual(started, replayed) {
		t.Fatal(replayed, err)
	}
	changed := startCommand(exact, "start-exact-d")
	changed.Reason = "changed payload"
	if _, err = r.StartExecution(t.Context(), caller, changed); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal(err)
	}
	scope := mustExecutionScope(t, r, b.Project)
	if !scope.Active || scope.Target != exact.Target || !reflect.DeepEqual(scope.Members, []ScopeTaskRef{{Goal: b.ID, Task: "d"}}) {
		t.Fatal(scope)
	}
}

func TestTaskListLifecycleUsesOnlyCurrentRunAndCompletion(t *testing.T) {
	r, b, _ := scopedControlFixture(t)
	list, err := r.QueryTaskList(t.Context(), b.Project)
	if err != nil || list.Goals[0].Tasks["a"] != TaskRegistered {
		t.Fatal(list, err)
	}
	approveClaimFixture(t, r, b.Project)
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "lifecycle-running"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	list, err = r.QueryTaskList(t.Context(), b.Project)
	if err != nil || list.Goals[0].Tasks[claim.Request.Task] != TaskRunning {
		t.Fatal(list, err)
	}
	settleProviderRefusal(t, r, *claim.Request)
	list, err = r.QueryTaskList(t.Context(), b.Project)
	if err != nil || list.Goals[0].Tasks[claim.Request.Task] != TaskRegistered {
		t.Fatal(list, err)
	}
}

func TestScopedExecutionThroughStartAndStalePreview(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	other := otherScopeGoal().Bundle
	if _, err := r.Publish(t.Context(), PublishCommand{Project: b.Project, CommandID: "publish-other", Bundle: other}); err != nil {
		t.Fatal(err)
	}
	request := ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeGoals, Goals: []GoalID{other.ID}}}
	installEndedScope(t, r, request, "approve-other")
	through := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project, Goal: b.ID, Task: "d"}, StartThroughTask)
	if !reflect.DeepEqual(through.Members, []ScopeTaskRef{{Goal: b.ID, Task: "a"}, {Goal: b.ID, Task: "b"}, {Goal: b.ID, Task: "d"}}) {
		t.Fatal(through)
	}
	startFromPreview(t, r, caller, through, "start-through-d")
	scope := mustExecutionScope(t, r, b.Project)
	if !reflect.DeepEqual(scope.Members, []ScopeTaskRef{{Goal: b.ID, Task: "a"}, {Goal: b.ID, Task: "b"}, {Goal: b.ID, Task: "d"}}) {
		t.Fatal(scope)
	}

	if _, err := r.StopExecution(t.Context(), caller, StopExecutionCommand{Target: ExecutionTarget{Project: b.Project, Goal: b.ID, Task: "missing"}, CommandID: "missing-stop", Reason: "invalid target"}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	mustStopExecution(t, r, caller, StopExecutionCommand{Target: ExecutionTarget{Project: b.Project}, CommandID: "stop-before-stale-preview", Reason: "finish prior Start"})
	stale := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project}, StartExact)
	if _, err := r.Publish(t.Context(), PublishCommand{Project: b.Project, CommandID: "publish-third", Bundle: thirdScopeGoal()}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.StartExecution(t.Context(), caller, StartExecutionCommand{Target: stale.Target, CommandID: "stale", Mode: stale.Mode, ExpectedHoldGeneration: stale.HoldGeneration, ExpectedScopeRevision: stale.ScopeRevision, ExpectedGraphs: stale.Graphs, PreviewDigest: stale.Digest, Reason: "stale preview"}); !errors.Is(err, ErrExecutionStartStale) {
		t.Fatal(err)
	}

}

func mustExecutionScope(t *testing.T, r Root, project ProjectKey) ExecutionScopeReceipt {
	t.Helper()
	scope, err := r.QueryExecutionScope(t.Context(), project)
	if err != nil {
		t.Fatal(err)
	}
	return scope
}

func TestScopedExecutionStopEndsCurrentExecution(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	approveClaimFixture(t, r, b.Project)
	project := ExecutionTarget{Kind: TargetProject, Project: b.Project}
	stop := StopExecutionCommand{Target: project, CommandID: "stop-project", Reason: "operator stop"}
	if _, err := r.StopExecution(t.Context(), caller, stop); err != nil {
		t.Fatal(err)
	}
	if scope := mustExecutionScope(t, r, b.Project); scope.Active {
		t.Fatal("Stop left current execution active", scope)
	}
	goal := ExecutionTarget{Kind: TargetGoal, Project: b.Project, Goal: b.ID}
	if _, err := r.StopExecution(t.Context(), caller, StopExecutionCommand{Target: goal, CommandID: "stop-ended", Reason: "operator stop"}); !errors.Is(err, ErrExecutionStartStale) {
		t.Fatal(err)
	}
	started := startFromPreview(t, r, caller, mustStartPreview(t, r, caller, project, StartExact), "start-project")
	if started.Disposition != StartAccepted || !mustExecutionScope(t, r, b.Project).Active {
		t.Fatal(started)
	}
}

func TestScopedExecutionExactStartDoesNotResumeApprovedSibling(t *testing.T) {
	r, bundle, caller := scopedControlFixture(t)
	other := otherScopeGoal().Bundle
	if _, err := r.Publish(t.Context(), PublishCommand{Project: bundle.Project, CommandID: "publish-parked-sibling", Bundle: other}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, bundle.Project)
	var parked ExecutionRequest
	for i := range 2 {
		claim, err := r.ClaimProject(t.Context(), ProjectClaimCommand{Project: bundle.Project, CommandID: "sibling-claim-" + string(rune('0'+i))})
		if err != nil || claim.Request == nil {
			t.Fatal(claim, err)
		}
		if claim.Request.Goal == other.ID {
			parked = *claim.Request
			settleProviderRefusal(t, r, parked)
		}
	}
	if parked.RunID == "" {
		t.Fatal("fixture did not claim independent sibling")
	}
	preview := mustStartPreview(t, r, caller, ExecutionTarget{Project: bundle.Project, Goal: bundle.ID, Task: "d"}, StartExact)
	command := startCommand(preview, "start-only-d")
	start, err := r.StartExecution(t.Context(), caller, command)
	if err != nil || len(start.Sources) != 0 || len(start.SourceBlockers) != 0 {
		t.Fatal("exact Task start resumed approved sibling", start, err)
	}
}

func TestScopedExecutionStopFencesOldAuthorityAndRequiresJoinedReplacement(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	approveClaimFixture(t, r, b.Project)
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "claim"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	q := *claim.Request
	target := ExecutionTarget{Project: q.Project, Goal: q.Goal, Task: q.Task}
	stop := StopExecutionCommand{Target: target, CommandID: "stop-live", Reason: "operator stop"}
	first := mustStopExecution(t, r, caller, stop)
	if first.Generation != 1 || !reflect.DeepEqual(first.Runs, []string{q.RunID}) {
		t.Fatal(first)
	}
	replay := mustStopExecution(t, r, caller, stop)
	if !reflect.DeepEqual(first, replay) {
		t.Fatal(replay)
	}
	stop.CommandID = "stop-live-again"
	stop.ExpectedGeneration = first.Generation
	if _, err = r.StopExecution(t.Context(), caller, stop); !errors.Is(err, ErrExecutionStartStale) {
		t.Fatal(err)
	}
	requireExecutionHeld(t, r, q)
	takeover, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "takeover"})
	if err != nil || takeover.Request != nil {
		t.Fatal(takeover, err)
	}

	assertJoinedReplacementAfterStop(t, r, b, caller, q, target)
}

func assertJoinedReplacementAfterStop(t *testing.T, r Root, b GoalBundle, caller ExecutionControlCaller, q ExecutionRequest, target ExecutionTarget) {
	t.Helper()
	preview := mustStartPreview(t, r, caller, target, StartExact)
	if preview.Disposition != StartAccepted {
		t.Fatal(preview)
	}
	startFromPreview(t, r, caller, preview, "replacement-after-stop")
	if !runtimeExecutionLive(&r.store.runtime, ExecutionClaim{Project: q.Project, RunID: q.RunID}) {
		t.Fatal("Stop released unjoined executor")
	}
	if err := r.WithExecutionClaim(t.Context(), ExecutionClaim{Project: q.Project, RunID: q.RunID}, func() error { t.Fatal("retired executor dispatched"); return nil }); !errors.Is(err, ErrStaleRun) {
		t.Fatal(err)
	}
	joinExecutionFixture(t, r, q.Project, q.RunID)
	next, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "joined-replacement"})
	if err != nil || next.Request == nil || next.Request.RunID == q.RunID || next.Request.WorkflowRun == q.WorkflowRun {
		t.Fatal(next, err)
	}
}

func mustStopExecution(t *testing.T, r Root, caller ExecutionControlCaller, command StopExecutionCommand) ExecutionStopReceipt {
	t.Helper()
	receipt, err := r.StopExecution(t.Context(), caller, command)
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func requireExecutionHeld(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	if _, err := r.ReadClaimMaterial(t.Context(), q); !errors.Is(err, ErrExecutionHeld) {
		t.Fatal(err)
	}
	if err := r.ValidateExecutionResources(t.Context(), q, ExecutionResources{}); !errors.Is(err, ErrExecutionHeld) {
		t.Fatal(err)
	}
	authority := ExecutionClaim{Project: q.Project, RunID: q.RunID}
	if err := r.WithExecutionClaim(t.Context(), authority, func() error { return nil }); !errors.Is(err, ErrExecutionHeld) {
		t.Fatal(err)
	}
}

func TestScopedExecutionStopClaimRace(t *testing.T) {
	for range 8 {
		r, b, caller := scopedControlFixture(t)
		approveClaimFixture(t, r, b.Project)
		start := make(chan struct{})
		claims := make(chan ClaimReceipt, 1)
		errs := make(chan error, 2)
		go func() {
			<-start
			claim, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "race-claim"})
			claims <- claim
			errs <- err
		}()
		go func() {
			<-start
			_, err := r.StopExecution(t.Context(), caller, StopExecutionCommand{Target: ExecutionTarget{Project: b.Project}, CommandID: "race-stop", Reason: "operator stop"})
			errs <- err
		}()
		close(start)
		for range 2 {
			if err := <-errs; err != nil {
				t.Fatal(err)
			}
		}
		claim := <-claims
		if claim.Request != nil {
			authority := ExecutionClaim{Project: claim.Request.Project, RunID: claim.Request.RunID}
			if err := r.WithExecutionClaim(t.Context(), authority, func() error { return nil }); !errors.Is(err, ErrExecutionHeld) {
				t.Fatal(err)
			}
		}
		after, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "after-stop"})
		if err != nil || after.Request != nil || after.Reason != "execution_held" {
			t.Fatal(after, err)
		}
	}
}

func TestScopedExecutionStopReplayDoesNotRestoreAuthority(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	approveClaimFixture(t, r, b.Project)
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "claim-before-stop"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	q := *claim.Request
	var events []ExecutionStopEvent
	unsubscribe := r.ObserveExecutionStops(func(event ExecutionStopEvent) { events = append(events, event) })
	defer unsubscribe()
	command := StopExecutionCommand{Target: ExecutionTarget{Project: q.Project, Goal: q.Goal, Task: q.Task}, CommandID: "stop-before-restart", Reason: "operator stop"}
	mustStopExecution(t, r, caller, command)
	mustStopExecution(t, r, caller, command)
	if len(events) != 2 || len(events[0].Dispatches) != 1 || !reflect.DeepEqual(events[0].Dispatches, events[1].Dispatches) || mustExecutionScope(t, r, b.Project).Active {
		t.Fatal("historical stop replay restored or retargeted authority", events)
	}
}

func TestScopedExecutionEmptyAndCompletedIntent(t *testing.T) {
	r, err := Open(t.Context(), fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(t.Context(), RuntimePolicy{}); err != nil {
		t.Fatal(err)
	}
	caller := ExecutionControlCaller{Project: "project", Principal: "operator", Operator: true, AuthorityRevision: "control-test"}
	empty := mustStartPreview(t, r, caller, ExecutionTarget{Project: caller.Project}, StartExact)
	if empty.Disposition != StartEmpty || len(empty.Members) != 0 {
		t.Fatal(empty)
	}
	if receipt := startFromPreview(t, r, caller, empty, "start-empty"); receipt.Disposition != StartEmpty || receipt.ScopeRevision != 0 {
		t.Fatal(receipt)
	}

	r2, b, caller2 := scopedControlFixture(t)
	approveClaimFixture(t, r2, b.Project)
	claim, err := r2.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "complete-a"})
	if err != nil || claim.Request == nil || claim.Request.Task != "a" {
		t.Fatal(claim, err)
	}
	settleScopeTask(t, r2, *claim.Request)
	completed := mustStartPreview(t, r2, caller2, ExecutionTarget{Project: b.Project, Goal: b.ID, Task: "a"}, StartExact)
	if completed.Disposition != StartCompleted || len(completed.Members) != 0 {
		t.Fatal(completed)
	}
}

func mustStartPreview(t *testing.T, r Root, caller ExecutionControlCaller, target ExecutionTarget, mode ExecutionStartMode) ExecutionStartPreview {
	t.Helper()
	preview, err := r.PreviewExecutionStart(t.Context(), caller, ExecutionStartPreviewRequest{Target: target, Mode: mode})
	if err != nil {
		t.Fatal(err)
	}
	return preview
}

func thirdScopeGoal() GoalBundle {
	b := otherScopeGoal().Bundle
	b.ID, b.Key, b.Graph.ID = "third-goal", "third-goal", "third-graph"
	b.Tasks[0].ID, b.Tasks[0].Key = "third-task", "third-task"
	b.Tasks[0].Workflow.WorkflowRun = "third-task-graph"
	b.Tasks[0].Workflow.Units[0].ID, b.Tasks[0].Workflow.Units[0].Key = "third-node", "third-node"
	b.Tasks[0].Workflow.Required = []WorkID{"third-node"}
	return b
}
