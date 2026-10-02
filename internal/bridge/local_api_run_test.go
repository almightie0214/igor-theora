package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func admitDetailFixture(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest, tools ...crew.ToolID) studio.RunManifest {
	t.Helper()
	ctx := context.Background()
	publish := crewRuntimeFixture(t)
	revision, err := rt.root.crew.Publish(ctx, publish)
	if err != nil {
		t.Fatal(err)
	}
	b := AgentBinding{ExecutorKey: q.ExecutorKey, Crew: crew.ResolveRequest{Project: "project", Revision: revision.Revision, ConfigDigest: revision.Digest, Agent: crew.AgentID(publish.Registry.Roles[0].ID), Tools: tools}, Execution: studio.ExecutionScope{Workspace: t.TempDir(), ScopeDigest: [32]byte{1}}, ContextView: "initial", Budget: studio.BudgetSnapshot{Source: "project"}, Output: flow.Port{Name: "out", Type: "text"}, Outcome: "done"}
	m, err := rt.agents.admit(ctx, q, b)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestLocalAPIRunDetailFence(t *testing.T) {
	api, token, rt := localAPIFixture(t)
	harnessPublish(t, rt.root.flow)
	run := harnessClaim(t, rt.root.flow, "detail-claim")
	manifest := admitDetailFixture(t, rt, run)
	harnessSettle(t, rt.root.flow, run)
	agentQuery := localRunQuery{Project: "project", Goal: "goal", Run: run.RunID, Agent: manifest.ID, Limit: 10}
	agent := localResult[studio.RunDetail](t, api, token, "/api/run/agent/query", agentQuery)
	if agent.Manifest.ManifestDigest != manifest.Digest || agent.Manifest.Execution != run.RunID {
		t.Fatal(agent)
	}
	checkpoints := localResult[studio.RunCheckpoints](t, api, token, "/api/run/checkpoints/query", agentQuery)
	if checkpoints.Run != manifest.ID || len(checkpoints.Entries) != 0 {
		t.Fatal(checkpoints)
	}
	q := localRunQuery{Project: "project", Goal: "goal", Run: run.RunID, Limit: 10}
	got := localResult[flow.RunDetail](t, api, token, "/api/run/query", q)
	if got.Run.Run != run.RunID || got.Run.State != "succeeded" || len(got.Artifacts) == 0 {
		t.Fatal(got)
	}
	raw, _ := json.Marshal(got)
	if strings.Contains(string(raw), run.ClaimToken) {
		t.Fatal("claim token leaked")
	}
	q.Project = "foreign"
	if w := localRequest(t, api, token, "/api/run/query", q); w.Code != 403 {
		t.Fatal(w.Code)
	}
	q.Project, q.Goal = "project", "foreign"
	if w := localRequest(t, api, token, "/api/run/query", q); w.Code == 200 {
		t.Fatal("foreign Goal exposed")
	}
	q.Goal, q.Agent = "goal", "foreign"
	for _, route := range []string{"/api/run/agent/query", "/api/run/log/query", "/api/run/checkpoints/query"} {
		if w := localRequest(t, api, token, route, q); w.Code == 200 {
			t.Fatal("unbound Agent exposed", route)
		}
		if w := localRequest(t, api, "wrong", route, q); w.Code != 401 {
			t.Fatal("authentication bypass", route, w.Code)
		}
	}
}

func TestLocalAPIRunDetailShowsWorkStop(t *testing.T) {
	api, token, rt := localAPIFixture(t)
	harnessPublish(t, rt.root.flow)
	run := harnessClaim(t, rt.root.flow, "stop-claim")
	stop := &flow.WorkStop{Reason: "permission required", Completed: []string{"read source"}, Remaining: []string{"write fix"}, Evidence: []string{"crew denial"}, ResumeCondition: "permission is approved", NextAction: "request approval"}
	wantNext := stop.NextAction
	c := agentResultCommand(run)
	c.Class, c.EffectState, c.Reason, c.RemainingWork, c.Stop = "parked", "settled", "work_blocked", "write fix", stop
	if _, err := rt.root.flow.Settle(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.root.flow.Settle(t.Context(), c); err != nil {
		t.Fatal("same stop did not replay", err)
	}
	stop.NextAction = "changed after settlement"
	if _, err := rt.root.flow.Settle(t.Context(), c); !errors.Is(err, flow.ErrIdempotencyConflict) {
		t.Fatal("changed stop replay accepted", err)
	}
	got := localResult[flow.RunDetail](t, api, token, "/api/run/query", localRunQuery{Project: "project", Goal: "goal", Run: run.RunID, Limit: 10})
	if got.Class != "parked" || got.Stop == nil || got.Stop.NextAction != wantNext || len(got.Artifacts) != 0 {
		t.Fatal(got)
	}
}

func TestLocalAPIPublicToolDetailTaskAndAuthFence(t *testing.T) {
	api, token, rt := localAPIFixture(t)
	harnessPublish(t, rt.root.flow)
	run := harnessClaim(t, rt.root.flow, "public-tool-claim")
	manifest := admitDetailFixture(t, rt, run)
	q := localRunQuery{Project: "project", Goal: "goal", Task: flow.TaskID(run.Task), Run: run.RunID, Agent: manifest.ID, Dispatch: "missing", Call: "PRIVATE_CALL", Limit: 10}
	// Missing details are a fixed public not_found response, never diagnostics.
	response := localRequest(t, api, token, "/api/run/tool/query", q)
	if response.Code != 404 || strings.Contains(response.Body.String(), "PRIVATE_CALL") {
		t.Fatal(response.Code, response.Body.String())
	}
	q.Task = "foreign"
	response = localRequest(t, api, token, "/api/run/tool/query", q)
	if response.Code != 404 {
		t.Fatal("foreign Task accepted", response.Code)
	}
	q.Project = "foreign"
	if response = localRequest(t, api, token, "/api/run/tool/query", q); response.Code != 403 {
		t.Fatal(response.Code)
	}
	if response = localRequest(t, api, "wrong", "/api/run/tool/query", q); response.Code != 401 {
		t.Fatal(response.Code)
	}
}
