package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestDesignersRunPerChat(t *testing.T) {
	t.Parallel()
	checkParallelDesigners(t, false)
}

func TestDesignerStopOnlyThatChat(t *testing.T) {
	t.Parallel()
	checkParallelDesigners(t, true)
}

func newParallelDesigns(t *testing.T) (*fixture, []store.DesignTurn, []chan struct{}, []chan struct{}) {
	f := newDesignFixture(t, nil)
	turns := []store.DesignTurn{queueDesign(t, f, 0, "대화 A"), queueDesign(t, f, 0, "대화 B")}
	entered := []chan struct{}{make(chan struct{}, 1), make(chan struct{}, 1)}
	releases := []chan struct{}{make(chan struct{}), make(chan struct{})}
	cancelled := []chan struct{}{make(chan struct{}, 1), make(chan struct{}, 1)}
	t.Cleanup(func() {
		if err := f.e.stop(f.ctx); err != nil {
			t.Error(err)
		}
	})
	f.provider.set("/designer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		for i, turn := range turns {
			if req.CacheKey != fmt.Sprintf("design-chat:%d", turn.ChatID) {
				continue
			}
			entered[i] <- struct{}{}
			select {
			case <-ctx.Done():
				cancelled[i] <- struct{}{}
				return codex.Response{}, ctx.Err()
			case <-releases[i]:
				return response(toolCall("reply", map[string]any{"text": turn.Text + " 답"})), nil
			}
		}
		return codex.Response{}, errors.New("unexpected design cache key")
	})
	f.tick()
	for _, signal := range entered {
		awaitSignal(t, signal)
	}
	return f, turns, releases, cancelled
}

func checkParallelDesigners(t *testing.T, stop bool) {
	f, turns, releases, cancelled := newParallelDesigns(t)
	runs, err := f.db.Runs(f.ctx, designRef(), nil)
	if err != nil || len(runs) != 2 || len(f.e.designers) != 2 || !f.e.readWorkersActive() {
		t.Fatal(runs, err)
	}
	for i, turn := range turns {
		checkParallelDesignStart(t, f, turn, runs[i], i+1)
	}
	ids := f.e.waitingRuns()
	slices.Sort(ids)
	if !slices.Equal(ids, []int64{runs[0].ID, runs[1].ID}) {
		t.Fatal("rebuild misses chat runs", ids)
	}
	f.tick()
	if f.provider.count("/designer") != 2 {
		t.Fatal("active chats admitted twice")
	}
	if stop {
		stopDesign(t, f, turns[0])
		f.tick()
		awaitSignal(t, cancelled[0])
	} else {
		close(releases[0])
	}
	if f.e.designers[turns[0].ChatID] != nil {
		finishDesignerChat(t, f, turns[0].ChatID)
	}
	f.tick()
	checkParallelDesignOutcome(t, f, turns, stop)
	select {
	case <-cancelled[1]:
		t.Fatal("other chat cancelled")
	default:
	}
	close(releases[1])
	finishDesignerChat(t, f, turns[1].ChatID)
	checkParallelDesignFinished(t, f, turns)
}

func checkParallelDesignStart(t *testing.T, f *fixture, turn store.DesignTurn, run store.Run, round int) {
	row := readDesignTurn(t, f, turn)
	wantPath := filepath.Join(f.dir, ".theora", "worktrees", fmt.Sprintf("designer-%d", turn.ChatID))
	if row.RunID == 0 || row.RunID != run.ID || run.Status != "running" || run.Round != round || run.Worktree != wantPath {
		t.Fatal(row, run)
	}
	if _, err := os.Stat(wantPath); err != nil {
		t.Fatal(err)
	}
	if job := f.e.designers[turn.ChatID]; job == nil || job.runID != row.RunID {
		t.Fatal("chat job not linked", job, row)
	}
}

