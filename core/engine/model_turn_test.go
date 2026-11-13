package engine

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
)

func TestModelTurn(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name, mode, sent, served string
		chain, current           []string
		want                     []string
		basis, selected          int
		cycle                    bool
		reason                   string
	}{
		{"two", "response", "a", "", []string{"a", "b"}, nil, []string{"b", "a"}, 0, 1, false, "next"},
		{"fallback not served", "response", "b", "a", []string{"a", "b", "c"}, nil, []string{"c", "a", "b"}, 1, 2, false, "next"},
		{"last", "response", "c", "", []string{"a", "b", "c"}, nil, []string{"a", "b", "c"}, 2, 0, true, "next"},
		{"single", "response", "a", "", []string{"a"}, nil, []string{"a"}, 0, 0, true, "next"},
		{"before send", "planned", "", "", []string{"a", "b"}, nil, []string{"b", "a"}, 0, 1, false, "next"},
		{"basis deleted", "response", "b", "", []string{"a", "b"}, []string{"c", "a"}, []string{"c", "a"}, -1, 0, false, "basis_changed"},
		{"old unrecorded", "missing", "", "", []string{"a", "b"}, nil, []string{"a", "b"}, -1, 0, false, "basis_missing"},
		{"new settings", "response", "a", "", []string{"a", "b"}, []string{"c", "a", "b"}, []string{"b", "c", "a"}, 1, 2, false, "next"},
	} {
		t.Run(row.name, parallelFixtureBubble(func(t *testing.T) {

			f := newFixture(t, oneTask(), nil)
			f.e.deps.Roles.Implementer = turnTestRole(row.chain)
			a, source := turnFailure(t, f, row.mode, row.sent, row.served)
			if row.current != nil {
				f.e.deps.Roles.Implementer = turnTestRole(row.current)
			}
			f.e.settingsVersion = 7
			state, err := f.db.TaskExecution(f.ctx, ref(a.task))
			designOK(t, err)
			plan, err := f.e.nextModelTurn(f.ctx, a, source, state.Generation)
			designOK(t, err)
			if plan.BasisIndex != row.basis || plan.SelectedIndex != row.selected || plan.Cycle != row.cycle || plan.Reason != row.reason || plan.SettingsVersion != 7 {
				t.Fatalf("plan = %+v", plan)
			}
			cycles, err := f.db.FailureChoiceNotices(f.ctx)
			designOK(t, err)
			if len(cycles) != 0 {
				t.Fatal("planning produced a cycle", cycles)
			}
			designOK(t, recordFixtureModelTurn(t, f, a, plan))
			// The saved plan belongs to an already-admitted historical next attempt.
			executionSQL(t, f, `UPDATE tasks SET status='ready',attempt=2,blocked_reason=NULL WHERE goal_id='g1' AND id='t1'`)
			turnOpenAgain(t, f)
			// Later settings must not replace the persisted implementation plan.
			f.e.deps.Roles.Implementer = turnTestRole([]string{"unrelated"})
			f.e.deps.Roles.Reviewer.Model = "new-reviewer"
			f.provider.set("t1/new-reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				resp := passPacketReview(req)
				resp.Provider, resp.Model = req.Provider, req.Model
				return resp, nil
			})
			f.e.deps.Limits.MaxFixRounds = 2
			f.setGate(gateArgs("content", "t1.txt", "fixed\n"))
			seen := make(chan codex.Request, 2)
			firstCall := f.provider.count("t1/" + row.want[0])
			f.provider.set("t1/"+row.want[0], func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				seen <- req
				body := "bad\n"
				if n > firstCall {
					body = "fixed\n"
				}
				resp := writeSubmit("t1.txt", body)
				resp.Provider, resp.Model = req.Provider, req.Model
				return resp, nil
			})
			f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
			out := f.e.attempt(f.ctx, f.task("t1"), nil)
			if out.err != nil || out.event.Kind != graph.AttemptMerged {
				t.Fatalf("next attempt = %+v; %s", out, f.log.String())
			}
			for i := 0; i < 2; i++ {
				req := awaitSignal(t, f.waitCtx, seen)
				assertTurnRequest(t, req, row.want)
				assertTurnPolicy(t, req, plan.Chain)
			}
			// Each round's review uses the later reviewer setting, so the failing gate round and the passing one both ask it.
			if f.provider.count("t1/new-reviewer") != 2 {
				t.Fatal("implementation plan froze reviewer settings")
			}
		}))
	}
	t.Run("refresh and checkpoint are not the basis", caseTurnNonMain)
	t.Run("compare stays fixed", caseTurnCompare)
	t.Run("interrupted attempt reentry", caseTurnReentry)
	t.Run("missing chain waits for setup", fixtureBubble(func(t *testing.T) {
		f := newFixture(t, oneTask(), nil)
		f.e.deps.Roles.Implementer = Role{}
		_, err := f.e.nextModelTurn(f.ctx, f.e.newAttempt(f.task("t1"), nil), 1, 0)
		if err == nil {
			t.Fatal("empty chain accepted")
		}
	}))
}

