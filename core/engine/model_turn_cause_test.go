package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseTurnCause(t *testing.T) {
	t.Parallel()
	t.Run("preflight overflow keeps first model", parallelFixtureBubble(checkTurnPreflightKeepsFirst))
	t.Run("gate failure keeps step 1 then advances step 2", parallelFixtureBubble(checkTurnGateAdvances))
	t.Run("step 1 preflight overflow keeps model and splits next", parallelFixtureBubble(checkTurnStep1PreflightKeepsAndSplits))
	t.Run("preflight overflow on rotated attempt keeps current start", parallelFixtureBubble(checkTurnPreflightKeepsRotated))
	t.Run("review preflight overflow keeps implementer order", parallelFixtureBubble(checkTurnReviewPreflightKeepsOrder))
	t.Run("interrupted failure keeps current order", parallelFixtureBubble(checkTurnInterruptedKeepsOrder))
	t.Run("no extra store reads", parallelFixtureBubble(checkTurnCauseReadCount))
}

func turnCauseRole(names []string, windows []int) Role {
	var role Role
	for i, name := range names {
		target := codex.Target{
			Provider:      "codex",
			Model:         name,
			Effort:        []string{"low", "medium", "high"}[i%3],
			ServiceTier:   []string{"", "priority"}[i%2],
			ContextTokens: windows[i],
		}
		if i == 0 {
			role = Role{
				Provider:      target.Provider,
				Model:         target.Model,
				Effort:        target.Effort,
				ServiceTier:   target.ServiceTier,
				ContextTokens: target.ContextTokens,
			}
		} else {
			role.Fallback = append(role.Fallback, target)
		}
	}
	return role
}

func setupGoalFixTurnFixture(t *testing.T, implRole, reviewerRole Role, readTables ...string) *fixture {
	t.Helper()
	f, _ := seedIndexedGoalTasks(t, 2, func(int) bool { return false }, readTables...)
	f.deps.Roles.Implementer, f.deps.Roles.Reviewer = implRole, reviewerRole
	f.e.deps.Roles.Implementer, f.e.deps.Roles.Reviewer = implRole, reviewerRole
	f.provider.set("goal-review/"+reviewerRole.Model, func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return goalFileFindings("pkg01/a.go"), nil
	})
	selectExecution(t, f, "task", "start", "g1/goal-review")
	f.until(func() bool { return f.e.goalReview != nil })
	f.waitJobs()
	runs := runsAt(f.runs("goal-review"), "goal_review")
	if len(runs) != 1 || runs[0].Status != "succeeded" {
		t.Fatalf("initial goal_review = %+v", runs)
	}
	return f
}

func assertTurnPlan(t *testing.T, f *fixture, taskID string, attempt int, provider, model string, step int, keep bool) {
	t.Helper()
	plan, err := f.db.ModelTurn(f.ctx, ref(f.task(taskID)), attempt)
	designOK(t, err)
	if plan == nil || plan.BasisProvider != provider || plan.BasisModel != model || plan.Step != step || plan.Keep != keep {
		t.Fatalf("stored attempt %d turn = %+v; want %s/%s step=%d keep=%v", attempt, plan, provider, model, step, keep)
	}
}

func goalFixSubmit(path, body string, round int) codex.Response {
	if round > 0 {
		return writeSubmit(path, body)
	}
	return response(
		toolCall("write_file", map[string]any{"path": path, "content": body}),
		toolCall("submit", map[string]any{
			"summary":      "Apply goal review fix",
			"tests_run":    []string{},
			"dispositions": []agent.Disposition{{Finding: 1, Action: "rejected", Reason: "verified"}},
		}),
	)
}

