package bridge

import (
	"bytes"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func publicWakeFixture(t *testing.T) (*LocalAPI, string, *bridgeRuntime, flow.ExecutionRequest, sessionWakeCommand) {
	t.Helper()
	api, token, rt := localAPIFixture(t, true)
	api.developmentRoutes(&developmentSession{rt: rt, config: DevelopmentSessionConfig{API: api.config}})
	harnessPublish(t, rt.root.flow)
	localResult[flow.ExecutionPolicyReceipt](t, api, token, "/api/flow/policy", flow.UpdateExecutionPolicyCommand{
		Project: "project", CommandID: "wake-policy", ExpectedRevision: 1, Limits: flow.ExecutionLimits{Concurrency: 1}, Reason: "within current operator ceiling"})
	q := harnessClaim(t, rt.root.flow, "stopped-work")
	result := fakeResult(q)
	result.Class, result.EffectState, result.Reason = "effect_unknown", "unknown", "cancelled"
	result.Outputs, result.Outcome = nil, ""
	if _, err := rt.root.flow.Settle(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	projection := localResult[ExecutionProjection](t, api, token, "/api/execution/query", ExecutionProjectionRequest{Project: q.Project, Goal: q.Goal, Limit: 100})
	if projection.Flow.Data == nil {
		t.Fatal("missing Flow projection")
	}
	owner := projection.Flow.Data
	var graph flow.GraphRevision
	for _, task := range owner.Runtime.Snapshot.Bundle.Tasks {
		if task.ID == q.Task {
			graph = task.Graph.Revision
		}
	}
	c := sessionWakeCommand{Project: q.Project, Goal: q.Goal, Task: q.Task, CommandID: "operator-task-resume", ResumeStopped: true,
		ExpectedRevision: graph, ExpectedScopeRevision: owner.Scope.Revision, ExpectedControlRevision: owner.Control.Revision}
	return api, token, rt, q, c
}

func TestSessionWakeRecordsTaskIntentWithoutClearingUnknown(t *testing.T) {
	api, token, rt, q, c := publicWakeFixture(t)
	var before []byte
	if err := rt.database.QueryRow(`SELECT result FROM flow_runs WHERE id=?`, q.RunID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	first := localResult[flow.ExecutionWakeReceipt](t, api, token, "/api/development/wake", c)
	if first.Kind != "execution_wake" || first.Goal != q.Goal || first.Task != q.Task || len(first.Sources) != 1 || first.Sources[0].Run != q.RunID {
		t.Fatal("task request did not bind original stopped source", first)
	}
	localResult[sessionObservation](t, api, token, "/api/development/wake", sessionWakeCommand{Project: q.Project})
	after := localResult[flow.RuntimeQuery](t, api, token, "/api/flow/runtime/query", localQuery{Project: q.Project, Goal: q.Goal})
	if after.Nodes[q.Node].LatestRun != q.RunID || after.Nodes[q.Node].RunState != "suspended" || after.Nodes[q.Node].SlotState != "quarantined" {
		t.Fatal("public intent or ordinary wake cleared unknown/cancelled source", after.Nodes[q.Node])
	}
	var retained []byte
	if err := rt.database.QueryRow(`SELECT result FROM flow_runs WHERE id=?`, q.RunID).Scan(&retained); err != nil || !bytes.Equal(before, retained) {
		t.Fatal("original result changed", err)
	}
	pause := flow.SetExecutionPausedCommand{Project: q.Project, CommandID: "pause-after-wake", ExpectedRevision: c.ExpectedControlRevision,
		ExpectedScopeRevision: c.ExpectedScopeRevision, Paused: true, Reason: "stop admission"}
	localResult[flow.ExecutionControlReceipt](t, api, token, "/api/flow/control", pause)
	replay := localResult[flow.ExecutionWakeReceipt](t, api, token, "/api/development/wake", c)
	if !reflect.DeepEqual(first, replay) {
		t.Fatal("response-loss replay changed task intent", first, replay)
	}
	c.CommandID = "fresh-wake-while-paused"
	if response := localRequest(t, api, token, "/api/development/wake", c); response.Code != http.StatusConflict {
		t.Fatal("pause bypass", response.Code, response.Body.String())
	}
}

func TestSessionWakeCurrentRevisionAndPublicAuthorityFences(t *testing.T) {
	api, token, _, _, original := publicWakeFixture(t)
	for _, tc := range []struct {
		name   string
		mutate func(*sessionWakeCommand)
	}{
		{"graph", func(c *sessionWakeCommand) { c.ExpectedRevision.Revision++ }},
		{"scope", func(c *sessionWakeCommand) { c.ExpectedScopeRevision++ }},
		{"control", func(c *sessionWakeCommand) { c.ExpectedControlRevision++ }},
		{"different-task", func(c *sessionWakeCommand) { c.Task = "B" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := original
			c.CommandID += "-" + tc.name
			tc.mutate(&c)
			if response := localRequest(t, api, token, "/api/development/wake", c); response.Code != http.StatusConflict {
				t.Fatal("stale/different source accepted", response.Code, response.Body.String())
			}
		})
	}
	for _, field := range []string{"Run", "SourceRun", "Reservation", "BudgetReference", "MaxRounds", "Gate", "Cancelled"} {
		body := map[string]any{}
		raw, _ := json.Marshal(original)
		_ = json.Unmarshal(raw, &body)
		body[field] = "not-public-authority"
		if response := localRequest(t, api, token, "/api/development/wake", body); response.Code != http.StatusBadRequest {
			t.Fatal("owner-only field exposed", field, response.Code)
		}
	}
	foreign := original
	foreign.Project = "foreign"
	if response := localRequest(t, api, token, "/api/development/wake", foreign); response.Code != http.StatusForbidden {
		t.Fatal("Project fence", response.Code)
	}
}

func TestSessionWakeReplacesStageMutationRoutes(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	api.developmentRoutes(&developmentSession{rt: rt, config: DevelopmentSessionConfig{API: api.config}})
	for _, suffix := range []string{"workspace/recover", "gate/confirm-stopped", "reconcile", "integration/settle", "integration/reenter", "resume"} {
		if response := localRequest(t, api, token, "/api/development/"+suffix, localQuery{Project: "project"}); response.Code != http.StatusNotFound {
			t.Fatal("stage recovery route remained public", suffix, response.Code)
		}
	}
	changed := 0
	api.changed = func() { changed++ }
	localResult[sessionObservation](t, api, token, "/api/development/query", localQuery{Project: "project"})
	if changed != 0 {
		t.Fatal("query woke execution")
	}
	localResult[sessionObservation](t, api, token, "/api/development/wake", sessionWakeCommand{Project: "project"})
	if changed != 1 {
		t.Fatal("normal wake did not use existing session signal")
	}
}