func turnTestRole(names []string) Role {
	var role Role
	for i, name := range names {
		target := codex.Target{Provider: "codex", Model: name, Effort: "high", ServiceTier: "priority", ContextTokens: 166667 + i}
		if i == 0 {
			role = Role{Provider: target.Provider, Model: name, Effort: target.Effort, ServiceTier: target.ServiceTier, ContextTokens: target.ContextTokens}
		} else {
			role.Fallback = append(role.Fallback, target)
		}
	}
	return role
}

func turnFailure(t *testing.T, f *fixture, mode, sent, served string) (*attemptState, int64) {
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("t1"), nil)
	if mode != "response" {
		if mode == "planned" {
			designOK(t, f.e.openStage(f.ctx, a, "prepare"))
		} else {
			id, err := f.db.StartRun(f.ctx, store.Run{GoalID: f.goalID, TaskID: "t1", Attempt: 1, Round: 1, Stage: "prepare", StartedAt: f.clock.Now()})
			designOK(t, err)
			a.runID = id
		}
		id := a.runID
		designOK(t, f.db.FinishRun(f.ctx, id, "failed", graph.InternalError, `{}`, f.clock.Now()))
		return a, id
	}
	f.e.deps.Limits.MaxFixRounds = 1
	f.setGate(gateArgs("fail"))
	f.provider.set("t1/"+f.e.deps.Roles.Implementer.Model, func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		resp := writeSubmit("t1.txt", "first\n")
		resp.Provider, resp.Model = "codex", sent
		if served != "" {
			resp.Served = []string{served}
		}
		return resp, nil
	})
	cause := f.e.runAttemptStages(f.ctx, a, true)
	if failure(cause) != graph.GateFailed {
		t.Fatalf("source attempt = %v; %s", cause, f.log.String())
	}
	source := a.runID
	designOK(t, f.e.abortConflict(f.ctx, a))
	patch, err := f.e.salvage(f.ctx, a)
	designOK(t, err)
	designOK(t, f.e.closeStage(f.ctx, a, cause, patch))
	return a, source
}