func checkTurnPreflightKeepsFirst(t *testing.T) {
	implRole := turnCauseRole([]string{"a", "b", "c"}, []int{1000000, 1000000, 520000})
	reviewerRole := turnCauseRole([]string{"reviewer"}, []int{1000000})
	f := setupGoalFixTurnFixture(t, implRole, reviewerRole)
	// Exceeds 520k chain minimum low-water before any implementer call is sent.
	scopeSQL(t, f, "UPDATE goals SET design=? WHERE id='g1'", strings.Repeat("설", 140000))
	f.transition("goal-review", graph.Event{Kind: graph.AttemptStarted})
	if out := f.e.attempt(f.ctx, f.task("goal-review"), nil); out.err != nil {
		t.Fatalf("attempt 1 = %+v; %s", out, f.log.String())
	}
	for _, model := range []string{"a", "b", "c"} {
		if n := f.provider.count("goal-review/" + model); n != 0 {
			t.Fatalf("preflight overflow called %s %d times, want 0", model, n)
		}
	}
	impls := runsAt(f.runs("goal-review"), "implement")
	if len(impls) != 1 || impls[0].Failure != graph.ContextOverflow {
		t.Fatalf("attempt 1 implement runs = %+v", impls)
	}
	if start := runModelStart(t, f, impls[0].ID); start != "a" {
		t.Fatalf("attempt 1 model_start = %q; want a", start)
	}
	assertTurnPlan(t, f, "goal-review", 2, "", "", 1, true)
	// Restore a design that fits 520k and verify attempt 2 starts with [a, b, c].
	scopeSQL(t, f, "UPDATE goals SET design=? WHERE id='g1'", "compact design")
	f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return passPacketReview(req), nil
	})
	seen := make(chan codex.Request, 1)
	f.provider.set("goal-review/a", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		seen <- req
		resp := goalFixSubmit("pkg01/a.go", "package pkg01 // fixed by a\n", n)
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	f.transition("goal-review", graph.Event{Kind: graph.AttemptStarted})
	if out := f.e.attempt(f.ctx, f.task("goal-review"), nil); out.err != nil || out.event.Kind != graph.AttemptMerged {
		t.Fatalf("attempt 2 = %+v; %s", out, f.log.String())
	}
	assertTurnRequest(t, awaitSignal(t, f.waitCtx, seen), []string{"a", "b", "c"}, implRole)
	impls = runsAt(f.runs("goal-review"), "implement")
	if len(impls) != 2 || runModelStart(t, f, impls[1].ID) != "a" {
		t.Fatalf("attempt 2 implement model_start = %q; want a", runModelStart(t, f, impls[len(impls)-1].ID))
	}
}

