package bridge

import (
	"net/http"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func startDevelopmentTask(t *testing.T, session *developmentSession, caller flow.ExecutionPolicyCaller, target flow.ExecutionTarget, id string) flow.ExecutionStartReceipt {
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

func TestSessionWakeIsObservationOnly(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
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
	api, token, rt := localAPIFixture(t, true)
	api.developmentRoutes(&developmentSession{rt: rt, config: DevelopmentSessionConfig{API: api.config}})
	for _, suffix := range []string{"workspace/recover", "gate/confirm-stopped", "reconcile", "integration/settle", "integration/reenter", "resume"} {
		if response := localRequest(t, api, token, "/api/development/"+suffix, localQuery{Project: "project"}); response.Code != http.StatusNotFound {
			t.Fatal("stage recovery route remained public", suffix, response.Code)
		}
	}
}
