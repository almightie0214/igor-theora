package engine

import (
	"context"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"strings"
	"testing"
)

func caseDesignerContinuesTurn(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	requests := make(chan codex.Request, 10)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		requests <- req
		r := response(toolCall("reply", map[string]any{"text": fmt.Sprintf("answer %d", n)}))
		if n == 0 {
			r = response(toolCall("save_draft", map[string]any{"design": "current draft 原文", "goal": draftGoal("draft")}))
		}
		r.Provider, r.Model = req.Provider, req.Model
		if n == 2 {

			r.Usage = codex.Usage{Input: designTurnTokens + 100, Output: 3}
		}
		return r, nil
	})
	first := queueDesign(t, f, 0, "first")
	f.tick()
	finishDesigner(t, f)
	first = readDesignTurn(t, f, first)
	awaitSignal(t, f.waitCtx, requests)
	last := awaitSignal(t, f.waitCtx, requests)
	chat, _, err := f.db.DesignChat(f.ctx, first.ChatID)
	if err != nil {
		t.Fatal(err)
	}
	second := queueDesign(t, f, first.ChatID, "continue 原文")
	f.tick()
	finishDesigner(t, f)
	next := awaitSignal(t, f.waitCtx, requests)
	if len(next.Items) <= len(last.Items) || briefJSON(next.Items[:len(last.Items)]) != briefJSON(last.Items) || next.CacheKey != last.CacheKey {
		t.Fatalf("continuation lost request prefix or cache key: lengths %d/%d, keys %q/%q, logs=%s", len(next.Items), len(last.Items), next.CacheKey, last.CacheKey, f.log.String())
	}
	if next.Items[len(last.Items)].Name != "reply" || next.Items[len(last.Items)+1].Kind != "function_call_output" || next.Items[len(last.Items)+1].CallID != "reply" {
		t.Fatal("last main response and paired tool result missing")
	}
	message := next.Items[len(next.Items)-1]
	if message.Role != "user" || !strings.HasPrefix(message.Text, "# Turn\n") {
		t.Fatal(message)
	}
	requireText(t, message.Text, "## Base\nmain 그대로", "## Draft\nrevision 1\n"+string(chat.Draft), "## Goals", "## Message\ncontinue 原文", "## Finish")
	second = readDesignTurn(t, f, second)
	if second.Answer != "answer 2" || second.Error != "" {
		t.Fatal("first noncached input charged to turn budget", second)
	}
	events, err := f.db.Events(f.ctx, second.RunID)
	if err != nil || continuedNote(events) != first.RunID {
		t.Fatal("continued_from missing", err)
	}
}
