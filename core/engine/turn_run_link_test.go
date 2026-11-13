package engine

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseTurnRunLink(t *testing.T) {
	for _, kind := range []string{"chat", "review", "compact", "precompact"} {
		t.Run(kind, parallelFixtureBubble(func(t *testing.T) { checkTurnRunLink(t, kind) }))
	}
}

func checkTurnRunLink(t *testing.T, kind string) {
	f := newDesignFixture(t, nil)
	turn := runLinkTurn(t, f, kind)
	var prior int64
	for i := 0; i < 2; i++ {
		var run int64
		if kind == "chat" {
			f.write("read.txt", "recorded before interruption")
			run, _ = interruptAssistant(t, f, turn, "closed interrupted", toolCall("read_file", map[string]any{"path": filepath.Join(f.dir, "read.txt")}))
		} else {
			run = interruptRunLinkTurn(t, f, turn, kind)
		}
		if run == 0 || run == prior {
			t.Fatal("restart did not create a new run", run, prior)
		}
		assertTurnPriorRun(t, f, run, prior)
		prior = run
		reopenDesignQueue(t, f)
	}
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if agent.CheckpointRequest(req) {
			return chatDeltaResponse(chatDelta), nil
		}
		return designAnswer(req, "finished"), nil
	})
	f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return passReview(), nil })
	f.tick()
	finishDesigner(t, f)
	row := readDesignTurn(t, f, turn)
	if row.RunID == prior || row.Error != "" || row.Answer == "" {
		t.Fatal("restarted turn did not finish", row)
	}
	assertTurnPriorRun(t, f, row.RunID, prior)
	if kind != "chat" && continuedNote(designRunEvents(t, f, turn)) != 0 {
		t.Fatal("link must not depend on conversation restoration", kind)
	}
}

func runLinkTurn(t *testing.T, f *fixture, kind string) store.DesignTurn {
	if kind == "review" {
		card := draftGoal("draft")
		card["design"] = reviewDraftText
		return requestDraftReview(t, f, 0, card)
	}
	if kind == "chat" {
		return queueDesign(t, f, 0, "interrupt this turn twice")
	}
	var chat int64
	for i := 0; i < 2; i++ {
		history := queueDesign(t, f, chat, "history")
		chat = history.ChatID
		completeChatInput(t, f, history, strings.Repeat("文", 21000), false)
	}
	if kind == "precompact" {
		return queueDesign(t, f, chat, "interrupt before the main request")
	}
	id, err := f.db.RequestDesignCompact(f.ctx, chat, f.clock.Now())
	designOK(t, err)
	return readDesignTurn(t, f, store.DesignTurn{ChatID: chat, ID: id})
}

func interruptRunLinkTurn(t *testing.T, f *fixture, turn store.DesignTurn, kind string) int64 {
	entered := make(chan codex.Request, 1)
	key := "/designer"
	if kind == "review" {
		key = "/reviewer"
	}
	f.provider.set(key, func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		entered <- req
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.tick()
	job := f.e.designers[turn.ChatID]
	if job == nil {
		t.Fatal("turn did not start", f.log.String())
	}
	var req codex.Request
	select {
	case req = <-entered:
	case err := <-job.done:
		job.done <- err
		t.Fatal("turn ended before interruption", err, f.log.String())
	case <-f.waitCtx.Done():
		t.Fatal("request did not arrive")
	}
	if (kind == "compact" || kind == "precompact") && !agent.CheckpointRequest(req) {
		t.Fatal("expected a checkpoint-only interrupted run", req)
	}
	run := job.runID
	job.cancel()
	finishDesigner(t, f)
	row := readDesignTurn(t, f, turn)
	if row.RunID != run || row.Answer != "" || row.Error != "" {
		t.Fatal("interrupted turn must remain pending", row)
	}
	if kind == "precompact" {
		prior, found, err := conversationFromEvents(designRunEvents(t, f, turn))
		designOK(t, err)
		if found || prior != nil {
			t.Fatal("checkpoint-only run unexpectedly has a restorable conversation", prior)
		}
	}
	return run
}

func assertTurnPriorRun(t *testing.T, f *fixture, run, want int64) {
	t.Helper()
	events, err := f.db.Events(f.ctx, run)
	designOK(t, err)
	count := 0
	for _, event := range events {
		if event.Kind != agent.Note {
			continue
		}
		var note map[string]json.RawMessage
		designOK(t, json.Unmarshal([]byte(event.Payload), &note))
		if raw, ok := note["turn_prior_run"]; ok {
			var got int64
			designOK(t, json.Unmarshal(raw, &got))
			count++
			if got != want || want == 0 {
				t.Fatalf("run %d turn_prior_run = %d, want %d", run, got, want)
			}
		}
	}
	if (want != 0 && count != 1) || (want == 0 && count != 0) {
		t.Fatalf("run %d has %d prior-run notes, want prior %d", run, count, want)
	}
}
