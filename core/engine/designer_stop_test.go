package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func stopDesign(t *testing.T, f *fixture, turn store.DesignTurn) {
	if err := f.db.StopDesignTurn(f.ctx, turn.ChatID, turn.ID, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
}

func checkStoppedDesign(t *testing.T, f *fixture, turn store.DesignTurn, id int64) {
	row := readDesignTurn(t, f, turn)
	run, err := f.db.LastRun(f.ctx, designRef(), "design")
	if err != nil || run.ID != id || run.Status != "interrupted" || run.Failure != graph.Interrupted || row.RunID != id || row.Error != store.DesignTurnStopped || row.Answer != "" || row.AnsweredAt.IsZero() {
		t.Fatal(row, run, err)
	}
	if _, err := os.Stat(f.e.designTree(turn.ChatID)); !os.IsNotExist(err) {
		t.Fatal("worktree remains", err)
	}
}

func TestDesignTurnCancel(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, oneTask())
	cancelled, entered := make(chan struct{}, 1), make(chan struct{}, 1)
	taskEntered, briefEntered := make(chan struct{}, 1), make(chan struct{}, 1)
	taskCancelled, briefCancelled := make(chan struct{}, 1), make(chan struct{}, 1)
	for _, x := range []struct {
		key                string
		entered, cancelled chan struct{}
	}{
		{"/designer", entered, cancelled}, {"t1/implementer", taskEntered, taskCancelled}, {"/briefer", briefEntered, briefCancelled},
	} {
		f.provider.set(x.key, func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
			x.entered <- struct{}{}
			<-ctx.Done()
			x.cancelled <- struct{}{}
			return codex.Response{}, ctx.Err()
		})
	}
	turn := queueDesign(t, f, 0, "정지")
	queueBrief(t, f)
	f.tick()
	awaitSignal(t, entered)
	awaitSignal(t, taskEntered)
	awaitSignal(t, briefEntered)
	id := f.e.designers[turn.ChatID].runID
	stopDesign(t, f, turn)
	if err := f.e.stopDesigner(f.ctx); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, cancelled)
	finishDesigner(t, f)
	checkStoppedDesign(t, f, turn, id)
	if f.e.brief == nil || len(f.e.active) != 1 {
		t.Fatal("unrelated jobs removed")
	}
	for _, ch := range []chan struct{}{taskCancelled, briefCancelled} {
		select {
		case <-ch:
			t.Fatal("unrelated provider cancelled")
		default:
		}
	}
	other := queueDesign(t, f, 0, "다른 대화")
	if row := readDesignTurn(t, f, other); row.RunID != 0 || row.Error != "" || row.Answer != "" {
		t.Fatal(row)
	}
	if run, err := f.db.LastRun(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"}, "implement"); err != nil || run.Status != "running" {
		t.Fatal(run, err)
	}
}

func TestDesignStopWhilePaused(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "정지 모드")
	entered, cancelled := make(chan struct{}, 1), make(chan struct{}, 1)
	f.provider.set("/designer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		entered <- struct{}{}
		<-ctx.Done()
		cancelled <- struct{}{}
		return codex.Response{}, ctx.Err()
	})
	f.tick()
	awaitSignal(t, entered)
	id := f.e.designers[turn.ChatID].runID
	if _, err := f.db.SetRunControl(f.ctx, store.RunControl{Mode: store.ControlStopped}, nil); err != nil {
		t.Fatal(err)
	}
	f.tick()
	stopDesign(t, f, turn)
	f.tick()
	awaitSignal(t, cancelled)
	f.until(func() bool { return f.e.designers[turn.ChatID] == nil })
	checkStoppedDesign(t, f, turn, id)
}

