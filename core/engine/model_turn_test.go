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

type modelTurnCase struct {
	name, mode, sent, served string
	step                     int
	chain, current, later    []string
	want                     []string
}

func TestModelTurn(t *testing.T) {
	t.Parallel()
	for _, row := range []modelTurnCase{
		{"step 1 keeps first", "response", "a", "", 1, []string{"a", "b"}, nil, nil, []string{"a", "b"}},
		{"step 1 keeps fallback", "response", "b", "a", 1, []string{"a", "b", "c"}, nil, nil, []string{"b", "c", "a"}},
		{"step 1 keeps last", "response", "c", "", 1, []string{"a", "b", "c"}, nil, nil, []string{"c", "a", "b"}},
		{"step 1 single", "response", "a", "", 1, []string{"a"}, nil, nil, []string{"a"}},
		{"two", "response", "a", "", 2, []string{"a", "b"}, nil, nil, []string{"b", "a"}},
		{"fallback not served", "response", "b", "a", 2, []string{"a", "b", "c"}, nil, nil, []string{"c", "a", "b"}},
		{"last", "response", "c", "", 2, []string{"a", "b", "c"}, nil, nil, []string{"a", "b", "c"}},
		{"single", "response", "a", "", 2, []string{"a"}, nil, nil, []string{"a"}},
		{"before send", "planned", "", "", 2, []string{"a", "b"}, nil, nil, []string{"b", "a"}},
		{"basis deleted", "response", "b", "", 2, []string{"a", "b"}, []string{"c", "a"}, nil, []string{"c", "a"}},
		{"old unrecorded", "missing", "", "", 2, []string{"a", "b"}, nil, nil, []string{"a", "b"}},
		{"new settings", "response", "a", "", 2, []string{"a", "b"}, []string{"c", "a", "b"}, nil, []string{"b", "c", "a"}},
		{"later chain", "response", "a", "", 2, []string{"a", "b"}, nil, []string{"x", "a", "y"}, []string{"y", "x", "a"}},
		{"later basis deleted", "response", "a", "", 2, []string{"a", "b"}, nil, []string{"x"}, []string{"x"}},
		{"later single expanded", "response", "a", "", 2, []string{"a"}, nil, []string{"x", "a"}, []string{"x", "a"}},
	} {
		t.Run(row.name, parallelFixtureBubble(func(t *testing.T) { checkModelTurnCase(t, row) }))
	}
	t.Run("legacy note without step", caseTurnLegacyNote)
	t.Run("settings between runs", fixtureBubble(caseTurnSettingsBetweenRuns))
	t.Run("refresh and checkpoint are not the basis", caseTurnNonMain)
	t.Run("last run basis", caseTurnLastRunBasis)
	t.Run("failure cause", caseTurnCause)
	t.Run("compare stays fixed", caseTurnCompare)
	t.Run("interrupted attempt reentry", caseTurnReentry)
	t.Run("missing chain waits for setup", fixtureBubble(func(t *testing.T) {
		f := newFixture(t, oneTask(), nil)
		f.e.deps.Roles.Implementer = Role{}
		_, err := f.e.nextModelTurn(f.ctx, f.e.newAttempt(f.task("T-1"), nil), 1, 0)
		if err == nil || err.Error() != "model turn requires implementer setup" {
			t.Fatalf("empty chain error = %v", err)
		}
	}))
}

