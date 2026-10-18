package engine

import (
	"context"
	"encoding/json"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"strings"
	"testing"
)

func briefJSON(value any) string { data, _ := json.Marshal(value); return string(data) }

func caseBriefRunAlongsideMaestroAndTask(t *testing.T) {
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
	awaitSignal(t, f.waitCtx, briefEntered)
	awaitSignal(t, f.waitCtx, maestroEntered)
	awaitSignal(t, f.waitCtx, taskEntered)
	if f.e.maestro == nil || f.e.brief == nil || len(f.e.active) != 1 {
		t.Fatal("independent admission failed")
	}
	for _, r := range f.runs("t1") {
		if r.Stage == "brief" {
			t.Fatal("brief attached to work Task")
		}
	}
}

func caseBriefRunReplyAnswers(t *testing.T) {
	t.Parallel()
	deps := newPacketDeps(t, oneTask())
	ctx := testContext(t)
	e := New(deps)
	t.Cleanup(func() { closePacketBrief(t, ctx, e) })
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
	finishPacketBrief(t, ctx, e)
	rows, err := deps.Store.UnsentBriefings(ctx, 42, deps.Clock.Now())
	if err != nil || len(rows) != 1 || rows[0].ID != b.ID || rows[0].Answer != "현재 작업은 닫혀 있습니다" || rows[0].RunID == 0 {
		t.Fatal(rows, err)
	}
	awaitSignal(t, ctx, e.wake)
	runs, err := deps.Store.Runs(ctx, briefRef(), nil)
	if err != nil || runs[0].Result != `{"action":"reply","text":"현재 작업은 닫혀 있습니다"}` {
		t.Fatal(runs, err)
	}
	usage, err := deps.Store.StageUsage(ctx)
	if err != nil || len(usage) != 1 || usage[0].ID != "brief" || usage[0].Input == 0 {
		t.Fatal(usage, err)
	}
}

func caseBriefRunFailureWritesError(t *testing.T) {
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
	case <-f.waitCtx.Done():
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

func closePacketBrief(t *testing.T, ctx context.Context, e *Engine) {
	if e.brief != nil {
		e.brief.cancel()
		finishPacketBrief(t, ctx, e)
	}
}

func finishPacketBrief(t *testing.T, ctx context.Context, e *Engine) {
	if e.brief == nil {
		t.Fatal("brief job missing")
	}
	select {
	case err := <-e.brief.done:
		e.brief = nil
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("brief timed out")
	}
}
