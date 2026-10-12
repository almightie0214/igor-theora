package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func newWatchFixture(t *testing.T, tasks []graph.Task) *fixture {
	return configureWatchFixture(t, newGitFixture(t, tasks, nil))
}

func newFakeWatchFixture(t *testing.T, tasks []graph.Task) *fixture {
	return configureWatchFixture(t, newFixture(t, tasks, nil))
}

func configureWatchFixture(t *testing.T, f *fixture) *fixture {
	f.write(".theora/roles/babysitter/agent.md", strings.Repeat("Only advise on grounded deviations from the task. ", 100))
	f.deps.Roles.Babysitter = Role{Provider: "codex", Model: "babysitter", ContextTokens: 166667}
	f.e = New(f.deps)
	t.Cleanup(func() {
		f.cancel()
		if err := f.e.stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return f
}

func watchRows(t *testing.T, f *fixture) []store.Run {
	rows, err := f.db.Runs(f.ctx, watchRef(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestBabysitterRoleOptIn(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	a := &attemptState{task: f.task("t1"), worktree: f.dir, round: 1}
	if f.e.agentSpec(f.ctx, a, "implementer").Watch != nil {
		t.Fatal("default enables watch")
	}
	f.e.deps.Roles.Babysitter = Role{Provider: "codex", Model: "babysitter"}
	if f.e.agentSpec(f.ctx, a, "implementer").Watch == nil {
		t.Fatal("opt-in ignored")
	}
	for _, role := range []string{"reviewer", "maestro", "briefer", "babysitter"} {
		if f.e.agentSpec(f.ctx, a, role).Watch != nil {
			t.Fatal(role)
		}
	}
}

func TestE2EWatchRunDuringImplement(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"ok", "nudge"} {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			tasks := oneTask()
			tasks[0].Allowed = []string{"t1.txt"}
			f := newWatchFixture(t, tasks)
			f.write("t1.txt", "before\n")
			f.gitCmd("add", "t1.txt")
			f.gitCmd("commit", "-qm", "Seed tracked task file")
			f.gitCmd("push", "fixture", "main")
			f.base = f.gitCmd("rev-parse", "HEAD")
			f.e.deps.Limits.MaxTotalTokens = 100 // Watch costs 98; prior implement responses cost 12.
			entered, release := make(chan struct{}, 1), make(chan struct{})
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					return response(codex.Item{Kind: "message", Role: "assistant", Text: "Inspecting task"}), nil
				}
				if n == 1 {
					return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "implementation\n"}), toolCall("submit", map[string]any{"summary": "Implement task", "tests_run": []string{}})), nil
				}
				items := req.Items
				if action != "nudge" || n != 2 || items[len(items)-1].Text != "# Direction check\n\nCheck the task's scope before proceeding." || !strings.HasPrefix(items[len(items)-2].Output, "tool_error: direction check pending;") {
					t.Errorf("submit was not held for advice: %+v", items)
				}
				return response(toolCall("submit", map[string]any{"summary": "Implement task", "tests_run": []string{}})), nil
			})
			f.provider.set("t1/babysitter", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
				requireText(t, req.Items[0].Text, "# Goal", "Fixture", "# Task", "Touches: [\"t1.txt\"]", "Attempt: 1", "Round: 1", "Allowed: [\"t1.txt\"]", "# Trigger", "submit", "Check 1 of at most 2", "# Trace", "write_file(", "# Changes", "+implementation", "# Finish")
				if req.CacheKey != "g1/t1/a1/babysitter" {
					t.Error(req.CacheKey)
				}
				entered <- struct{}{}
				select {
				case <-release:
				case <-ctx.Done():
					return codex.Response{}, ctx.Err()
				}
				args := map[string]any{}
				if action == "nudge" {
					args["text"] = "Check the task's scope before proceeding."
				}
				resp := response(toolCall(action, args))
				resp.Usage.Input, resp.Usage.CachedInput = 1000, 905
				return resp, nil
			})
			f.tick()
			awaitSignal(t, entered)
			f.tick() // A check must not hold the scheduler mutex.
			if f.provider.count("t1/implementer") != 2 {
				t.Fatal("implementer did not wait")
			}
			assertOpenWatch(t, f)
			close(release)
			f.done()
			assertWatchUsage(t, f, action)
		})
	}
}

func assertOpenWatch(t *testing.T, f *fixture) {
	rows := watchRows(t, f)
	if len(rows) != 1 || rows[0].Stage != "watch" || rows[0].Attempt != 0 || rows[0].Round != 1 || rows[0].Worktree == "" || rows[0].BaseCommit != f.base {
		t.Fatal(rows)
	}
	assertWatchLink(t, f, rows[0])
}