func TestDesignTurnLateReply(t *testing.T) {
	t.Parallel()
	t.Run("worktree cleanup blocks next run", testDesignStopCleanup)
	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "초안 유지")
	spec, err := f.e.designSpec(f.ctx, &attemptState{}, turn, "")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(draftGoal("draft"))
	if _, err := spec.Design.SaveDraft("정지 전", raw); err != nil {
		t.Fatal(err)
	}
	entered, cancelled, release := make(chan struct{}, 1), make(chan struct{}, 1), make(chan struct{})
	defer close(release)
	f.provider.set("/designer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		entered <- struct{}{}
		if n == 0 {
			<-ctx.Done()
			cancelled <- struct{}{}
			<-release
		}
		return response(toolCall("reply", map[string]any{"text": "늦은 답"})), nil
	})
	f.tick()
	awaitSignal(t, entered)
	id := f.e.designers[turn.ChatID].runID
	stopDesign(t, f, turn)
	at := readDesignTurn(t, f, turn).AnsweredAt
	if _, err := spec.Design.SaveDraft("정지 후", raw); !errors.Is(err, store.ErrDesignTurnNotPending) {
		t.Fatal(err)
	}
	// Completion can arrive successfully even after the stop winner.
	if err := f.e.finishDesignTurn(f.ctx, turn, id, &agent.MaestroResult{Text: "늦은 답"}, store.DesignTurnMeta{AnsweredModel: "codex/designer", ContextUsed: 5, ContextWindow: 10}, nil); err != nil {
		t.Fatal(err)
	}
	next := queueDesign(t, f, turn.ChatID, "다음 메시지")
	f.tick()
	awaitSignal(t, cancelled)
	f.tick()
	if f.e.designers[turn.ChatID] == nil || f.e.designers[turn.ChatID].runID != id || readDesignTurn(t, f, next).RunID != 0 {
		t.Fatal("next run started before cleanup")
	}
	release <- struct{}{}
	finishDesigner(t, f)
	checkStoppedDesign(t, f, turn, id)
	row := readDesignTurn(t, f, turn)
	chat, _, err := f.db.DesignChat(f.ctx, turn.ChatID)
	if err != nil || !row.AnsweredAt.Equal(at) || row.ContextUsed != 5 || chat.Revision != 1 {
		t.Fatal(row, chat, err)
	}
	f.tick()
	awaitSignal(t, entered)
	finishDesigner(t, f)
	if row := readDesignTurn(t, f, next); row.Answer != "늦은 답" || row.RunID == id {
		t.Fatal(row)
	}
}

type designTreeGit struct {
	Git
	entered, release chan struct{}
}

func (g designTreeGit) RemoveWorktree(ctx context.Context, path, branch string) error {
	g.entered <- struct{}{}
	select {
	case <-g.release:
	case <-ctx.Done():
		return ctx.Err()
	}
	return g.Git.RemoveWorktree(ctx, path, branch)
}

func testDesignStopCleanup(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "cleanup")
	entered, treeEntered, release := make(chan struct{}, 1), make(chan struct{}, 1), make(chan struct{})
	defer close(release)
	f.e.deps.Git = designTreeGit{Git: f.git, entered: treeEntered, release: release}
	f.provider.set("/designer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		entered <- struct{}{}
		if n == 0 {
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		}
		return response(toolCall("reply", map[string]any{"text": "next"})), nil
	})
	f.tick()
	awaitSignal(t, entered)
	id := f.e.designers[turn.ChatID].runID
	stopDesign(t, f, turn)
	f.tick()
	awaitSignal(t, treeEntered)
	run, err := f.db.LastRun(f.ctx, designRef(), "design")
	if err != nil || run.ID != id || run.Status != "running" {
		t.Fatal("cleanup run closed prematurely", run, err)
	}
	next := queueDesign(t, f, turn.ChatID, "next")
	f.tick()
	if readDesignTurn(t, f, next).RunID != 0 {
		t.Fatal("next turn admitted during cleanup")
	}
	release <- struct{}{}
	finishDesigner(t, f)
	checkStoppedDesign(t, f, turn, id)
	f.e.deps.Git = f.git
	f.tick()
	finishDesigner(t, f)
	if row := readDesignTurn(t, f, next); row.Answer != "next" {
		t.Fatal(row)
	}
}

type designStartGit struct {
	Git
	before func()
}

func (g designStartGit) RemoteHead(ctx context.Context, remote, branch string) (string, error) {
	head, err := g.Git.RemoteHead(ctx, remote, branch)
	g.before()
	return head, err
}