func turnOpenAgain(t *testing.T, f *fixture) {
	designOK(t, f.db.Close())
	db, err := store.Open(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	f.db, f.e.deps.Store, f.deps.Store = db, db, db
}

func assertTurnRequest(t *testing.T, req codex.Request, want []string) {
	names := []string{req.Model}
	for _, target := range req.Fallback {
		names = append(names, target.Model)
	}
	if !reflect.DeepEqual(names, want) || req.Effort != "high" || req.ServiceTier != "priority" || req.ContextTokens <= 0 {
		t.Fatalf("request order/policy = %v %s/%s/%d; want %v", names, req.Effort, req.ServiceTier, req.ContextTokens, want)
	}
}

func caseTurnNonMain(t *testing.T) { synctest.Test(t, bubblecaseTurnNonMain) }

func bubblecaseTurnNonMain(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Roles.Implementer = turnTestRole([]string{"a", "b", "c"})
	a, source := turnFailure(t, f, "response", "b", "a")
	run := runsAt(f.runs("t1"), "implement")[0].ID
	for _, request := range []codex.Request{{Refresh: true}, {Instructions: agent.CheckpointInstructions, OutputSchema: json.RawMessage(`{}`)}} {
		appendRestartEvent(t, f, run, agent.ModelRequest, request, f.clock.Now())
		resp := codex.Response{Provider: "codex", Model: "c", Refresh: request.Refresh}
		var recorded any = resp
		if request.Refresh {
			recorded = agent.RefreshResponse(resp, f.clock.Now())
		}
		appendRestartEvent(t, f, run, agent.ModelResponse, recorded, f.clock.Now())
	}
	plan, err := f.e.nextModelTurn(f.ctx, a, source, 0)
	designOK(t, err)
	if plan.BasisModel != "b" || plan.SelectedIndex != 2 || plan.Cycle {
		t.Fatal(plan)
	}
}

func caseTurnCompare(t *testing.T) { synctest.Test(t, bubblecaseTurnCompare) }

func bubblecaseTurnCompare(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	meta := compareMeta{Source: "source/task", Pair: 1, Base: f.base, Arm: "arm", Role: turnTestRole([]string{"a", "b"}),
		Reviewer: f.e.deps.Roles.Reviewer, Grader: f.e.deps.Roles.Reviewer, Without: []string{"delegate"}}
	before, err := json.Marshal(meta)
	designOK(t, err)
	task := f.task("t1")
	task.Compare, task.Attempt = string(before), 1
	a := f.e.newAttempt(task, nil)
	plan, err := f.e.nextModelTurn(f.ctx, a, 1, 0)
	designOK(t, err)
	if plan.Cycle || plan.SelectedIndex != 0 || plan.Reason != "compare" {
		t.Fatal(plan)
	}
	role, err := turnRole(plan)
	designOK(t, err)
	if !reflect.DeepEqual(role, meta.Role) {
		t.Fatal(role)
	}
	a.modelTurn = &Role{Provider: "wrong", Model: "wrong"}
	f.e.deps.Roles.Implementer = turnTestRole([]string{"changed"})
	spec := f.e.roleSpec(f.ctx, a, "implementer", f.e.settings())
	assertTurnRequest(t, codex.Request{Model: spec.Model, Effort: spec.Effort, ServiceTier: spec.ServiceTier, ContextTokens: spec.ContextTokens, Fallback: spec.Fallback}, []string{"a", "b"})
	after, err := json.Marshal(a.compare)
	designOK(t, err)
	if string(after) != string(before) || a.task.Compare != string(before) {
		t.Fatal("comparison metadata changed")
	}
	seen := make(chan codex.Request, 1)
	f.provider.set("t1/a", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		seen <- req
		resp := writeSubmit("t1.txt", "compare\n")
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	next := a.task
	next.Attempt = 2
	executionSQL(t, f, `UPDATE tasks SET attempt=?,status='running',execution_selected=1 WHERE goal_id='g1' AND id='t1'`, next.Attempt)
	a = f.e.newAttempt(next, nil)
	out := f.e.runAttempt(f.ctx, a, true)
	if out.err != nil || out.event.Kind != graph.ReviewPassed {
		t.Fatalf("compare next attempt = %+v; %s", out, f.log.String())
	}
	assertTurnRequest(t, awaitSignal(t, f.waitCtx, seen), []string{"a", "b"})
	after, err = json.Marshal(a.compare)
	designOK(t, err)
	if string(after) != string(before) || a.base != meta.Base {
		t.Fatal("compare request changed fixed metadata/base")
	}
}
