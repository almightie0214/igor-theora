package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestAssistantQuotaTelegram(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	f, _ := newAssistantFixture(t)
	snapshot := `{"provider":"codex","model":"designer","effort":"high","context_tokens":166667}`
	id, err := f.db.AcceptAssistantTelegram(f.ctx, 42, 1, "Telegram question", snapshot, "sandbox", nil, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	f.provider.set("/designer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return codex.Response{}, &codex.ErrQuotaReached{}
	})
	f.tick()
	finishDesigner(t, f)
	turns, err := f.db.AssistantTelegramTurns(f.ctx, 42)
	if err != nil || len(turns) != 1 || turns[0].ID != id || !strings.HasPrefix(turns[0].Error, "사용량 부족 · codex / designer ·") {
		t.Fatal(turns, err)
	}
	f.clock.advance(f.e.settings().Limits.ProviderBackoffInitial)
	f.tick()
	if f.provider.count("/designer") != 1 {
		t.Fatal("Telegram quota input ran twice")
	}
	requests := make(chan codex.Request, 1)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		return response(toolCall("reply", map[string]any{"text": "answer"})), nil
	})
	// Telegram is its own conversation, so its next turn continues the Telegram input rather than an assistant-room message.
	if _, err := f.db.AcceptAssistantTelegram(f.ctx, 42, 2, "anything next", snapshot, "sandbox", nil, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	f.tick()
	finishDesigner(t, f)
	req := awaitSignal(t, f.waitCtx, requests)
	requireText(t, briefJSON(req.Items), "Telegram question", "anything next")
	if strings.Contains(briefJSON(req.Items), "사용량 부족") {
		t.Fatal("display error entered assistant context", req.Items)
	}
}
