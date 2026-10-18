package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func briefJSON(value any) string { data, _ := json.Marshal(value); return string(data) }

func newBriefFixture(t *testing.T, tasks []graph.Task) *fixture {
	f := newFixture(t, tasks, nil)
	f.write(".theora/roles/briefer/agent.md", strings.Repeat("Report facts and forward instructions unchanged. ", 100))
	f.deps.Roles.Briefer = Role{Provider: "codex", Model: "briefer", ContextTokens: 166667}
	f.e = New(f.deps)
	t.Cleanup(func() {
		f.cancel()
		if err := f.e.stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return f
}

func queueBrief(t *testing.T, f *fixture) store.Briefing {
	if added, err := f.db.AddBriefing(f.ctx, 42, 1, "지금 어때?", f.clock.Now()); !added || err != nil {
		t.Fatal(added, err)
	}
	b, err := f.db.PendingBriefing(f.ctx, f.clock.Now())
	if err != nil || b == nil {
		t.Fatal(b, err)
	}
	return *b
}

func finishBrief(t *testing.T, f *fixture) {
	if f.e.brief == nil {
		t.Fatal("brief job missing")
	}
	select {
	case err := <-f.e.brief.done:
		f.e.brief = nil
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("brief timed out")
	}
}

func queuePacketBrief(t *testing.T, deps Deps) store.Briefing {
	ctx := context.Background()
	if added, err := deps.Store.AddBriefing(ctx, 42, 1, "지금 어때?", deps.Clock.Now()); !added || err != nil {
		t.Fatal(added, err)
	}
	b, err := deps.Store.PendingBriefing(ctx, deps.Clock.Now())
	if err != nil || b == nil {
		t.Fatal(b, err)
	}
	return *b
}

func closePacketBrief(t *testing.T, e *Engine) {
	if e.brief != nil {
		e.brief.cancel()
		finishPacketBrief(t, e)
	}
}

func finishPacketBrief(t *testing.T, e *Engine) {
	if e.brief == nil {
		t.Fatal("brief job missing")
	}
	select {
	case err := <-e.brief.done:
		e.brief = nil
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("brief timed out")
	}
}

func TestEngineStartsBriefRun(t *testing.T) {
	t.Parallel()
	deps := newPacketDeps(t, nil)
	e := New(deps)
	ctx := context.Background()
	t.Cleanup(func() { closePacketBrief(t, e) })
	entered := make(chan struct{}, 1)
	deps.Provider.(*testProvider).set("/briefer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Items[0].Text, "# Briefing", "지금 어때?", "# Snapshot", "Engine: running", "# Conversation", "# Finish")
		entered <- struct{}{}
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	queuePacketBrief(t, deps)
	if err := e.startBrief(ctx); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, entered)
	if err := e.startBrief(ctx); err != nil {
		t.Fatal(err)
	}
	runs, err := deps.Store.Runs(ctx, briefRef(), nil)
	if err != nil || len(runs) != 1 {
		t.Fatal(runs, err)
	}
	r := runs[0]
	if r.GoalID != store.BriefGoal || r.TaskID != store.BriefTask || r.Attempt != 0 || r.Round != 1 || r.Worktree != "" || r.Stage != "brief" {
		t.Fatal(r)
	}
	checkBriefIsolation(t, e)
}

func checkBriefIsolation(t *testing.T, e *Engine) {
	ctx, deps := context.Background(), e.deps
	if len(e.active) != 0 {
		t.Fatal("brief consumed slot")
	}
	goals, err := deps.Store.Goals(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range goals {
		if g.ID == store.BriefGoal {
			t.Fatal("reserved Goal listed")
		}
	}
	if current, err := deps.Store.LatestTaskRuns(ctx); err != nil || len(current) != 0 {
		t.Fatal(current, err)
	}
}

func TestBriefRunAlongsideMaestroAndTask(t *testing.T) {
	t.Parallel()
	f := newBriefFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1"}}, {ID: "t2", Touches: []string{"t2"}}})
	f.deps.Limits.MaxParallelTasks = 1
	f.e = New(f.deps)
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: 1, Stage: "implement", StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, id, "failed", graph.NeedsInput, `{}`, store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	f.transition("t1", graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "Which?", MaxAttempts: 3})
	briefEntered, maestroEntered, taskEntered := make(chan struct{}, 1), make(chan struct{}, 1), make(chan struct{}, 1)
	for key, ch := range map[string]chan struct{}{"/briefer": briefEntered, "t1/maestro": maestroEntered, "t2/implementer": taskEntered} {
		f.provider.set(key, func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
			ch <- struct{}{}
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		})
	}
	queueBrief(t, f)
	f.tick()
	awaitSignal(t, briefEntered)
	awaitSignal(t, maestroEntered)
	awaitSignal(t, taskEntered)
	if f.e.maestro == nil || f.e.brief == nil || len(f.e.active) != 1 {
		t.Fatal("independent admission failed")
	}
	for _, r := range f.runs("t1") {
		if r.Stage == "brief" {
			t.Fatal("brief attached to work Task")
		}
	}
}

func TestBriefRunReplyAnswers(t *testing.T) {
	t.Parallel()
	deps := newPacketDeps(t, oneTask())
	ctx := context.Background()
	e := New(deps)
	t.Cleanup(func() { closePacketBrief(t, e) })
	if _, err := deps.Store.CloseGoal(ctx, "g1", "fixture", "human"); err != nil {
		t.Fatal(err)
	}
	b := queuePacketBrief(t, deps)
	deps.Provider.(*testProvider).set("/briefer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("task", map[string]any{"ref": "g1/t1"}), toolCall("log", map[string]any{"ref": "g1/t1"})), nil
		}
		requireText(t, briefJSON(req.Items), "Implement t1", "closed: fixture")
		return response(toolCall("reply", map[string]any{"text": "현재 작업은 닫혀 있습니다"})), nil
	})
	if err := e.startBrief(ctx); err != nil {
		t.Fatal(err)
	}
	finishPacketBrief(t, e)
	rows, err := deps.Store.UnsentBriefings(ctx, 42, deps.Clock.Now())
	if err != nil || len(rows) != 1 || rows[0].ID != b.ID || rows[0].Answer != "현재 작업은 닫혀 있습니다" || rows[0].RunID == 0 {
		t.Fatal(rows, err)
	}
	awaitSignal(t, e.wake)
	runs, err := deps.Store.Runs(ctx, briefRef(), nil)
	if err != nil || runs[0].Result != `{"action":"reply","text":"현재 작업은 닫혀 있습니다"}` {
		t.Fatal(runs, err)
	}
	usage, err := deps.Store.StageUsage(ctx)
	if err != nil || len(usage) != 1 || usage[0].ID != "brief" || usage[0].Input == 0 {
		t.Fatal(usage, err)
	}
}

