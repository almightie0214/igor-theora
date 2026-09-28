package flow

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func scopedControlFixture(t *testing.T) (Root, GoalBundle, ExecutionPolicyCaller) {
	t.Helper()
	r, b := previewFixture(t)
	caller, policy := policyFixture()
	if _, err := r.UpdateExecutionPolicy(t.Context(), caller, policy); err != nil {
		t.Fatal(err)
	}
	return r, b, caller
}

func startFromPreview(t *testing.T, r Root, caller ExecutionPolicyCaller, preview ExecutionStartPreview, id string) ExecutionStartReceipt {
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

func TestScopedExecutionStartIsAdditiveAndFenced(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	other := otherScopeGoal().Bundle
	if _, err := r.Publish(t.Context(), PublishCommand{Project: b.Project, CommandID: "publish-other", Bundle: other}); err != nil {
		t.Fatal(err)
	}
	request := ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeGoals, Goals: []GoalID{other.ID}}}
	if _, err := r.ApproveExecutionScope(t.Context(), scopeApprovalDraft(t, r, request, "approve-other")); err != nil {
		t.Fatal(err)
	}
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
	if !reflect.DeepEqual(scope.Members, []ScopeTaskRef{{Goal: b.ID, Task: "d"}, {Goal: other.ID, Task: other.Tasks[0].ID}}) {
		t.Fatal(scope)
	}
}

func TestScopedExecutionThroughStartAndStalePreview(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	other := otherScopeGoal().Bundle
	if _, err := r.Publish(t.Context(), PublishCommand{Project: b.Project, CommandID: "publish-other", Bundle: other}); err != nil {
		t.Fatal(err)
	}
	request := ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeGoals, Goals: []GoalID{other.ID}}}
	if _, err := r.ApproveExecutionScope(t.Context(), scopeApprovalDraft(t, r, request, "approve-other")); err != nil {
		t.Fatal(err)
	}
	through := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project, Goal: b.ID, Task: "d"}, StartThroughTask)
	if !reflect.DeepEqual(through.Members, []ScopeTaskRef{{Goal: b.ID, Task: "a"}, {Goal: b.ID, Task: "b"}, {Goal: b.ID, Task: "d"}}) {
		t.Fatal(through)
	}
	startFromPreview(t, r, caller, through, "start-through-d")
	scope := mustExecutionScope(t, r, b.Project)
	if !reflect.DeepEqual(scope.Members, []ScopeTaskRef{{Goal: b.ID, Task: "a"}, {Goal: b.ID, Task: "b"}, {Goal: b.ID, Task: "d"}, {Goal: other.ID, Task: other.Tasks[0].ID}}) {
		t.Fatal(scope)
	}

	stale := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project}, StartExact)
	if _, err := r.Publish(t.Context(), PublishCommand{Project: b.Project, CommandID: "publish-third", Bundle: thirdScopeGoal()}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.StartExecution(t.Context(), caller, StartExecutionCommand{Target: stale.Target, CommandID: "stale", Mode: stale.Mode, ExpectedHoldGeneration: stale.HoldGeneration, ExpectedScopeRevision: stale.ScopeRevision, ExpectedGraphs: stale.Graphs, PreviewDigest: stale.Digest, Reason: "stale preview"}); !errors.Is(err, ErrExecutionStartStale) {
		t.Fatal(err)
	}
	if _, err := r.StopExecution(t.Context(), caller, StopExecutionCommand{Target: ExecutionTarget{Project: b.Project, Goal: b.ID, Task: "missing"}, CommandID: "missing-stop", Reason: "invalid target"}); !errors.Is(err, ErrNotFound) {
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

func TestScopedExecutionNestedHoldsAndIndependentCandidate(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	other := otherScopeGoal().Bundle
	if _, err := r.Publish(t.Context(), PublishCommand{Project: b.Project, CommandID: "publish-other", Bundle: other}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	project := ExecutionTarget{Kind: TargetProject, Project: b.Project}
	goal := ExecutionTarget{Kind: TargetGoal, Project: b.Project, Goal: b.ID}
	task := ExecutionTarget{Kind: TargetTask, Project: b.Project, Goal: b.ID, Task: "a"}
	for i, target := range []ExecutionTarget{project, goal, task} {
		if _, err := r.StopExecution(t.Context(), caller, StopExecutionCommand{Target: target, CommandID: "stop-" + string(rune('0'+i)), Reason: "operator stop"}); err != nil {
			t.Fatal(err)
		}
	}

	startFromPreview(t, r, caller, mustStartPreview(t, r, caller, goal, StartExact), "start-goal")
	query, err := r.QueryExecutionTarget(t.Context(), caller, task)
	if err != nil || !reflect.DeepEqual(query.Blockers, []ExecutionTarget{project, task}) {
		t.Fatal(query, err)
	}
	startFromPreview(t, r, caller, mustStartPreview(t, r, caller, project, StartExact), "start-project")
	query, err = r.QueryExecutionTarget(t.Context(), caller, task)
	if err != nil || !reflect.DeepEqual(query.Blockers, []ExecutionTarget{task}) {
		t.Fatal(query, err)
	}
	claim, err := r.ClaimProject(t.Context(), ProjectClaimCommand{Project: b.Project, CommandID: "unrelated"})
	if err != nil || claim.Request == nil || claim.Request.Task != other.Tasks[0].ID {
		t.Fatal(claim, err)
	}
	startFromPreview(t, r, caller, mustStartPreview(t, r, caller, task, StartExact), "start-task")
	query, err = r.QueryExecutionTarget(t.Context(), caller, task)
	if err != nil || len(query.Blockers) != 0 {
		t.Fatal(query, err)
	}
}

func TestScopedExecutionExactStartDoesNotResumeApprovedSibling(t *testing.T) {
	r, bundle, caller := scopedControlFixture(t)
	other := otherScopeGoal().Bundle
	if _, err := r.Publish(t.Context(), PublishCommand{Project: bundle.Project, CommandID: "publish-parked-sibling", Bundle: other}); err != nil {
		t.Fatal(err)
	}
	request := ScopePreviewRequest{Project: bundle.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}
	if _, err := r.ApproveExecutionScope(t.Context(), scopeApprovalDraft(t, r, request, "approve-parked-sibling")); err != nil {
		t.Fatal(err)
	}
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
	command.ContinuationReadyRuns = map[string]bool{parked.RunID: true}
	start, err := r.StartExecution(t.Context(), caller, command)
	if err != nil || len(start.Sources) != 0 || len(start.SourceBlockers) != 0 {
		t.Fatal("exact Task start resumed approved sibling", start, err)
	}
}

func TestScopedExecutionStopFencesLiveAuthorityAndTakeover(t *testing.T) {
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
	again := mustStopExecution(t, r, caller, stop)
	if again.Generation != first.Generation {
		t.Fatal(again)
	}
	requireExecutionHeld(t, r, q)
	r.store.runtime.deadlines[q.RunID] = r.store.runtime.policy.Now()
	takeover, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "takeover"})
	if err != nil || takeover.Request != nil {
		t.Fatal(takeover, err)
	}

	preview := mustStartPreview(t, r, caller, target, StartExact)
	startFromPreview(t, r, caller, preview, "start-live")
	startFromPreview(t, r, caller, mustStartPreview(t, r, caller, target, StartExact), "start-live-again")
	stop.CommandID = "new-generation"
	stop.ExpectedGeneration = first.Generation
	second := mustStopExecution(t, r, caller, stop)
	if second.Generation != first.Generation+1 {
		t.Fatal(second)
	}
	bad := stop
	bad.Reason = "changed payload"
	if _, err = r.StopExecution(t.Context(), caller, bad); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal(err)
	}
	stale := StopExecutionCommand{Target: target, CommandID: "stale-generation", ExpectedGeneration: first.Generation, Reason: "stale"}
	if _, err = r.StopExecution(t.Context(), caller, stale); !errors.Is(err, ErrExecutionStartStale) {
		t.Fatal(err)
	}
}