func TestDesignTurnStopReset(t *testing.T) {
	t.Parallel()
	t.Run("stop before link", func(t *testing.T) {
		t.Parallel()
		f := newDesignFixture(t, nil)
		f.tick()
		turn := queueDesign(t, f, 0, "start race")
		f.e.deps.Git = designStartGit{Git: f.git, before: func() { stopDesign(t, f, turn) }}
		if err := f.e.startDesigner(f.ctx); err != nil {
			t.Fatal(err)
		}
		if f.e.designers[turn.ChatID] != nil || f.provider.count("/designer") != 0 {
			t.Fatal("stopped turn launched")
		}
		runs, err := f.db.Runs(f.ctx, designRef(), nil)
		if err != nil || len(runs) != 1 || runs[0].Status != "interrupted" {
			t.Fatal(runs, err)
		}
		f.e.deps.Git = f.git
		f.e = New(f.e.deps)
		f.tick()
		runs, err = f.db.Runs(f.ctx, designRef(), nil)
		if err != nil || len(runs) != 1 || f.e.designers[turn.ChatID] != nil {
			t.Fatal(runs, err)
		}
	})
	t.Run("stop after StartRun before link", testDesignStopAtStart)
	t.Run("link database error", testDesignLinkError)
	t.Run("reset stopped and ordinary interrupted", func(t *testing.T) {
		t.Parallel()
		f := newDesignFixture(t, nil)
		stopped := queueDesign(t, f, 0, "stopped")
		pending := queueDesign(t, f, 0, "ordinary interrupted")
		for _, turn := range []store.DesignTurn{stopped, pending} {
			id, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: f.clock.Now()})
			if err != nil {
				t.Fatal(err)
			}
			if err := f.db.SetDesignTurnRun(f.ctx, turn.ID, id); err != nil {
				t.Fatal(err)
			}
		}
		stopDesign(t, f, stopped)
		f.provider.set("/designer", func(context.Context, codex.Request, int) (codex.Response, error) {
			return response(toolCall("reply", map[string]any{"text": "재시작 답"})), nil
		})
		f.tick()
		finishDesigner(t, f)
		runs, err := f.db.Runs(f.ctx, designRef(), nil)
		if err != nil || len(runs) != 3 || runs[0].Status != "interrupted" || runs[1].Status != "interrupted" || runs[2].Status != "succeeded" {
			t.Fatal(runs, err)
		}
		if row := readDesignTurn(t, f, stopped); row.RunID != runs[0].ID || row.Error != store.DesignTurnStopped {
			t.Fatal(row)
		}
		if row := readDesignTurn(t, f, pending); row.RunID != runs[2].ID || row.Answer == "" {
			t.Fatal(row)
		}
	})
}

func testDesignStopAtStart(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "stop after StartRun")
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(f.ctx, `CREATE TRIGGER stop_at_start AFTER INSERT ON runs WHEN NEW.stage='design' BEGIN UPDATE design_turns SET error='사용자가 생성을 정지했습니다.',answered_at=created_at WHERE answer IS NULL AND error=''; END`); err != nil {
		t.Fatal(err)
	}
	if err := f.e.startDesigner(f.ctx); err != nil {
		t.Fatal(err)
	}
	runs, err := f.db.Runs(f.ctx, designRef(), nil)
	if err != nil || len(runs) != 1 || runs[0].Status != "interrupted" || f.e.designers[turn.ChatID] != nil || f.provider.count("/designer") != 0 {
		t.Fatal(runs, err)
	}
	if row := readDesignTurn(t, f, turn); row.RunID != 0 || row.Error != store.DesignTurnStopped {
		t.Fatal(row)
	}
}