func TestBriefRunFailureWritesError(t *testing.T) {
	t.Parallel()
	for _, kind := range []graph.Failure{graph.BudgetExhausted, graph.ProviderUnavailable, graph.ProviderRejected} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			f := newBriefFixture(t, nil)
			b := queueBrief(t, f)
			f.e.deps.Limits.MaxTotalTokens = 1
			f.provider.set("/briefer", func(context.Context, codex.Request, int) (codex.Response, error) {
				if kind == graph.ProviderUnavailable {
					return codex.Response{}, codex.ErrProviderUnavailable
				}
				if kind == graph.ProviderRejected {
					return codex.Response{Status: "failed", Error: "rejected"}, nil
				}
				return response(toolCall("usage", map[string]any{})), nil
			})
			f.tick()
			finishBrief(t, f)
			pending, err := f.db.PendingBriefing(f.ctx, f.clock.Now())
			if err != nil {
				t.Fatal(err)
			}
			if kind == graph.BudgetExhausted {
				rows, err := f.db.UnsentBriefings(f.ctx, 42, f.clock.Now())
				if err != nil || len(rows) != 1 || rows[0].Error != string(kind) || pending != nil {
					t.Fatal(rows, pending, err)
				}
			} else if pending == nil || pending.ID != b.ID {
				t.Fatal("transient failure lost request", pending)
			}
		})
	}
}

