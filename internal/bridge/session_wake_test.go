package bridge

import (
	"context"
	"errors"
	"net/http"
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