func checkTurnGateAdvances(t *testing.T) {
	implRole := turnCauseRole([]string{"a", "b", "c"}, []int{1000000, 1000000, 520000})
	reviewerRole := turnCauseRole([]string{"reviewer"}, []int{1000000})
	f := setupGoalFixTurnFixture(t, implRole, reviewerRole)
	f.setGate(gateArgs("fail"))
	f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return passPacketReview(req), nil
	})
	f.provider.set("goal-review/a", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		resp := goalFixSubmit("pkg01/a.go", "package pkg01 // fails gate\n", n)
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	f.transition("goal-review", graph.Event{Kind: graph.AttemptStarted})
	if out := f.e.attempt(f.ctx, f.task("goal-review"), nil); out.err != nil {
		t.Fatalf("attempt 1 = %+v; %s", out, f.log.String())
	}
	plan, err := f.db.ModelTurn(f.ctx, ref(f.task("goal-review")), 2)
	designOK(t, err)
	if plan == nil || plan.BasisProvider != "codex" || plan.BasisModel != "a" || plan.Step != 1 || !plan.Keep {
		t.Fatalf("stored attempt 2 turn = %+v; want codex/a step 1 keep=true", plan)
	}
	seenA := make(chan codex.Request, 1)
	attempt2Calls := 0
	f.provider.set("goal-review/a", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if attempt2Calls == 0 {
			seenA <- req
		}
		resp := goalFixSubmit("pkg01/a.go", "package pkg01 // attempt 2 fails gate\n", attempt2Calls)
		attempt2Calls++
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	f.transition("goal-review", graph.Event{Kind: graph.AttemptStarted})
	if out := f.e.attempt(f.ctx, f.task("goal-review"), nil); out.err != nil {
		t.Fatalf("attempt 2 = %+v; %s", out, f.log.String())
	}
	assertTurnRequest(t, awaitSignal(t, f.waitCtx, seenA), []string{"a", "b", "c"}, implRole)
	plan2, err := f.db.ModelTurn(f.ctx, ref(f.task("goal-review")), 3)
	designOK(t, err)
	if plan2 == nil || plan2.BasisProvider != "codex" || plan2.BasisModel != "a" || plan2.Step != 2 || plan2.Keep {
		t.Fatalf("stored attempt 3 turn = %+v; want codex/a step 2 keep=false", plan2)
	}
	f.setGate(gateArgs("pass"))
	seen := make(chan codex.Request, 1)
	f.provider.set("goal-review/b", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		seen <- req
		resp := goalFixSubmit("pkg01/a.go", "package pkg01 // fixed by b\n", n)
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	f.transition("goal-review", graph.Event{Kind: graph.AttemptStarted})
	if out := f.e.attempt(f.ctx, f.task("goal-review"), nil); out.err != nil || out.event.Kind != graph.AttemptMerged {
		t.Fatalf("attempt 3 = %+v; %s", out, f.log.String())
	}
	assertTurnRequest(t, awaitSignal(t, f.waitCtx, seen), []string{"b", "c", "a"}, implRole)
}

func checkTurnStep1PreflightKeepsAndSplits(t *testing.T) {
	implRole := turnCauseRole([]string{"a", "b", "c"}, []int{1000000, 1000000, 520000})
	f := flowFixture(t)
	f.deps.Roles.Implementer = implRole
	f.e = New(f.deps)
	designOK(t, f.e.Reset(f.ctx))
	f.setGate(gateArgs("fail"))
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if id := flowRequestID(req); id != 0 {
			return response(attemptAdviceReply(id, "split")), nil
		}
		return passPacketReview(req), nil
	})
	f.provider.set("t1/a", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		resp := writeSubmit("t1.txt", "fails gate\n")
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	if out := f.e.attempt(f.ctx, f.task("t1"), nil); out.err != nil {
		t.Fatalf("attempt 1 = %+v; %s", out, f.log.String())
	}
	// Step 1 hits a model-independent context_overflow (no request sent): keep model a, advance step to 2, notice has keep=true.
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	a2 := f.e.newAttempt(f.task("t1"), nil)
	designOK(t, f.e.openStage(f.ctx, a2, "implement"))
	designOK(t, f.db.FinishRun(f.ctx, a2.runID, "failed", graph.ContextOverflow, `{}`, f.clock.Now()))
	a2.choiceSource = a2.runID
	designOK(t, f.e.returnAttempt(f.ctx, a2).err)
	assertTurnPlan(t, f, "t1", 3, "codex", "a", 2, true)
	notices, err := f.db.FailureChoiceNotices(f.ctx)
	designOK(t, err)
	if len(notices) != 2 || !notices[0].Keep || !notices[1].Keep {
		t.Fatalf("copied keep notice missing: %+v", notices)
	}
	// Attempt 3 still starts with a and splits on exhaustion because step is 2.
	seen := make(chan codex.Request, 1)
	attempt3Calls := 0
	f.provider.set("t1/a", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if attempt3Calls == 0 {
			seen <- req
		}
		attempt3Calls++
		resp := writeSubmit("t1.txt", "attempt 3 fails gate\n")
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	if out := f.e.attempt(f.ctx, f.task("t1"), nil); out.err != nil {
		t.Fatalf("attempt 3 = %+v; %s", out, f.log.String())
	}
	assertTurnRequest(t, awaitSignal(t, f.waitCtx, seen), []string{"a", "b", "c"}, implRole)
	if task := f.task("t1"); task.Status != graph.Pending || task.Attempt != 3 {
		t.Fatalf("step 2 exhaustion did not split: %+v", task)
	}
}

func checkTurnPreflightKeepsRotated(t *testing.T) {
	implRole := turnCauseRole([]string{"a", "b", "c"}, []int{1000000, 1000000, 520000})
	reviewerRole := turnCauseRole([]string{"reviewer"}, []int{1000000})
	f := setupGoalFixTurnFixture(t, implRole, reviewerRole)
	f.setGate(gateArgs("fail"))
	f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if flowRequestID(req) != 0 {
			// Force split fallback retry so attempt 3 advances to attempt 4.
			return codex.Response{}, codex.ErrProviderUnavailable
		}
		return passPacketReview(req), nil
	})
	for range 2 {
		calls := 0
		f.provider.set("goal-review/a", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
			resp := goalFixSubmit("pkg01/a.go", "package pkg01 // attempt 1-2\n", calls)
			calls++
			resp.Provider, resp.Model = req.Provider, req.Model
			return resp, nil
		})
		f.transition("goal-review", graph.Event{Kind: graph.AttemptStarted})
		if out := f.e.attempt(f.ctx, f.task("goal-review"), nil); out.err != nil {
			t.Fatalf("initial attempts = %+v; %s", out, f.log.String())
		}
	}
	// Trigger chain-wide preflight overflow on attempt 3 (which starts at b, Step=2, Keep=false).
	scopeSQL(t, f, "UPDATE goals SET design=? WHERE id='g1'", strings.Repeat("설", 140000))
	f.transition("goal-review", graph.Event{Kind: graph.AttemptStarted})
	if out := f.e.attempt(f.ctx, f.task("goal-review"), nil); out.err != nil {
		t.Fatalf("attempt 3 = %+v; %s", out, f.log.String())
	}
	if n := f.provider.count("goal-review/b"); n != 0 {
		t.Fatalf("attempt 3 preflight overflow called b %d times, want 0", n)
	}
	plan4, err := f.db.ModelTurn(f.ctx, ref(f.task("goal-review")), 4)
	designOK(t, err)
	if plan4 == nil || plan4.BasisProvider != "codex" || plan4.BasisModel != "a" || plan4.Step != 3 || plan4.Keep {
		t.Fatalf("stored attempt 4 turn = %+v; want preserved codex/a step 3 keep=false so attempt 4 starts at b", plan4)
	}
	scopeSQL(t, f, "UPDATE goals SET design=? WHERE id='g1'", "compact design")
	f.setGate(gateArgs("pass"))
	seen := make(chan codex.Request, 1)
	f.provider.set("goal-review/b", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		seen <- req
		resp := goalFixSubmit("pkg01/a.go", "package pkg01 // fixed by b on attempt 4\n", n)
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	f.transition("goal-review", graph.Event{Kind: graph.AttemptStarted})
	if out := f.e.attempt(f.ctx, f.task("goal-review"), nil); out.err != nil || out.event.Kind != graph.AttemptMerged {
		t.Fatalf("attempt 4 = %+v; %s", out, f.log.String())
	}
	assertTurnRequest(t, awaitSignal(t, f.waitCtx, seen), []string{"b", "c", "a"}, implRole)
}