func checkModelTurnCase(t *testing.T, row modelTurnCase) {
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Roles.Implementer = turnTestRole(row.chain)
	a, source := turnFailure(t, f, row.mode, row.sent, row.served)
	if row.step > 1 {
		a.modelTurn = &store.ModelTurn{Step: row.step - 1, Keep: row.step == 2}
	}
	if row.current != nil {
		f.e.deps.Roles.Implementer = turnTestRole(row.current)
	}
	state, err := f.db.TaskExecution(f.ctx, ref(a.task))
	designOK(t, err)
	plan, err := f.e.nextModelTurn(f.ctx, a, source, state.Generation)
	designOK(t, err)
	designOK(t, recordFixtureModelTurn(t, f, a, plan))
	// The saved plan belongs to an already-admitted historical next attempt.
	executionSQL(t, f, `UPDATE tasks SET status='ready',attempt=2,blocked_reason=NULL WHERE goal_id='G-1' AND id='T-1'`)
	turnOpenAgain(t, f)
	basis := store.ModelTurn{SourceRun: source, Attempt: 2, Generation: state.Generation, Step: row.step, Keep: row.step == 1}
	if row.mode != "missing" {
		basis.BasisProvider, basis.BasisModel = "codex", row.sent
		if row.mode == "planned" {
			basis.BasisModel = row.chain[0]
		}
	}
	assertStoredTurn(t, f, basis)
	if row.later != nil {
		f.e.deps.Roles.Implementer = turnTestRole(row.later)
	}
	current := f.e.deps.Roles.Implementer
	f.e.deps.Roles.Reviewer.Model = "new-reviewer"
	f.provider.set("T-1/new-reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		resp := passPacketReview(req)
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	f.setGate(gateArgs("content", "t1.txt", "fixed\n"))
	seen := make(chan codex.Request, 2)
	firstCall := f.provider.count("T-1/" + row.want[0])
	f.provider.set("T-1/"+row.want[0], func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		seen <- req
		body := "bad\n"
		if n > firstCall {
			body = "fixed\n"
		}
		resp := writeSubmit("t1.txt", body)
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	out := f.e.attempt(f.ctx, f.task("T-1"), nil)
	if out.err != nil || out.event.Kind != graph.AttemptMerged {
		t.Fatalf("next attempt = %+v; %s", out, f.log.String())
	}
	for i := 0; i < 2; i++ {
		req := awaitSignal(t, f.waitCtx, seen)
		assertTurnRequest(t, req, row.want, current)
	}
	// Each round's review uses the later reviewer setting, so the failing gate round and the passing one both ask it.
	if f.provider.count("T-1/new-reviewer") != 2 {
		t.Fatal("implementation plan froze reviewer settings")
	}
}

func caseTurnLegacyNote(t *testing.T) { synctest.Test(t, bubblecaseTurnLegacyNote) }

func bubblecaseTurnLegacyNote(t *testing.T) {
	f := flowFixture(t)
	f.deps.Roles.Implementer = turnTestRole([]string{"a", "b"})
	f.e = New(f.deps)
	designOK(t, f.e.Reset(f.ctx))
	a, source := turnFailure(t, f, "response", "a", "")
	state, err := f.db.TaskExecution(f.ctx, ref(a.task))
	designOK(t, err)
	// Record a pre-upgrade model_turn note without step or keep fields.
	legacy := store.ModelTurn{SourceRun: source, Attempt: 2, Generation: state.Generation, BasisProvider: "codex", BasisModel: "a"}
	designOK(t, recordFixtureModelTurn(t, f, a, legacy))
	executionSQL(t, f, `UPDATE tasks SET status='ready',attempt=2,blocked_reason=NULL WHERE goal_id='G-1' AND id='T-1'`)
	turnOpenAgain(t, f)
	f.provider.set("T-1/b", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		resp := response(laneTerminal("submit"))
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return response(attemptAdviceReply(flowRequestID(req), "split")), nil
	})
	beforeReview := f.provider.count("T-1/reviewer")
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	if out := f.e.attempt(f.ctx, f.task("T-1"), nil); out.err != nil {
		t.Fatalf("legacy retry attempt = %+v; %s", out, f.log.String())
	}
	if task := f.task("T-1"); task.Status != graph.Pending || task.Attempt != 2 {
		t.Fatalf("legacy note without step did not split on exhaustion: %+v", task)
	}
	if f.provider.count("T-1/b") != 1 || f.provider.count("T-1/reviewer")-beforeReview != 1 {
		t.Fatalf("legacy note did not rotate to b and split: b=%d reviewer=%d", f.provider.count("T-1/b"), f.provider.count("T-1/reviewer")-beforeReview)
	}
}

func assertStoredTurn(t *testing.T, f *fixture, want store.ModelTurn) {
	t.Helper()
	got, err := f.db.ModelTurn(f.ctx, graph.TaskRef{GoalID: f.goalID, ID: "T-1"}, want.Attempt)
	designOK(t, err)
	if got == nil || *got != want {
		t.Fatalf("stored turn = %+v; want %+v", got, want)
	}
	events, err := f.db.Events(f.ctx, want.SourceRun)
	designOK(t, err)
	expected := map[string]any{"source_run": float64(want.SourceRun), "attempt": float64(want.Attempt),
		"generation": float64(want.Generation), "basis_provider": want.BasisProvider, "basis_model": want.BasisModel}
	if want.Step != 0 {
		expected["step"] = float64(want.Step)
	}
	if want.Keep {
		expected["keep"] = true
	}
	found := 0
	for _, event := range events {
		if event.Kind != agent.Note {
			continue
		}
		var note map[string]any
		designOK(t, json.Unmarshal([]byte(event.Payload), &note))
		if value, ok := note["model_turn"]; ok {
			found++
			if !reflect.DeepEqual(value, expected) {
				t.Fatalf("model_turn note = %+v; want exactly %+v", value, expected)
			}
		}
	}
	if found != 1 {
		t.Fatalf("model_turn note count = %d", found)
	}
}

func caseTurnSettingsBetweenRuns(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	initial := turnTestRole([]string{"a", "b"})
	f.e.deps.Roles.Implementer = initial
	a, source := turnFailure(t, f, "response", "a", "")
	a.modelTurn = &store.ModelTurn{Step: 1, Keep: true}
	state, err := f.db.TaskExecution(f.ctx, ref(a.task))
	designOK(t, err)
	plan, err := f.e.nextModelTurn(f.ctx, a, source, state.Generation)
	designOK(t, err)
	designOK(t, recordFixtureModelTurn(t, f, a, plan))
	executionSQL(t, f, `UPDATE tasks SET status='ready',attempt=2 WHERE goal_id='G-1' AND id='T-1'`)
	later := f.e.settings()
	later.Roles.Implementer = turnTestRole([]string{"x", "a", "y"})
	seen := make(chan codex.Request, 3)
	f.provider.set("T-1/b", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		seen <- req
		resp := writeSubmit("t1.txt", "round 1\n")
		if n == 0 {
			useSettings(f, later)
			f.e.reloadSettings(ctx)
			resp = response(codex.Item{Kind: "message", Role: "assistant", Text: "continue after reload"})
		}
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	f.provider.set("T-1/y", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		seen <- req
		resp := writeSubmit("t1.txt", "round 2\n")
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	a = f.e.newAttempt(f.task("T-1"), nil)
	a.job = &job{}
	cause := f.e.runAttemptStages(f.ctx, a, true)
	if failure(cause) != graph.GateFailed || a.round != 2 || a.roundEnd == nil || a.roundEnd.Loop != "gate" {
		t.Fatalf("retry attempt did not exhaust both gate rounds: %v; %+v; %s", cause, a.roundEnd, f.log.String())
	}
	assertTurnRequest(t, awaitSignal(t, f.waitCtx, seen), []string{"b", "a"}, initial)
	assertTurnRequest(t, awaitSignal(t, f.waitCtx, seen), []string{"b", "a"}, initial)
	assertTurnRequest(t, awaitSignal(t, f.waitCtx, seen), []string{"y", "x", "a"}, later.Roles.Implementer)
	starts := []string{}
	for _, run := range runsAt(f.runs("T-1"), "implement") {
		if run.Attempt != 2 {
			continue
		}
		events, err := f.db.Events(f.ctx, run.ID)
		designOK(t, err)
		for _, event := range events {
			var note struct {
				ModelStart *codex.Target `json:"model_start"`
			}
			if event.Kind == agent.Note {
				designOK(t, json.Unmarshal([]byte(event.Payload), &note))
			}
			if note.ModelStart != nil {
				starts = append(starts, note.ModelStart.Model)
			}
		}
	}
	if !reflect.DeepEqual(starts, []string{"b", "y"}) {
		t.Fatal("run model_start notes do not match requests", starts)
	}
	source = a.runID
	designOK(t, f.e.closeStage(f.ctx, a, cause, ""))
	next, err := f.e.nextModelTurn(f.ctx, a, source, state.Generation)
	designOK(t, err)
	if next.BasisProvider != "codex" || next.BasisModel != "y" {
		t.Fatal("exhausted attempt lost the later run basis", next)
	}
}

func turnTestRole(names []string) Role {
	var role Role
	for i, name := range names {
		target := codex.Target{Provider: "codex", Model: name, Effort: []string{"low", "medium", "high"}[i%3], ServiceTier: []string{"", "priority"}[i%2], ContextTokens: 166667 + i}
		if i == 0 {
			role = Role{Provider: target.Provider, Model: name, Effort: target.Effort, ServiceTier: target.ServiceTier, ContextTokens: target.ContextTokens}
		} else {
			role.Fallback = append(role.Fallback, target)
		}
	}
	return role
}

func turnFailure(t *testing.T, f *fixture, mode, sent, served string) (*attemptState, int64) {
	f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("T-1"), nil)
	if mode != "response" {
		if mode == "planned" {
			designOK(t, f.e.openStage(f.ctx, a, "prepare"))
		} else {
			id, err := f.db.StartRun(f.ctx, store.Run{GoalID: f.goalID, TaskID: "T-1", Attempt: 1, Round: 1, Stage: "prepare", StartedAt: f.clock.Now()})
			designOK(t, err)
			a.runID = id
		}
		id := a.runID
		designOK(t, f.db.FinishRun(f.ctx, id, "failed", graph.InternalError, `{}`, f.clock.Now()))
		return a, id
	}
	f.setGate(gateArgs("fail"))
	f.provider.set("T-1/"+f.e.deps.Roles.Implementer.Model, func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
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

func assertTurnRequest(t *testing.T, req codex.Request, want []string, current Role) {
	t.Helper()
	actual := append([]codex.Target{{Provider: req.Provider, Model: req.Model, Effort: req.Effort,
		ServiceTier: req.ServiceTier, ContextTokens: req.ContextTokens}}, req.Fallback...)
	byName := make(map[string]codex.Target)
	for _, target := range modelChain(current) {
		byName[target.Model] = target
	}
	var expected []codex.Target
	for _, name := range want {
		expected = append(expected, byName[name])
	}
	if !reflect.DeepEqual(actual, expected) {
		t.Fatalf("request order/policy = %+v; want %+v", actual, expected)
	}
}

func caseTurnNonMain(t *testing.T) { synctest.Test(t, bubblecaseTurnNonMain) }

func bubblecaseTurnNonMain(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Roles.Implementer = turnTestRole([]string{"a", "b", "c"})
	a, source := turnFailure(t, f, "response", "b", "a")
	impls := runsAt(f.runs("T-1"), "implement")
	run := impls[len(impls)-1].ID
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
	if plan.BasisProvider != "codex" || plan.BasisModel != "b" {
		t.Fatal(plan)
	}
}

func caseTurnLastRunBasis(t *testing.T) {
	t.Parallel()
	chain := []string{"y", "next-y", "x", "z", "next-z"}
	for _, row := range []struct {
		name, fallback, wantBasis string
		wantChain                 []string
	}{
		{"no main response uses model_start", "", "y", []string{"y", "next-y", "x", "z", "next-z"}},
		{"fallback response wins over model_start", "z", "z", []string{"z", "next-z", "y", "next-y", "x"}},
	} {
		t.Run(row.name, parallelFixtureBubble(func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			f.deps.Roles.Implementer = turnTestRole(chain)
			f.e = New(f.deps)
			designOK(t, f.e.Reset(f.ctx))
			f.setGate(gateArgs("fail"))
			f.provider.set("T-1/y", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					resp := writeSubmit("t1.txt", "round 1\n")
					resp.Provider, resp.Model = "codex", "x"
					return resp, nil
				}
				if row.fallback == "" {
					return codex.Response{}, codex.ErrContextOverflow
				}
				resp := writeSubmit("t1.txt", "round 2\n")
				resp.Provider, resp.Model = "codex", row.fallback
				return resp, nil
			})
			f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
			f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
			if out := f.e.attempt(f.ctx, f.task("T-1"), nil); out.err != nil {
				t.Fatalf("first attempt = %+v; %s", out, f.log.String())
			}
			if impls := runsAt(f.runs("T-1"), "implement"); len(impls) != 2 {
				t.Fatalf("expected two implement runs in attempt 1: %+v", impls)
			}
			got, err := f.db.ModelTurn(f.ctx, ref(f.task("T-1")), 2)
			designOK(t, err)
			if got == nil || got.BasisProvider != "codex" || got.BasisModel != row.wantBasis || got.Step != 1 || !got.Keep {
				t.Fatalf("stored basis = %+v; want codex/%s step 1 keep=true", got, row.wantBasis)
			}
			f.setGate(gateArgs("pass"))
			seen := make(chan codex.Request, 1)
			f.provider.set("T-1/"+row.wantChain[0], func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				seen <- req
				resp := writeSubmit("t1.txt", "done\n")
				resp.Provider, resp.Model = req.Provider, req.Model
				return resp, nil
			})
			f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
			if out := f.e.attempt(f.ctx, f.task("T-1"), nil); out.err != nil || out.event.Kind != graph.AttemptMerged {
				t.Fatalf("next attempt = %+v; %s", out, f.log.String())
			}
			assertTurnRequest(t, awaitSignal(t, f.waitCtx, seen), row.wantChain, f.e.deps.Roles.Implementer)
		}))
	}
}