func checkParallelDesignOutcome(t *testing.T, f *fixture, turns []store.DesignTurn, stop bool) {
	runs, err := f.db.Runs(f.ctx, designRef(), nil)
	if err != nil || len(runs) != 2 || runs[1].Status != "running" {
		t.Fatal(runs, err)
	}
	row := readDesignTurn(t, f, turns[0])
	if stop {
		if runs[0].Status != "interrupted" || runs[0].Failure != graph.Interrupted || row.Error != store.DesignTurnStopped || row.Answer != "" {
			t.Fatal(row, runs[0])
		}
	} else if runs[0].Status != "succeeded" || row.Answer != "대화 A 답" {
		t.Fatal(row, runs[0])
	}
	if _, err := os.Stat(f.e.designTree(turns[1].ChatID)); err != nil {
		t.Fatal("other chat tree removed", err)
	}
	if ids := f.e.waitingRuns(); !slices.Equal(ids, []int64{runs[1].ID}) {
		t.Fatal("remaining chat missing from rebuild", ids)
	}
}

func checkParallelDesignFinished(t *testing.T, f *fixture, turns []store.DesignTurn) {
	runs, err := f.db.Runs(f.ctx, designRef(), nil)
	if err != nil || runs[1].Status != "succeeded" || readDesignTurn(t, f, turns[1]).Answer != "대화 B 답" {
		t.Fatal(runs, err)
	}
	if len(f.e.designers) != 0 || f.e.readWorkersActive() || len(f.e.waitingRuns()) != 0 {
		t.Fatal("finished chat jobs remain")
	}
	for _, turn := range turns {
		if _, err := os.Stat(f.e.designTree(turn.ChatID)); !os.IsNotExist(err) {
			t.Fatal("chat tree remains", err)
		}
	}
}

func TestDesignerResetRemovesChatTrees(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	root := filepath.Join(f.dir, ".theora", "worktrees")
	for _, name := range []string{"designer", "designer-3", "designer-7"} {
		if err := f.git.AddWorktree(f.ctx, filepath.Join(root, name), "", f.base); err != nil {
			t.Fatal(err)
		}
	}
	unowned := filepath.Join(root, "designer-8")
	if err := os.Mkdir(unowned, 0700); err != nil {
		t.Fatal(err)
	}
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"designer", "designer-3", "designer-7"} {
		for _, suffix := range []string{"", ".owner"} {
			if _, err := os.Stat(filepath.Join(root, name) + suffix); !os.IsNotExist(err) {
				t.Fatal("reset left chat tree", name, suffix, err)
			}
		}
	}
	if _, err := os.Stat(unowned); err != nil {
		t.Fatal("unowned tree removed", err)
	}
}

func TestDesignersShutdownCancelsAllChats(t *testing.T) {
	t.Parallel()
	f, turns, _, cancelled := newParallelDesigns(t)
	if err := f.e.stop(f.ctx); err != nil {
		t.Fatal(err)
	}
	for _, signal := range cancelled {
		awaitSignal(t, signal)
	}
	runs, err := f.db.Runs(f.ctx, designRef(), nil)
	if err != nil || len(runs) != 2 || len(f.e.designers) != 0 {
		t.Fatal(runs, err)
	}
	for i, turn := range turns {
		row := readDesignTurn(t, f, turn)
		if runs[i].Status != "interrupted" || runs[i].Failure != graph.Interrupted || row.Answer != "" || row.Error != "" {
			t.Fatal("shutdown lost the ordinary pending turn", row, runs[i])
		}
	}
}

func TestDesignersCollectAllResults(t *testing.T) {
	t.Parallel()
	first, second := errors.New("first chat failed"), errors.New("second chat failed")
	e := &Engine{designers: make(map[int64]*backgroundJob)}
	for chat, result := range map[int64]error{3: first, 7: second} {
		j := &backgroundJob{done: make(chan error, 1)}
		j.done <- result
		e.designers[chat] = j
	}
	pending := &backgroundJob{done: make(chan error, 1)}
	e.designers[9] = pending
	if err := e.collectCompleted(context.Background()); !errors.Is(err, first) || !errors.Is(err, second) || len(e.designers) != 1 || e.designers[9] != pending {
		t.Fatal("chat errors not joined or pending job lost", err)
	}
	if err := e.collectCompleted(context.Background()); err != nil {
		t.Fatal("chat error collected twice", err)
	}
	pending.done <- nil
	if err := e.collectCompleted(context.Background()); err != nil || len(e.designers) != 0 {
		t.Fatal("completed chat remains", err)
	}
}