func checkTurnReviewPreflightKeepsOrder(t *testing.T) {
	implRole := turnCauseRole([]string{"a", "b", "c"}, []int{1000000, 1000000, 1000000})
	reviewerRole := turnCauseRole([]string{"reviewer", "reviewer-small"}, []int{1000000, 520000})
	f := setupGoalFixTurnFixture(t, implRole, reviewerRole)
	// Exceeds reviewer chain minimum (520k) while staying within implementer chain minimum (1M).
	scopeSQL(t, f, "UPDATE goals SET design=? WHERE id='g1'", strings.Repeat("설", 140000))
	beforeReview := f.provider.count("goal-review/reviewer")
	f.provider.set("goal-review/a", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		resp := goalFixSubmit("pkg01/a.go", "package pkg01 // attempt 1\n", n)
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	f.transition("goal-review", graph.Event{Kind: graph.AttemptStarted})
	if out := f.e.attempt(f.ctx, f.task("goal-review"), nil); out.err != nil {
		t.Fatalf("attempt 1 = %+v; %s", out, f.log.String())
	}
	if calls := f.provider.count("goal-review/reviewer") - beforeReview; calls != 0 {
		t.Fatalf("review preflight overflow called reviewer %d times, want 0", calls)
	}
	plan, err := f.db.ModelTurn(f.ctx, ref(f.task("goal-review")), 2)
	designOK(t, err)
	if plan == nil || plan.BasisProvider != "" || plan.BasisModel != "" {
		t.Fatalf("stored attempt 2 turn after review preflight = %+v; want empty basis", plan)
	}
	scopeSQL(t, f, "UPDATE goals SET design=? WHERE id='g1'", "compact design")
	f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return passPacketReview(req), nil
	})
	seen := make(chan codex.Request, 1)
	f.provider.set("goal-review/a", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		seen <- req
		resp := goalFixSubmit("pkg01/a.go", "package pkg01 // attempt 2 by a\n", 0)
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	f.transition("goal-review", graph.Event{Kind: graph.AttemptStarted})
	if out := f.e.attempt(f.ctx, f.task("goal-review"), nil); out.err != nil || out.event.Kind != graph.AttemptMerged {
		t.Fatalf("attempt 2 = %+v; %s", out, f.log.String())
	}
	assertTurnRequest(t, awaitSignal(t, f.waitCtx, seen), []string{"a", "b", "c"}, implRole)
}

