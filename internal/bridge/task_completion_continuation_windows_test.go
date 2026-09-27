//go:build theora_fixture && windows

package bridge

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestTaskCompletionFreshRunContinuesThroughBridge(t *testing.T) {
	f := productPipelineFixture(t)
	source, analysis := seedCompletionFailure(t, f)
	session := f.server.development
	startCompletionFreshRecovery(t, f, source)
	installCompletionStopModel(t, f)
	first := dispatchCompletionRun(t, session)
	old, err := session.rt.agents.store.NodeRunManifest(t.Context(), string(source.Project), first.RunID)
	if err != nil || old.Admission.Recovery == nil || first.FreshRecovery == nil {
		t.Fatal("fresh recovery did not reach Studio", old, err)
	}
	detail, err := session.rt.root.flow.QueryRunDetail(t.Context(), first.Project, first.Goal, first.RunID)
	if err != nil || detail.Class != "parked" || detail.Stop == nil {
		t.Fatal("fresh execution did not retain resumable work", detail, err)
	}
	before := projectRunBudget(t, f, old)
	if len(before.InvocationMeters) == 0 || len(before.SettlementUnsettled) != 0 {
		t.Fatal("fresh execution did not settle charged usage", before)
	}
	if _, err = session.rt.root.flow.ResumeParked(t.Context(), flow.ResumeParkedCommand{Project: first.Project, CommandID: "continue-recovered-work", ExpectedRun: first.RunID}); err != nil {
		t.Fatal(err)
	}
	second := dispatchCompletionRun(t, session)
	assertCompletionContinuation(t, f, old, before, first, second)
	assertCompletionHistory(t, f, source, analysis)
	assertCompletionExecutionQueries(t, f, source)
}

func startCompletionFreshRecovery(t *testing.T, f *sessionFixture, source flow.ExecutionRequest) {
	t.Helper()
	session := f.server.development
	target := flow.ExecutionTarget{Kind: flow.TargetTask, Project: source.Project, Goal: source.Goal, Task: source.Task}
	startSessionExecution(t, f.server, sessionStartCommand(t, f.server, target, "completion-continuation-start"))
	items, err := session.queryTaskCompletionRecovery(t.Context(), source.Project, nil)
	if err != nil || len(items) != 1 || items[0].Command == nil {
		t.Fatal("missing fresh recovery command", items, err)
	}
	if receipt, err := session.recoverTaskCompletion(t.Context(), *items[0].Command); err != nil || receipt.Continued {
		t.Fatal("fresh recovery failed", receipt, err)
	}
}

func assertCompletionContinuation(t *testing.T, f *sessionFixture, old studio.RunManifest, before studio.BudgetSummary, first, second flow.ExecutionRequest) {
	t.Helper()
	session := f.server.development
	next, err := session.rt.agents.store.NodeRunManifest(t.Context(), string(second.Project), second.RunID)
	if err != nil || second.ContinuationRun != first.RunID || !reflect.DeepEqual(second.FreshRecovery, first.FreshRecovery) {
		t.Fatal("ordinary continuation lost its recovery ancestry", next, err)
	}
	wantSeal, wantBudget := *old.Admission.Recovery, old.Admission.Budget
	wantSeal.PreviousRun, wantBudget.PreviousRun = old.ID, old.ID
	if next.Admission.Lane != old.Admission.Lane || next.Admission.Execution.Workspace != old.Admission.Execution.Workspace || !reflect.DeepEqual(next.Admission.Budget, wantBudget) || !reflect.DeepEqual(next.Admission.Recovery, &wantSeal) {
		t.Fatal("continuation changed workspace, Lane, account predecessor or recovery seal")
	}
	after := projectRunBudget(t, f, next)
	if !preservedBudgetLineage(before, after) {
		t.Fatal("continuation reset cumulative accounting", before, after)
	}
	detail, err := session.rt.root.flow.QueryRunDetail(t.Context(), second.Project, second.Goal, second.RunID)
	if err != nil || detail.Class != "success" {
		t.Fatal("continued implementation did not finish", detail, err)
	}
}

func assertCompletionExecutionQueries(t *testing.T, f *sessionFixture, source flow.ExecutionRequest) {
	t.Helper()
	var projection ExecutionProjection
	f.api(t, "/api/execution/query", ExecutionProjectionRequest{Project: source.Project, Goal: source.Goal, Limit: studio.MaxQueryEntries}, &projection)
	if projection.Studio.Status != "ok" || projection.Studio.Data == nil || len(projection.Studio.Data.Runs) != 2 {
		t.Fatal("continued account made execution history unavailable", projection.Studio)
	}
	var controls ExecutionControlProjection
	f.api(t, "/api/execution/control/query", localQuery{Project: source.Project}, &controls)
	if len(controls.Targets) != 3 {
		t.Fatal("continued account lost Project, Goal or Task controls", controls)
	}
}

func installCompletionStopModel(t *testing.T, f *sessionFixture) {
	t.Helper()
	var stopped atomic.Bool
	model := httptest.NewServer(projectBudgetModel(t, func(w http.ResponseWriter, r *http.Request) {
		if stopped.CompareAndSwap(false, true) {
			body, _ := json.Marshal(studio.LoopOutput{Contract: "implementation_result", Summary: "recovered workspace inspected", Stop: &studio.WorkStop{Reason: "input clarification required", Completed: []string{"inspected recovered workspace"}, Remaining: []string{"finish implementation"}, Evidence: []string{"accepted specification"}, ResumeCondition: "input is clarified", NextAction: "resume implementation"}})
			fmt.Fprint(w, developmentStream(string(body), "", ""))
			return
		}
		f.model(w, r)
	}, nil))
	t.Cleanup(model.Close)
	studio.UseCodexFixtureTransport(f.server.runtime.agents.store, &http.Client{Transport: developmentWire{newProductionWireFixture(t), model.Client(), model.URL}})
	f.server.runtime.agents = newAgentRuntime(f.server.runtime.root)
}

func dispatchCompletionRun(t *testing.T, session *developmentSession) flow.ExecutionRequest {
	t.Helper()
	batch, _, err := session.dispatch(t.Context(), 1)
	if err != nil || batch == nil || len(batch.Runs) != 1 {
		t.Fatal("ordinary Bridge dispatch", batch, err)
	}
	if result := <-batch.Runs[0].Done; result.Err != nil {
		t.Fatal("ordinary Bridge execution", result.Err)
	}
	return batch.Runs[0].Request
}
