package bridge

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func startDevelopmentTask(t *testing.T, session *developmentSession, caller flow.ExecutionControlCaller, target flow.ExecutionTarget, id string) flow.ExecutionStartReceipt {
	t.Helper()
	preview, err := session.rt.root.flow.PreviewExecutionStart(t.Context(), caller, flow.ExecutionStartPreviewRequest{Target: target})
	if err != nil {
		t.Fatal(err)
	}
	command := flow.StartExecutionCommand{Target: target, CommandID: id, Mode: preview.Mode, ExpectedHoldGeneration: preview.HoldGeneration,
		ExpectedScopeRevision: preview.ScopeRevision, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.Digest, Reason: "resume stopped task"}
	receipt, err := session.startExecution(t.Context(), caller, command)
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func TestStartRecoveryFailureReplayRequiresNewCommand(t *testing.T) {
	api, _, rt := localAPIFixture(t)
	bundle := harnessBundle()
	if _, err := rt.root.flow.Publish(t.Context(), flow.PublishCommand{Project: bundle.Project, CommandID: "publish-aborted-start", Bundle: bundle}); err != nil {
		t.Fatal(err)
	}
	caller := api.flowCaller()
	preview, err := rt.root.flow.PreviewExecutionStart(t.Context(), caller, flow.ExecutionStartPreviewRequest{Target: flow.ExecutionTarget{Kind: flow.TargetProject, Project: bundle.Project}})
	if err != nil {
		t.Fatal(err)
	}
	command := flow.StartExecutionCommand{Target: preview.Target, CommandID: "aborted-start", Mode: preview.Mode, ExpectedHoldGeneration: preview.HoldGeneration, ExpectedScopeRevision: preview.ScopeRevision, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.Digest, Reason: "fixture Start"}
	if _, err = rt.root.flow.StartExecution(t.Context(), caller, command); err != nil {
		t.Fatal(err)
	}
	if err = rt.root.flow.AbortExecutionStart(t.Context(), bundle.Project, command.CommandID, nil); err != nil {
		t.Fatal(err)
	}
	session := developmentSession{rt: rt, config: DevelopmentSessionConfig{API: api.config}}
	if _, err = session.startExecution(t.Context(), caller, command); !errors.Is(err, flow.ErrExecutionStartStale) {
		t.Fatal(err)
	}
	replacementPreview, err := rt.root.flow.PreviewExecutionStart(t.Context(), caller, flow.ExecutionStartPreviewRequest{Target: command.Target})
	if err != nil {
		t.Fatal(err)
	}
	replacement := flow.StartExecutionCommand{Target: replacementPreview.Target, CommandID: "replacement-start", Mode: replacementPreview.Mode, ExpectedHoldGeneration: replacementPreview.HoldGeneration, ExpectedScopeRevision: replacementPreview.ScopeRevision, ExpectedGraphs: replacementPreview.Graphs, PreviewDigest: replacementPreview.Digest, Reason: "replacement fixture Start"}
	if _, err = rt.root.flow.StartExecution(t.Context(), caller, replacement); err != nil {
		t.Fatal(err)
	}
	if _, err = session.startExecution(t.Context(), caller, command); !errors.Is(err, flow.ErrExecutionStartStale) {
		t.Fatal("aborted command replay succeeded after replacement", err)
	}
}

func TestCanceledStartCleanupEndsExactAuthority(t *testing.T) {
	api, _, rt := localAPIFixture(t)
	bundle := harnessBundle()
	if _, err := rt.root.flow.Publish(t.Context(), flow.PublishCommand{Project: bundle.Project, CommandID: "publish-canceled-cleanup", Bundle: bundle}); err != nil {
		t.Fatal(err)
	}
	caller := api.flowCaller()
	preview, err := rt.root.flow.PreviewExecutionStart(t.Context(), caller, flow.ExecutionStartPreviewRequest{Target: flow.ExecutionTarget{Kind: flow.TargetProject, Project: bundle.Project}})
	if err != nil {
		t.Fatal(err)
	}
	command := flow.StartExecutionCommand{Target: preview.Target, CommandID: "canceled-cleanup", Mode: preview.Mode, ExpectedHoldGeneration: preview.HoldGeneration, ExpectedScopeRevision: preview.ScopeRevision, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.Digest, Reason: "fixture Start"}
	receipt, err := rt.root.flow.StartExecution(t.Context(), caller, command)
	if err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	session := developmentSession{rt: rt, config: DevelopmentSessionConfig{API: api.config}}
	if err = session.abortFailedStart(canceled, receipt, nil); err != nil {
		t.Fatal(err)
	}
	scope, err := rt.root.flow.QueryExecutionScope(t.Context(), bundle.Project)
	if err != nil || scope.Active || scope.EndReason != "start_recovery_failed" {
		t.Fatal(scope, err)
	}
}

func TestSessionWakeIsObservationOnly(t *testing.T) {
	api, token, rt := localAPIFixture(t)
	api.developmentRoutes(&developmentSession{rt: rt, config: DevelopmentSessionConfig{API: api.config}})
	changed := 0
	api.changed = func() { changed++ }
	localResult[sessionObservation](t, api, token, "/api/development/wake", localQuery{Project: "project"})
	if changed != 0 {
		t.Fatal("ordinary wake mutated or signaled execution")
	}
	if response := localRequest(t, api, token, "/api/development/wake", map[string]any{"Project": "project", "ResumeStopped": true}); response.Code != http.StatusBadRequest {
		t.Fatal("removed resume branch remained public", response.Code)
	}
}

func TestSessionWakeKeepsStageMutationRoutesPrivate(t *testing.T) {
	api, token, rt := localAPIFixture(t)
	api.developmentRoutes(&developmentSession{rt: rt, config: DevelopmentSessionConfig{API: api.config}})
	for _, suffix := range []string{"workspace/recover", "gate/confirm-stopped", "reconcile", "integration/settle", "integration/reenter", "resume"} {
		if response := localRequest(t, api, token, "/api/development/"+suffix, localQuery{Project: "project"}); response.Code != http.StatusNotFound {
			t.Fatal("stage recovery route remained public", suffix, response.Code)
		}
	}
}

// The first response can be lost after Flow committed recovery and admitted its
// successor. Retrying the same Start must not plan against that moving source.
func TestStartReplayAfterRecoveryKeepsReceiptAndProgress(t *testing.T) {
	api, rt, command, first, next := completedStartRecoveryFixture(t)
	r, caller := rt.root.flow, api.flowCaller()
	scope, err := r.QueryExecutionScope(t.Context(), command.Target.Project)
	if err != nil {
		t.Fatal(err)
	}
	session := developmentSession{rt: rt, config: DevelopmentSessionConfig{API: api.config}}
	for range 2 {
		wake := session.signal.observe()
		got, replayErr := session.startExecution(t.Context(), caller, command)
		if replayErr != nil || !reflect.DeepEqual(got, first) {
			t.Fatalf("completed recovery replay: receipt=%+v err=%v", got, replayErr)
		}
		select {
		case <-wake:
		default:
			t.Fatal("lost-response replay did not wake execution")
		}
	}
	after, err := r.QueryExecutionScope(t.Context(), command.Target.Project)
	if err != nil || !reflect.DeepEqual(after, scope) || !after.Active {
		t.Fatal("replay changed active scope", after, err)
	}
	result := fakeResult(next)
	result.Outputs = fakeResult(flow.ExecutionRequest{WorkUnit: "produce"}).Outputs
	if _, err = r.Settle(t.Context(), result); err != nil {
		t.Fatal("successor lost authority", err)
	}
	if q := harnessClaim(t, r, "after-replay"); q.Inputs["in"].Type != "text" {
		t.Fatal("original Task did not continue", q)
	}
	changed := command
	changed.Reason += " changed"
	if _, err = session.startExecution(t.Context(), caller, changed); err == nil {
		t.Fatal("same command accepted a different payload")
	}
	changed = command
	changed.CommandID += "-new"
	if _, err = session.startExecution(t.Context(), caller, changed); !errors.Is(err, flow.ErrExecutionStartStale) {
		t.Fatal("new command reused stale preview", err)
	}
}

func completedStartRecoveryFixture(t *testing.T) (*LocalAPI, *bridgeRuntime, flow.StartExecutionCommand, flow.ExecutionStartReceipt, flow.ExecutionRequest) {
	t.Helper()
	api, _, rt := localAPIFixture(t)
	r := rt.root.flow
	harnessPublish(t, r)
	source := harnessClaim(t, r, "replay-source")
	stop := fakeResult(source)
	stop.Class, stop.Reason, stop.Outcome, stop.Outputs = "fatal_failure", "portable_source_unavailable", "", nil
	if _, err := r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	if err := r.AbortExecutionStart(t.Context(), source.Project, "fixture-scope", nil); err != nil {
		t.Fatal(err)
	}
	caller := api.flowCaller()
	preview, err := r.PreviewExecutionStart(t.Context(), caller, flow.ExecutionStartPreviewRequest{Target: flow.ExecutionTarget{Project: source.Project}})
	if err != nil {
		t.Fatal(err)
	}
	command := flow.StartExecutionCommand{Target: preview.Target, CommandID: "lost-response-start", Mode: preview.Mode, ExpectedHoldGeneration: preview.HoldGeneration, ExpectedScopeRevision: preview.ScopeRevision, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.Digest, Reason: "resume original Task"}
	first, err := r.StartExecution(t.Context(), caller, command)
	if err != nil {
		t.Fatal(err)
	}
	recovery, err := r.PlanTaskCompletionRecovery(t.Context(), source.Project, source.Goal, source.Task)
	if err != nil {
		t.Fatal(err)
	}
	binding, err := r.QueryTaskCompletionRecoveryBinding(t.Context(), recovery)
	if err != nil {
		t.Fatal(err)
	}
	recovery.OwnerEvidence = &flow.TaskCompletionOwnerEvidence{FreshEligible: true, Sources: binding.Sources}
	if _, err = r.RecoverTaskCompletion(t.Context(), recovery); err != nil {
		t.Fatal(err)
	}
	next := harnessClaim(t, r, "replay-successor")
	return api, rt, command, first, next
}

func TestStartReplayCannotWakeHeldScope(t *testing.T) {
	api, rt, command, first, _ := completedStartRecoveryFixture(t)
	r, caller := rt.root.flow, api.flowCaller()
	if _, err := r.StopExecution(t.Context(), caller, flow.StopExecutionCommand{Target: command.Target, CommandID: "stop-replay", Reason: "operator stop"}); err != nil {
		t.Fatal(err)
	}
	session := developmentSession{rt: rt, config: DevelopmentSessionConfig{API: api.config}}
	before, err := r.QueryExecutionScope(t.Context(), command.Target.Project)
	if err != nil {
		t.Fatal(err)
	}
	wake := session.signal.observe()
	got, err := session.startExecution(t.Context(), caller, command)
	if err != nil || !reflect.DeepEqual(got, first) {
		t.Fatal("held replay lost original receipt", err)
	}
	select {
	case <-wake:
		t.Fatal("held replay woke execution")
	default:
	}
	after, err := r.QueryExecutionScope(t.Context(), command.Target.Project)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("held replay changed scope", err)
	}
	caller.Operator = false
	if _, err = session.startExecution(t.Context(), caller, command); err == nil {
		t.Fatal("unauthorized caller reused receipt")
	}
}

func TestStartRecoveryRaceUsesCommittedReceipt(t *testing.T) {
	api, rt, _, first, _ := completedStartRecoveryFixture(t)
	session := developmentSession{rt: rt, config: DevelopmentSessionConfig{API: api.config}}
	// This is the immutable path snapshot read before another owner completed
	// recovery. The successor is now active; planning it again returns not_found.
	if err := session.recoverExplicitStart(t.Context(), first); err != nil {
		t.Fatal("concurrent recovery receipt was ignored", err)
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := session.recoverExplicitStart(canceled, first); err != nil {
		t.Fatal("lost response after commit was treated as failed recovery", err)
	}
}
