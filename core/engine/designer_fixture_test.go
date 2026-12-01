//theora:reads roles/designer/agent.md roles/designer/tools.md

package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func runDesignChatInput(t *testing.T, f *fixture, turn store.DesignTurn) {
	a, err := f.e.openDesignTurn(f.ctx, turn)
	designOK(t, err)
	deliveries, err := f.db.DesignDeliveries(f.ctx, turn.ChatID)
	designOK(t, err)
	linked := false
	for _, delivery := range deliveries {
		if delivery.ID == turn.ID {
			linked, err = f.e.linkDesigner(f.ctx, a, delivery)
			designOK(t, err)
		}
	}
	if !linked {
		t.Fatal("assistant input was not claimed")
	}
	meta, err := f.e.runDesignWork(f.ctx, a, turn)
	designOK(t, err)
	designOK(t, f.db.SetDesignRunResult(f.ctx, a.runID, a.result))
	designOK(t, f.e.finishDesignTurn(f.ctx, turn, a.runID, a.result, meta, nil))
	designOK(t, f.e.closeStage(f.ctx, a, nil, ""))
}

func interruptDesignChat(t *testing.T, f *fixture, turn store.DesignTurn, mode string, call codex.Item) (int64, *agent.Conversation) {
	entered := make(chan struct{})
	start := f.provider.count("/designer")
	f.provider.set("/designer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == start {
			return response(call), nil
		}
		close(entered)
		if mode == "provider failure" {
			return codex.Response{}, codex.ErrProviderUnavailable
		}
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	run := f.e.chat.designers[turn.ChatID].runID
	if mode != "provider failure" {
		f.e.chat.designers[turn.ChatID].cancel()
	}
	finishDesigner(t, f)
	row := readDesignTurn(t, f, turn)
	if row.Error != "" || row.Answer != "" || row.RunID != run {
		t.Fatal("expected unfinished linked turn", row)
	}
	if mode == "provider failure" {
		f.clock.advance(time.Hour)
	}
	events, err := f.db.Events(f.ctx, run)
	designOK(t, err)
	prior, found, err := conversationFromEvents(events)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	return run, prior
}

func checkDesignChatStream(t *testing.T, f *fixture) {
	run, err := f.db.LastRun(f.ctx, designRef(), "design")
	if err != nil || run.Worktree != "" || run.Stage != "design" || run.Status != "succeeded" {
		t.Fatal(run, err)
	}
	if len(f.calls("AddWorktree")) != 0 {
		t.Fatal("assistant created a worktree")
	}
	events, err := f.db.Events(f.ctx, run.ID)
	designOK(t, err)
	streamed := false
	for _, event := range events {
		if event.Kind == agent.Note && strings.Contains(event.Payload, `"design_stream"`) && strings.Contains(event.Payload, "첫 답") {
			streamed = true
		}
	}
	if !streamed {
		t.Fatal("no assistant answer stream note", events)
	}
}

func openDesignChatRun(t *testing.T, f *fixture, turn store.DesignTurn) int64 {
	runID, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: f.clock.Now()})
	designOK(t, err)
	designOK(t, claimDesignTurn(t, f, turn.ID, runID))
	reopenDesignQueue(t, f)

	return runID
}

func newDesignChatFixture(t *testing.T, tasks ...graph.Task) (*fixture, int64) {
	f := newDesignFixture(t, tasks)
	// One chat contract: the merged designer role files serve every chat.
	for _, name := range []string{"agent.md", "tools.md"} {
		data, err := os.ReadFile(filepath.Join(repoRoot(), "roles", "designer", name))
		designOK(t, err)
		f.write(filepath.Join(".theora", "roles", "designer", name), string(data))
	}
	chat, err := f.db.AddDesignChat(f.ctx, f.clock.Now())
	designOK(t, err)
	return f, chat
}

func queueDesignChat(t *testing.T, f *fixture, chat int64, text string) store.DesignTurn {
	d, err := f.db.AcceptDesignTurn(f.ctx, chat, store.DesignTurnInput{Text: text, Model: `{"provider":"codex","model":"designer","effort":"high","context_tokens":166667}`}, f.clock.Now())
	designOK(t, err)
	return d.DesignTurn
}
