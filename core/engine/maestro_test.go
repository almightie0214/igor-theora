package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestE2EMaestroAnswersQuestion(t *testing.T) {
	// Sequential: The implementer continuation must consume the Maestro answer to its preceding question.
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("ask_user", map[string]any{"question": "Which format?", "context": "Choose text or JSON"})), nil
		}
		return writeSubmit("t1.txt", "text\n"), nil
	})
	f.deps.Roles.Maestro.Effort, f.deps.Roles.Maestro.ServiceTier = "high", "priority"
	f.e = New(f.deps)
	f.provider.set("t1/maestro", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Items[0].Text, "# Goal", "Registered Goal JSON:", "# Task", "status: blocked", "attempt: 1", "blocked_reason: needs_input", "# History", "# Last failure", "Which format?", "Choose text or JSON", "# Usage", "# Operator messages", "# Maestro so far", "# Finish")
		if req.CacheKey != "g1/t1/maestro" || req.Effort != "high" || req.ServiceTier != "priority" {
			t.Errorf("maestro request: %+v", req)
		}
		path := filepath.Join(f.dir, ".theora", "worktrees", "maestro")
		if head := f.gitCmd("-C", path, "rev-parse", "HEAD"); head != f.base {
			t.Errorf("maestro head = %s", head)
		}
		if branch := f.gitCmd("-C", path, "branch", "--show-current"); branch != "" {
			t.Errorf("maestro not detached: %s", branch)
		}
		return response(toolCall("answer", map[string]any{"text": "Use text"})), nil
	})
	f.done()
	f.waitJobs()
	runs := runsAt(f.runs("t1"), "maestro")
	if len(runs) != 1 || runs[0].Attempt != 1 || runs[0].Round != 1 || runs[0].Status != "succeeded" || runs[0].Result != `{"action":"answer","text":"Use text"}` {
		t.Fatalf("maestro runs: %+v", runs)
	}
	f.provider.mu.Lock()
	defer f.provider.mu.Unlock()
	var next string
	for _, req := range f.provider.requests {
		if req.Model == "implementer" {
			next = requestText(req)
		}
	}
	requireText(t, next, "# Operator answer", "Which format?", "Use text")
	if _, err := os.Stat(runs[0].Worktree); !os.IsNotExist(err) {
		t.Fatalf("maestro checkout not removed: %v", err)
	}
}

func TestE2EMaestroSplitsAndCloses(t *testing.T) {
	// Sequential: The followup and later ticks depend on the Maestro closing the original Goal.
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("ask_user", map[string]any{"question": "Too large"})), nil
	})
	goal := map[string]any{"id": "followup", "title": "Smaller goal", "spec": "Narrow work", "tasks": []any{map[string]any{"id": "small", "title": "Small", "spec": "Do one thing", "touches": []string{"small.txt"}}}}
	f.provider.set("t1/maestro", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("add_goal", map[string]any{"goal": goal}), toolCall("close_goal", map[string]any{"reason": "Split into followup"})), nil
	})
	f.until(func() bool { return f.task("t1").BlockedReason == "closed: Split into followup" })
	f.waitJobs()
	tasks, err := f.db.Tasks(f.ctx, "followup")
	if err != nil || len(tasks) != 1 || tasks[0].ID != "small" {
		t.Fatalf("followup: %+v, %v", tasks, err)
	}
	runs := runsAt(f.runs("t1"), "maestro")
	if len(runs) != 1 || runs[0].Status != "succeeded" {
		t.Fatalf("maestro: %+v", runs)
	}
	events, err := f.db.Events(f.ctx, runs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, event := range events {
		found = found || strings.Contains(event.Payload, `"by":"maestro"`) && strings.Contains(event.Payload, `"action":"close_goal"`)
	}
	if !found {
		t.Fatal("close_goal not attributed to maestro")
	}
	for i := 0; i < 3; i++ {
		f.tick()
	}
	if f.provider.count("t1/maestro") != 1 {
		t.Fatal("closed Goal triggered another Maestro")
	}
}

func TestE2EMaestroRetryCap(t *testing.T) {
	// Sequential: Retries accumulate on the same Task to exercise rejection of the third retry.
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.deps.Limits.MaxAttempts = 1
	f.e = New(f.deps)
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("submit", map[string]any{"summary": "No changes", "tests_run": []string{}})), nil
	})
	f.provider.set("t1/maestro", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n < 3 {
			return response(toolCall("retry", map[string]any{})), nil
		}
		return response(toolCall("escalate", map[string]any{"reason": "Retry cap", "to": "human"})), nil
	})
	f.until(func() bool {
		runs := runsAt(f.runs("t1"), "maestro")
		return len(runs) == 3 && runs[2].Status == "succeeded"
	})
	f.waitJobs()
	count, err := f.db.CountMaestroRetries(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"})
	if err != nil || count != 2 || f.provider.count("t1/implementer") != 3 || f.task("t1").Status != graph.Blocked {
		t.Fatalf("retries=%d err=%v task=%+v", count, err, f.task("t1"))
	}
	runs := runsAt(f.runs("t1"), "maestro")
	events, err := f.db.Events(f.ctx, runs[2].ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, event := range events {
		found = found || event.Kind == "tool_result" && strings.Contains(event.Payload, "already been retried twice")
	}
	if !found || !strings.Contains(runs[2].Result, "escalate") {
		t.Fatalf("third retry not rejected: %+v", events)
	}
}

func TestE2EMaestroRunLimit(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("ask_user", map[string]any{"question": "Need a choice"})), nil
	})
	f.provider.set("t1/maestro", func(context.Context, codex.Request, int) (codex.Response, error) {
		return codex.Response{Status: "failed", ErrorCode: "context_length_exceeded", Error: "Too large"}, nil
	})
	f.until(func() bool {
		seq, err := f.db.MaestroLimitSeq(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"})
		if err != nil {
			t.Fatal(err)
		}
		return seq > 0
	})
	for i := 0; i < 3; i++ {
		f.tick()
	}
	runs := runsAt(f.runs("t1"), "maestro")
	if len(runs) != 10 || f.provider.count("t1/maestro") != 10 {
		t.Fatalf("run limit: %+v", runs)
	}
	for i, run := range runs {
		if run.Round != i+1 || run.Failure != graph.BudgetExhausted {
			t.Errorf("maestro %d: %+v", i, run)
		}
	}
	implement := runsAt(f.runs("t1"), "implement")[0]
	events, err := f.db.Events(f.ctx, implement.ID)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, event := range events {
		if event.Kind == "note" && event.Payload == `{"maestro":"limit reached"}` {
			count++
		}
	}
	if count != 1 || f.task("t1").BlockedReason != "needs_input: Need a choice" {
		t.Fatalf("limit notes=%d task=%+v", count, f.task("t1"))
	}
}