func assertWatchLink(t *testing.T, f *fixture, row store.Run) {
	events, err := f.db.Events(f.ctx, row.ID)
	if err != nil || len(events) == 0 || events[0].Kind != "note" {
		t.Fatal(events, err)
	}
	var first struct {
		WatchOf struct {
			Run           int64
			Task, Trigger string
		} `json:"watch_of"`
	}
	if err := json.Unmarshal([]byte(events[0].Payload), &first); err != nil {
		t.Fatal(err)
	}
	var implementID int64
	for _, run := range f.runs("t1") {
		if run.Stage == "implement" {
			implementID = run.ID
			if row.Worktree != run.Worktree {
				t.Fatal("watch used different worktree", row, run)
			}
		}
	}
	if first.WatchOf.Run != implementID || first.WatchOf.Task != "g1/t1" || first.WatchOf.Trigger != "submit" {
		t.Fatal(first)
	}
}

func assertWatchUsage(t *testing.T, f *fixture, action string) {
	rows := watchRows(t, f)
	if rows[0].Status != "succeeded" || rows[0].Usage.Input != 1000 {
		t.Fatal(rows)
	}
	usage, err := f.db.Usage(f.ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range usage {
		if row.ID == store.WatchGoal {
			found = true
			if row.Input != 1000 || row.Runs != 1 {
				t.Fatal(row)
			}
		}
	}
	if !found {
		t.Fatal("watch Goal usage missing", usage)
	}
	wantInput := 10
	if action == "nudge" {
		wantInput = 15
	}
	for _, run := range f.runs("t1") {
		if run.Stage == "watch" || (run.Stage == "implement" && run.Usage.Input != wantInput) {
			t.Fatal(run)
		}
	}
	if f.task("t1").Status != graph.Done {
		t.Fatal("watch tokens exhausted implement budget")
	}
}

func watchAttempt(t *testing.T, f *fixture) *attemptState {
	a := &attemptState{task: f.task("t1"), worktree: f.dir, base: f.base, round: 1}
	a.task.Attempt = 1
	a.packet.GoalTitle, a.packet.GoalSpec = "Fixture", "Offline task lifecycle"
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestWatchProviderFailureIsScoped(t *testing.T) {
	t.Parallel()
	for _, kind := range []graph.Failure{graph.ProviderRejected, graph.ProviderUnavailable} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			f := newFakeWatchFixture(t, oneTask())
			a := watchAttempt(t, f)
			f.provider.set("t1/babysitter", func(context.Context, codex.Request, int) (codex.Response, error) {
				if kind == graph.ProviderRejected {
					return codex.Response{Status: "failed", Error: "rejected"}, nil
				}
				return codex.Response{}, codex.ErrProviderUnavailable
			})
			watch := f.e.watchCallback(a, "")
			if _, err := watch(f.ctx, "written_200", "trace"); failure(err) != kind {
				t.Fatal(err)
			}
			assertWatchBackoff(t, f, a, watch, kind)
			if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
				t.Fatal(err)
			}
			if _, err := f.db.CloseGoal(f.ctx, "g1", "fixture", "human"); err != nil {
				t.Fatal(err)
			}
			if err := f.db.AddGoal(f.ctx, graph.Goal{ID: "g2", Title: "Other", Spec: "Other task", Issue: 9}, []graph.Task{{GoalID: "g2", ID: "other", Title: "Other", Spec: "Other", Status: graph.ReadyStatus, Touches: []string{"other.txt"}}}, nil); err != nil {
				t.Fatal(err)
			}
			started := make(chan struct{}, 1)
			f.provider.set("other/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
				started <- struct{}{}
				<-ctx.Done()
				return codex.Response{}, ctx.Err()
			})
			f.tick()
			awaitSignal(t, started)
			f.clock.advance(watchDelay)
			f.provider.set("t1/babysitter", func(context.Context, codex.Request, int) (codex.Response, error) {
				return response(toolCall("ok", map[string]any{})), nil
			})
			if _, err := watch(f.ctx, "submit", "trace"); err != nil {
				t.Fatal(err)
			}
			rows := watchRows(t, f)
			if len(rows) != 2 || rows[1].Round != 2 || rows[0].Failure != kind {
				t.Fatal(rows)
			}
		})
	}
}