func checkTurnInterruptedKeepsOrder(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Roles.Implementer = turnTestRole([]string{"a", "b", "c"})
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("t1"), nil)
	designOK(t, f.e.openStage(f.ctx, a, "implement"))
	source := a.runID
	designOK(t, f.db.FinishRun(f.ctx, source, "interrupted", graph.Interrupted, `{}`, f.clock.Now()))
	plan1, err := f.e.nextModelTurn(f.ctx, a, source, 0)
	designOK(t, err)
	if plan1.BasisProvider != "" || plan1.BasisModel != "" || plan1.Step != 1 || !plan1.Keep {
		t.Fatalf("interrupted attempt 1 turn = %+v; want empty basis step 1 keep=true", plan1)
	}
	a.modelTurn = &store.ModelTurn{SourceRun: source, Attempt: 1, BasisProvider: "codex", BasisModel: "a", Step: 1, Keep: true}
	plan2, err := f.e.nextModelTurn(f.ctx, a, source, 0)
	designOK(t, err)
	if plan2.BasisProvider != "codex" || plan2.BasisModel != "a" || plan2.Step != 2 || !plan2.Keep {
		t.Fatalf("interrupted step 1 attempt turn = %+v; want preserved codex/a step 2 keep=true", plan2)
	}
	a.modelTurn = &store.ModelTurn{SourceRun: source, Attempt: 2, BasisProvider: "codex", BasisModel: "a", Step: 2, Keep: false}
	plan3, err := f.e.nextModelTurn(f.ctx, a, source, 0)
	designOK(t, err)
	if plan3.BasisProvider != "codex" || plan3.BasisModel != "a" || plan3.Step != 3 || plan3.Keep {
		t.Fatalf("interrupted rotated attempt turn = %+v; want preserved codex/a step 3 keep=false", plan3)
	}
}

func checkTurnCauseReadCount(t *testing.T) {
	implRole := turnCauseRole([]string{"a", "b", "c"}, []int{1000000, 1000000, 520000})
	reviewerRole := turnCauseRole([]string{"reviewer"}, []int{1000000})
	f := setupGoalFixTurnFixture(t, implRole, reviewerRole, "runs", "events")
	scopeSQL(t, f, "UPDATE goals SET design=? WHERE id='g1'", strings.Repeat("설", 140000))
	f.transition("goal-review", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("goal-review"), nil)
	designOK(t, f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }))
	err := f.e.stage(f.ctx, a, "implement", func() error { return f.e.implement(f.ctx, a) })
	if failure(err) != graph.ContextOverflow {
		t.Fatalf("implement preflight = %v; want context_overflow", err)
	}
	source := a.runID
	designOK(t, f.e.closeStage(f.ctx, a, err, ""))
	readCounts := installReadCounters(t, f, "runs", "events")
	_, err = f.db.Runs(f.ctx, ref(a.task), &a.task.Attempt)
	designOK(t, err)
	_, err = f.db.Events(f.ctx, source)
	designOK(t, err)
	baseline := readCounts()
	plan, err := f.e.nextModelTurn(f.ctx, a, source, 0)
	designOK(t, err)
	if plan.BasisProvider != "" || plan.BasisModel != "" {
		t.Fatalf("preflight turn = %+v; want empty basis", plan)
	}
	after := readCounts()
	if after["runs"] != baseline["runs"] || after["events"] != baseline["events"] {
		t.Fatalf("nextModelTurn store reads = %+v; want single Runs+Events (%+v)", after, baseline)
	}
}