func TestDesignTurnCleanupDeadline(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "cleanup deadline")
	entered, treeEntered, release := make(chan struct{}, 1), make(chan struct{}, 1), make(chan struct{})
	defer close(release)
	f.e.deps.Git = designTreeGit{Git: f.git, entered: treeEntered, release: release}
	f.provider.set("/designer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			r := response(toolCall("list_dir", map[string]any{"path": "."}))
			r.Provider, r.Model = "codex", "designer"
			return r, nil
		}
		entered <- struct{}{}
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.tick()
	awaitSignal(t, entered)
	id := f.e.designers[turn.ChatID].runID
	stopDesign(t, f, turn)
	f.tick()
	awaitSignal(t, treeEntered)
	// The injected cleanup context really expires; it cannot be reused to write.
	f.clock.advance(31 * time.Second)
	select {
	case err := <-f.e.designers[turn.ChatID].done:
		f.e.designers[turn.ChatID].done <- err
		if !errors.Is(err, context.Canceled) {
			t.Fatal("cleanup error lost", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("designer did not finish after cleanup deadline")
	}
	if err := f.e.collectDesigners(); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if f.e.designers[turn.ChatID] != nil {
		t.Fatal("finished job remains")
	}
	checkDesignStopRunUsage(t, f, id)
	row := readDesignTurn(t, f, turn)
	if row.Error != store.DesignTurnStopped || row.RunID != id || row.Uncached != 3 || row.Output != 3 || row.ContextUsed != 5 || row.AnsweredAt.IsZero() {
		t.Fatal(row)
	}
}

func TestDesignTurnStopDuringCleanup(t *testing.T) {
	t.Parallel()
	for _, kind := range []graph.Failure{graph.ProviderUnavailable, graph.ProviderRejected} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			turn := queueDesign(t, f, 0, "stop during cleanup")
			treeEntered, release := make(chan struct{}, 1), make(chan struct{})
			defer close(release)
			f.e.deps.Git = designTreeGit{Git: f.git, entered: treeEntered, release: release}
			f.provider.set("/designer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					r := response(toolCall("list_dir", map[string]any{"path": "."}))
					r.Provider, r.Model = "codex", "designer"
					return r, nil
				}
				if kind == graph.ProviderRejected {
					return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "rejected"}
				}
				return codex.Response{}, codex.ErrProviderUnavailable
			})
			f.tick()
			awaitSignal(t, treeEntered)
			id := f.e.designers[turn.ChatID].runID
			pending, err := f.db.PendingDesignTurn(f.ctx)
			if err != nil || pending == nil || pending.ID != turn.ID {
				t.Fatal(pending, err)
			}
			run, err := f.db.LastRun(f.ctx, designRef(), "design")
			if err != nil || run.Status != "running" {
				t.Fatal(run, err)
			}
			paused := f.e.authPaused // A provider rejection may already have paused admission.
			stopDesign(t, f, turn)
			stoppedAt := readDesignTurn(t, f, turn).AnsweredAt
			// Check both a tick-cancelled job and durable intent before another tick.
			if kind == graph.ProviderUnavailable {
				f.tick()
			}
			release <- struct{}{}
			finishDesigner(t, f)
			checkStoppedDesign(t, f, turn, id)
			row := readDesignTurn(t, f, turn)
			if row.AnsweredModel != "codex/designer" || row.ContextUsed != 5 || row.ContextWindow != 166667 || !row.AnsweredAt.Equal(stoppedAt) || row.Uncached != 3 || row.Output != 3 {
				t.Fatal(row)
			}
			checkDesignStopRunUsage(t, f, id)
			if f.e.authPaused != paused {
				t.Fatal("stop finalization changed admission's existing auth state")
			}
		})
	}
}

func checkDesignStopRunUsage(t *testing.T, f *fixture, id int64) {
	run, err := f.db.LastRun(f.ctx, designRef(), "design")
	if err != nil || run.ID != id || run.Status != "interrupted" || run.Failure != graph.Interrupted || run.FinishedAt.IsZero() || run.Usage != (store.Usage{Input: 5, CachedInput: 2, Output: 3}) {
		t.Fatal(run, err)
	}
}

func testDesignLinkError(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "DB error")
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(f.ctx, `CREATE TRIGGER reject_design_link BEFORE UPDATE OF run_id ON design_turns BEGIN SELECT RAISE(ABORT,'link failed'); END`); err != nil {
		t.Fatal(err)
	}
	if err := f.e.Tick(f.ctx); err == nil {
		t.Fatal("link error not returned")
	}
	runs, err := f.db.Runs(f.ctx, designRef(), nil)
	if err != nil || len(runs) != 1 || runs[0].Status != "interrupted" || f.e.designers[turn.ChatID] != nil {
		t.Fatal(runs, err)
	}
	if f.provider.count("/designer") != 0 {
		t.Fatal("provider launched on link error")
	}
}