func caseTurnCompare(t *testing.T) { synctest.Test(t, bubblecaseTurnCompare) }

func bubblecaseTurnCompare(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	meta := compareMeta{Source: "source/task", Pair: 1, Base: f.base, Arm: "arm", Role: turnTestRole([]string{"a", "b"}),
		Reviewer: f.e.deps.Roles.Reviewer, Grader: f.e.deps.Roles.Reviewer, Without: []string{"delegate"}}
	before, err := json.Marshal(meta)
	designOK(t, err)
	task := f.task("T-1")
	task.Compare, task.Attempt = string(before), 1
	a := f.e.newAttempt(task, nil)
	plan, err := f.e.nextModelTurn(f.ctx, a, 1, 0)
	designOK(t, err)
	a.modelTurn = &plan
	f.e.deps.Roles.Implementer = turnTestRole([]string{"changed"})
	spec := f.e.roleSpec(f.ctx, a, "implementer", f.e.settings())
	assertTurnRequest(t, codex.Request{Provider: spec.ProviderName, Model: spec.Model, Effort: spec.Effort, ServiceTier: spec.ServiceTier, ContextTokens: spec.ContextTokens, Fallback: spec.Fallback}, []string{"a", "b"}, meta.Role)
	after, err := json.Marshal(a.compare)
	designOK(t, err)
	if string(after) != string(before) || a.task.Compare != string(before) {
		t.Fatal("comparison metadata changed")
	}
	seen := make(chan codex.Request, 1)
	f.provider.set("T-1/a", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		seen <- req
		resp := writeSubmit("t1.txt", "compare\n")
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	next := a.task
	next.Attempt = 2
	executionSQL(t, f, `UPDATE tasks SET attempt=?,status='running',execution_selected=1 WHERE goal_id='G-1' AND id='T-1'`, next.Attempt)
	a = f.e.newAttempt(next, nil)
	a.modelTurn = &store.ModelTurn{SourceRun: 1, Attempt: 2, BasisProvider: "codex", BasisModel: "a"}
	out := f.e.runAttempt(f.ctx, a, true)
	if out.err != nil || out.event.Kind != graph.ReviewPassed {
		t.Fatalf("compare next attempt = %+v; %s", out, f.log.String())
	}
	assertTurnRequest(t, awaitSignal(t, f.waitCtx, seen), []string{"a", "b"}, meta.Role)
	after, err = json.Marshal(a.compare)
	designOK(t, err)
	if string(after) != string(before) || a.base != meta.Base {
		t.Fatal("compare request changed fixed metadata/base")
	}
}
