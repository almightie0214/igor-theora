package engine

import (
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
)

func caseDesignerStopOnlyThatChat(t *testing.T) { synctest.Test(t, bubblecaseDesignerStopOnlyThatChat) }

func bubblecaseDesignerStopOnlyThatChat(t *testing.T) {

	checkParallelDesigners(t, true)
}

func checkParallelDesigners(t *testing.T, stop bool) {
	f, turns, releases, cancelled := newParallelDesigns(t)
	runs, err := f.db.Runs(f.ctx, designRef(), nil)
	if err != nil || len(runs) != 2 || len(f.e.designers) != 2 || f.e.readWorkersActive() {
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
		awaitSignal(t, f.waitCtx, cancelled[0])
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
	if row.RunID == 0 || row.RunID != run.ID || run.Status != "running" || run.Round != round || run.Worktree != "" {
		t.Fatal(row, run)
	}
	if entries, err := designWorktrees(f.dir); err != nil || len(entries) != 0 {
		t.Fatal("design chat created a worktree", entries, err)
	}
	if job := f.e.designers[turn.ChatID]; job == nil || job.runID != row.RunID {
		t.Fatal("chat job not linked", job, row)
	}
}

// designWorktrees lists the chat worktrees the engine must never create.
func designWorktrees(dir string) ([]string, error) {
	names, err := os.ReadDir(filepath.Join(dir, ".theora", "worktrees"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var found []string
	for _, name := range names {
		if strings.HasPrefix(name.Name(), "designer-") {
			found = append(found, name.Name())
		}
	}
	return found, nil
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
	if found, err := designWorktrees(f.dir); err != nil || len(found) != 0 {
		t.Fatal("design chat created a worktree", found, err)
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
	if found, err := designWorktrees(f.dir); err != nil || len(found) != 0 {
		t.Fatal("chat created a worktree", found, err)
	}
}

func newParallelDesigns(t *testing.T) (*fixture, []store.DesignTurn, []chan struct{}, []chan struct{}) {
	f := newDesignFixture(t, nil)
	var turns []store.DesignTurn
	for i, name := range []string{"대화 A", "대화 B"} {
		model := fmt.Sprintf(`{"provider":%q,"model":"designer","effort":"high","context_tokens":200000}`, []string{"codex", "claude"}[i])
		chat, id, err := f.db.AddDesignTurn(f.ctx, 0, store.DesignTurnInput{Text: name, Model: model, Attachments: []store.DesignAttachment{{Name: "private.txt", Mime: "text/plain", Data: []byte("private " + name)}}}, f.clock.Now())
		if err != nil {
			t.Fatal(err)
		}
		turns = append(turns, readDesignTurn(t, f, store.DesignTurn{ID: id, ChatID: chat}))
	}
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
			if req.Provider != []string{"codex", "claude"}[i] || req.Effort != "high" {
				t.Errorf("chat model not isolated: %+v", req)
			}
			packet := req.Items[0].Text
			requireText(t, packet, "private "+turn.Text)
			if strings.Contains(packet, "private "+turns[1-i].Text) {
				t.Error("another chat attachment leaked")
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
		awaitSignal(t, f.waitCtx, signal)
	}
	return f, turns, releases, cancelled
}
