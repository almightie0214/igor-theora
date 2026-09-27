//go:build theora_fixture && windows

package bridge

import (
	"database/sql"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func seedCompletionFailure(t *testing.T, f *sessionFixture) (flow.ExecutionRequest, flow.ExecutionRequest) {
	t.Helper()
	session := f.server.development
	session.cancel()
	<-session.done
	registerConflictTask(t, f, flow.ConflictOriginalImplementer)
	batch, _, err := session.dispatch(t.Context(), 1)
	if err != nil || batch == nil || len(batch.Runs) != 1 {
		t.Fatal("input admission", batch, err)
	}
	if result := <-batch.Runs[0].Done; result.Err != nil {
		t.Fatal("input execution", result.Err)
	}
	source := completionFixtureClaim(t, session, "missing-source")
	stopped := fakeResult(source)
	stopped.Class, stopped.Outcome, stopped.Outputs = "parked", "", nil
	stopped.Reason, stopped.RemainingWork = "runtime_source_missing", "finish the accepted Task"
	if _, err = session.rt.root.flow.Settle(t.Context(), stopped); err != nil {
		t.Fatal(err)
	}
	if _, err = session.rt.root.flow.RequestInvestigation(t.Context(), flow.InvestigationRequest{Project: source.Project, Source: source.RunID, CommandID: "investigate-missing-source"}); err != nil {
		t.Fatal(err)
	}
	analysis := completionFixtureClaim(t, session, "failed-analysis")
	failed := fakeResult(analysis)
	failed.Class, failed.Outcome, failed.Outputs = "fatal_failure", "", nil
	failed.Reason = "analysis_exhausted"
	if _, err = session.rt.root.flow.Settle(t.Context(), failed); err != nil {
		t.Fatal(err)
	}
	return source, analysis
}

func TestTaskCompletionOwnerWaitAndReplay(t *testing.T) {
	f := productPipelineFixture(t)
	source, _ := seedCompletionFailure(t, f)
	session := f.server.development
	target := flow.ExecutionTarget{Kind: flow.TargetTask, Project: source.Project, Goal: source.Goal, Task: source.Task}
	start := sessionStartCommand(t, f.server, target, "owner-wait-start")
	accepted := startSessionExecution(t, f.server, start)
	items, err := session.queryTaskCompletionRecovery(t.Context(), source.Project, nil)
	if err != nil || len(items) != 1 || items[0].Command == nil {
		t.Fatal("missing source was not eligible for owner recovery", items, err)
	}
	command := *items[0].Command
	store := session.rt.agents.store
	session.rt.agents.store = unavailableCompletionStore(t)
	wait, err := session.queryTaskCompletionRecovery(t.Context(), source.Project, nil)
	if err != nil || len(wait) != 1 || wait[0].Command != nil || wait[0].Owner != "studio" || wait[0].Reason == "" || wait[0].WakeCondition == "" {
		t.Fatal("owner read error became fresh eligibility", wait, err)
	}
	if replay := startSessionExecution(t, f.server, start); !reflect.DeepEqual(replay, accepted) {
		t.Fatal("Start replay reopened mutable owner evidence", replay, accepted)
	}
	session.rt.agents.store = store
	receipt, err := session.recoverTaskCompletion(t.Context(), command)
	if err != nil || receipt.Continued {
		t.Fatal("fresh recovery failed", receipt, err)
	}
	session.rt.agents.store = unavailableCompletionStore(t)
	replay, err := session.recoverTaskCompletion(t.Context(), command)
	session.rt.agents.store = store
	if err != nil || !reflect.DeepEqual(receipt, replay) {
		t.Fatal("recovery replay reopened mutable owner evidence", replay, err)
	}
}

func unavailableCompletionStore(t *testing.T) *studio.Store {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	store, err := studio.OpenStore(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	return store
}

func completionFixtureClaim(t *testing.T, session *developmentSession, id string) flow.ExecutionRequest {
	t.Helper()
	material, err := session.material(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := session.rt.root.flow.ClaimProject(t.Context(), flow.ProjectClaimCommand{Project: "project", CommandID: id, Resources: material.resources, ExpectedWork: material.expected, ReplayClass: flow.ReplayUnknown})
	if err != nil || receipt.Request == nil {
		t.Fatal("fixture source claim", receipt, err)
	}
	return *receipt.Request
}