func mustStopExecution(t *testing.T, r Root, caller ExecutionPolicyCaller, command StopExecutionCommand) ExecutionStopReceipt {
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
	authority := ExecutionClaim{Project: q.Project, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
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
			authority := ExecutionClaim{Project: claim.Request.Project, RunID: claim.Request.RunID, Epoch: claim.Request.Epoch, ClaimToken: claim.Request.ClaimToken}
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

func TestScopedExecutionStopReplayDoesNotCancelRestartedAuthority(t *testing.T) {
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
	startFromPreview(t, r, caller, mustStartPreview(t, r, caller, command.Target, StartExact), "restart-after-stop")
	r.store.runtime.deadlines[q.RunID] = r.store.runtime.policy.Now()
	restarted, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "restart-claim"})
	if err != nil || restarted.Request == nil || restarted.Request.RunID != q.RunID || restarted.Request.ClaimToken == q.ClaimToken {
		t.Fatal(restarted, err)
	}
	var stopped int
	if err = r.store.db.QueryRow(`SELECT count(*) FROM flow_execution_stopped_dispatches
 WHERE project=? AND run_id=? AND epoch=? AND claim_token=?`, q.Project, q.RunID, q.Epoch, q.ClaimToken).Scan(&stopped); err != nil || stopped != 0 {
		t.Fatal("takeover retained obsolete dispatch fence", stopped, err)
	}
	mustStopExecution(t, r, caller, command)
	if len(events) != 2 || len(events[0].Dispatches) != 1 || len(events[1].Dispatches) != 0 {
		t.Fatal("historical stop replay targeted restarted authority", events)
	}
}

func TestScopedExecutionEmptyAndCompletedIntent(t *testing.T) {
	r, err := Open(t.Context(), fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(t.Context(), RuntimePolicy{Capacity: 1, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	caller, policy := policyFixture()
	if _, err = r.UpdateExecutionPolicy(t.Context(), caller, policy); err != nil {
		t.Fatal(err)
	}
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

func mustStartPreview(t *testing.T, r Root, caller ExecutionPolicyCaller, target ExecutionTarget, mode ExecutionStartMode) ExecutionStartPreview {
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
	b.Tasks[0].Graph.Revision.ID = "third-task-graph"
	b.Tasks[0].Graph.Nodes[0].ID, b.Tasks[0].Graph.Nodes[0].Key = "third-node", "third-node"
	b.Tasks[0].Graph.CompletionNodes = []NodeID{"third-node"}
	return b
}