func TestAutomaticMaestroSelection(t *testing.T) {
	t.Parallel()
	task := graph.Task{GoalID: "g", ID: "t", Status: graph.Blocked}
	runs := []store.Run{{ID: 1, Stage: "implement", Failure: graph.NeedsInput}}
	for _, kind := range []graph.Failure{graph.ProviderUnavailable, graph.ProviderRejected, graph.Interrupted} {
		runs = append(runs, store.Run{ID: int64(len(runs) + 1), Stage: "maestro", Failure: kind})
	}
	c := automaticMaestro(task, runs)
	if c == nil || c.counted != 0 || c.round != 4 {
		t.Fatalf("non-task failures counted: %+v", c)
	}
	runs = append(runs, store.Run{ID: 5, Stage: "maestro", Status: "succeeded", Result: `{"action":"escalate","reason":"human"}`})
	if automaticMaestro(task, runs) != nil {
		t.Fatal("succeeded Maestro retriggered")
	}
	runs = append(runs, store.Run{ID: 6, Stage: "implement", Failure: graph.NeedsInput})
	if c = automaticMaestro(task, runs); c == nil || c.round != 5 {
		t.Fatalf("new blocking run not selected: %+v", c)
	}
	task.BlockedReason = "closed: finished"
	if automaticMaestro(task, runs) != nil {
		t.Fatal("closed Task selected")
	}
}

func TestMaestroLimitUsesOuterMergeRun(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	var runs []store.Run
	for _, stage := range []string{"merge", "gate"} {
		run := store.Run{GoalID: "g1", TaskID: "t1", Stage: stage, Attempt: 1, Round: 1, StartedAt: f.clock.Now()}
		id, err := f.db.StartRun(f.ctx, run)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.db.FinishRun(f.ctx, id, "failed", graph.MergedGateFailed, "null", store.Usage{}, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
		run.ID, run.Failure = id, graph.MergedGateFailed
		runs = append(runs, run)
	}
	f.transition("t1", graph.Event{Kind: graph.AttemptFailed, Failure: graph.MergedGateFailed, MaxAttempts: 1})
	c := automaticMaestro(f.task("t1"), runs)
	if c == nil || c.blockedRun.ID != runs[0].ID {
		t.Fatalf("blocking run: %+v", c)
	}
	if err := f.e.maestroLimit(f.ctx, c.blockedRun, 0); err != nil {
		t.Fatal(err)
	}
	events, err := f.db.Events(f.ctx, runs[0].ID)
	if err != nil || len(events) != 1 || events[0].Payload != `{"maestro":"limit reached"}` {
		t.Fatalf("outer merge events: %+v, %v", events, err)
	}
	events, err = f.db.Events(f.ctx, runs[1].ID)
	if err != nil || len(events) != 0 {
		t.Fatalf("child gate events: %+v, %v", events, err)
	}
}

func TestMaestroActionsValidateGoal(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	a := maestroActions{f.ctx, f.e, graph.TaskRef{GoalID: "g1", ID: "t1"}}
	for _, data := range []string{`null`, `{}`, `{"id":"bad","title":"x","spec":"x","tasks":[{"id":"t","title":"x","spec":"x","touches":["core/"],"deps":["missing"]}]}`} {
		if err := a.AddGoal([]byte(data)); err == nil {
			t.Fatalf("invalid goal accepted: %s", data)
		}
	}
	def, err := f.e.maestroGoal(f.ctx, "g1")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := graph.ParseGoalSpec([]byte(def.JSON)); err != nil {
		t.Fatalf("registered JSON not reusable: %v\n%s", err, def.JSON)
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(def.JSON), &data); err != nil {
		t.Fatal(err)
	}
	data["spec"] = "Clarified spec"
	updated, _ := json.Marshal(data)
	if err := a.UpdateGoal(updated); err != nil {
		t.Fatal(err)
	}
	after, err := f.e.maestroGoal(f.ctx, "g1")
	if err != nil || after.Spec != "Clarified spec" {
		t.Fatalf("updated goal: %+v %v", after, err)
	}
	if err := a.AddGoal(updated); err == nil {
		t.Fatal("duplicate goal accepted")
	}
	data["id"] = "other"
	updated, _ = json.Marshal(data)
	if err := a.UpdateGoal(updated); err == nil {
		t.Fatal("foreign goal update accepted")
	}
}