func assertWatchBackoff(t *testing.T, f *fixture, a *attemptState, watch func(context.Context, string, string) (string, error), kind graph.Failure) {
	if f.e.authPaused || !f.e.startAfter.IsZero() || f.e.backoff != 0 {
		t.Fatal("watch changed admission")
	}
	if strings.Count(f.log.String(), "watch provider failed") != 1 {
		t.Fatal(f.log.String())
	}
	if text, err := watch(f.ctx, "submit", "trace"); text != "" || err != nil {
		t.Fatal(text, err)
	}
	if len(watchRows(t, f)) != 1 {
		t.Fatal("backoff opened run")
	}
	events, err := f.db.Events(f.ctx, a.runID)
	if err != nil || len(events) != 1 || !strings.Contains(events[0].Payload, `"skipped":"`+string(kind)+`"`) {
		t.Fatal(events, err)
	}
}

func TestWatchRunDurationCap(t *testing.T) {
	t.Parallel()
	f := newWatchFixture(t, oneTask())
	entered := make(chan struct{}, 1)
	f.provider.set("t1/babysitter", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		entered <- struct{}{}
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.tick()
	awaitSignal(t, entered)
	f.clock.advance(watchDuration)
	f.done()
	rows := watchRows(t, f)
	if len(rows) != 1 || rows[0].Failure != graph.BudgetExhausted {
		t.Fatal(rows)
	}
	if !f.e.watchBackoffUntil.IsZero() {
		t.Fatal("duration created backoff")
	}
	if f.task("t1").Status != graph.Done {
		t.Fatal("watch timeout stopped implementer")
	}
}

func TestResetClosesOpenWatchRun(t *testing.T) {
	t.Parallel()
	f := newWatchFixture(t, oneTask())
	_, a := seedRestartAttempt(t, f)
	appendRestartEvent(t, f, a.runID, agent.ModelResponse, response(codex.Item{Kind: "message", Role: "assistant", Text: "Inspecting task"}), f.clock.Now())
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.WatchGoal, TaskID: store.WatchTask, Stage: "watch", Round: 1, Worktree: a.worktree, BaseCommit: a.base, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	f.e.watchBackoffUntil = f.clock.Now().Add(watchDelay)
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	rows := watchRows(t, f)
	if rows[0].ID != id || rows[0].Status != "interrupted" || rows[0].Failure != graph.Interrupted {
		t.Fatal(rows)
	}
	if !f.e.watchBackoffUntil.IsZero() {
		t.Fatal("backoff survived restart")
	}
	next := f.e.continued[taskKey{"g1", "t1"}]
	if next == nil || next.continuedFrom != a.runID || next.worktree != a.worktree || next.task.Attempt != 1 || next.conversation == nil {
		t.Fatal("implement continuation changed", next)
	}
	f.provider.set("t1/babysitter", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("ok", map[string]any{})), nil
	})
	f.done()
}

func TestWatchNoProgressClosesRun(t *testing.T) {
	t.Parallel()
	f := newFakeWatchFixture(t, oneTask())
	a := watchAttempt(t, f)
	f.provider.set("t1/babysitter", func(context.Context, codex.Request, int) (codex.Response, error) { return response(), nil })
	if text, err := f.e.watchCallback(a, "")(f.ctx, "written_200", "trace"); text != "" || failure(err) != graph.NoProgress {
		t.Fatal(text, err)
	}
	rows := watchRows(t, f)
	if len(rows) != 1 || rows[0].Status != "failed" || rows[0].Failure != graph.NoProgress {
		t.Fatal(rows)
	}
	if !f.e.watchBackoffUntil.IsZero() || f.e.authPaused {
		t.Fatal("no progress changed admission")
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
}

func TestWatchCancellationClosesRun(t *testing.T) {
	t.Parallel()
	f := newFakeWatchFixture(t, oneTask())
	a := watchAttempt(t, f)
	ctx, cancel := context.WithCancel(f.ctx)
	f.provider.set("t1/babysitter", func(context.Context, codex.Request, int) (codex.Response, error) {
		cancel()
		return codex.Response{}, context.Canceled
	})
	if _, err := f.e.watchCallback(a, "")(ctx, "submit", "trace"); failure(err) != graph.Interrupted {
		t.Fatal(err)
	}
	if rows := watchRows(t, f); rows[0].Status != "interrupted" {
		t.Fatal(rows)
	}
	if err := f.e.closeStage(f.ctx, a, &agent.RunError{Failure: "interrupted"}, ""); err != nil {
		t.Fatal(err)
	}
}