func TestBriefRunsClosedAtStart(t *testing.T) {
	t.Parallel()
	f := newBriefFixture(t, nil)
	queueBrief(t, f)
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.BriefGoal, TaskID: store.BriefTask, Stage: "brief", Round: 1, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	f.provider.set("/briefer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("reply", map[string]any{"text": "after restart"})), nil
	})
	f.tick()
	finishBrief(t, f)
	runs, err := f.db.Runs(f.ctx, briefRef(), nil)
	if err != nil || len(runs) != 2 || runs[0].ID != id || runs[0].Failure != graph.Interrupted || runs[1].Round != 2 || runs[1].Status != "succeeded" {
		t.Fatal(runs, err)
	}
}

func TestBriefRunTellRecordsOperatorMessage(t *testing.T) {
	t.Parallel()
	tasks := []graph.Task{{ID: "t1"}, {ID: "t2"}, {ID: "t3"}, {ID: "t4"}, {ID: "t5"}}
	deps := newPacketDeps(t, tasks)
	e := New(deps)
	ctx := context.Background()
	t.Cleanup(func() { closePacketBrief(t, e) })
	for i := 1; i <= 4; i++ {
		if _, err := deps.Store.StartRun(ctx, store.Run{GoalID: "g1", TaskID: fmt.Sprintf("t%d", i), Attempt: 1, Stage: "implement", StartedAt: deps.Clock.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := deps.Store.CloseGoal(ctx, "g1", "fixture", "human"); err != nil {
		t.Fatal(err)
	}
	b := queuePacketBrief(t, deps)
	deps.Provider.(*testProvider).set("/briefer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			calls := []codex.Item{}
			for i := 1; i <= 5; i++ {
				c := toolCall("tell", map[string]any{"ref": fmt.Sprintf("g1/t%d", i), "text": "원문 지시"})
				c.CallID = fmt.Sprint(i)
				calls = append(calls, c)
			}
			return response(calls...), nil
		case 1:
			requireText(t, briefJSON(req.Items), "at most 3 Tasks", "아직 시작하지 않은 Task")
			return codex.Response{}, codex.ErrProviderUnavailable
		case 2:
			return response(toolCall("tell", map[string]any{"ref": "g1/t1", "text": "원문 지시"})), nil
		default:
			requireText(t, briefJSON(req.Items), "이미 전달됨")
			return response(toolCall("reply", map[string]any{"text": "세 Task에 전달했습니다"})), nil
		}
	})
	if err := e.startBrief(ctx); err != nil {
		t.Fatal(err)
	}
	finishPacketBrief(t, e)
	pending, err := deps.Store.PendingBriefing(ctx, deps.Clock.Now())
	if err != nil || pending == nil {
		t.Fatal(pending, err)
	}
	deps.Clock.(*testClock).advance(time.Minute)
	if err := e.startBrief(ctx); err != nil {
		t.Fatal(err)
	}
	finishPacketBrief(t, e)
	checkBriefNotes(t, deps, b.ID)
}

func checkBriefNotes(t *testing.T, deps Deps, id int64) {
	for i := 1; i <= 4; i++ {
		events, err := deps.Store.OperatorMessages(context.Background(), graph.TaskRef{GoalID: "g1", ID: fmt.Sprintf("t%d", i)})
		want := 1
		if i == 4 {
			want = 0
		}
		if err != nil || len(events) != want {
			t.Fatal(i, events, err)
		}
		if want == 0 {
			continue
		}
		var note struct {
			Message map[string]string `json:"operator_message"`
		}
		if err := json.Unmarshal([]byte(events[0].Payload), &note); err != nil {
			t.Fatal(err)
		}
		if note.Message["by"] != "human" || note.Message["via"] != "telegram" || note.Message["key"] != fmt.Sprintf("briefing:%d", id) || note.Message["text"] != "원문 지시" {
			t.Fatal(note)
		}
	}
}
