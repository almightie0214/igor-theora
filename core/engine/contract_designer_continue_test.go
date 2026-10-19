package engine

import (
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
	"strings"
	"testing"
)

func caseDesignerContinuesTurn(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	steered, first := designSteeredInput(t, f)
	requests := make(chan codex.Request, 10)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		requests <- req
		r := response(toolCall("reply", map[string]any{"text": fmt.Sprintf("answer %d", n), "draft_action": &agent.DraftAction{Action: "delete", Goal: "draft", Revision: 1}}))
		if n == 0 {
			requireText(t, req.Items[0].Text, "steered user")
			if strings.Contains(req.Items[0].Text, store.DesignSteeredText) {
				t.Error("notice in fresh request", req.Items)
			}
			r = response(toolCall("save_draft", map[string]any{"design": "current draft 原文", "goal": draftGoal("draft")}))
		}
		r.Provider, r.Model = req.Provider, req.Model
		if n == 2 {

			r.Usage = codex.Usage{Input: designTurnTokens + 100, Output: 3}
		}
		return r, nil
	})
	f.tick()
	finishDesigner(t, f)
	first = readDesignTurn(t, f, first)
	awaitSignal(t, f.waitCtx, requests)
	if first.Answer != "answer 1" || !strings.Contains(first.Notice, "초안삭제 r1") {
		t.Fatal("notice storage", first)
	}
	last := awaitSignal(t, f.waitCtx, requests)
	chat, _, err := f.db.DesignChat(f.ctx, first.ChatID)
	designOK(t, err)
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
	checkDesignNoticeContext(t, f, second, steered, first)
	events, err := f.db.Events(f.ctx, second.RunID)
	if err != nil || continuedNote(events) != first.RunID {
		t.Fatal("continued_from missing", err)
	}
}

func designOK(t *testing.T, err error) {
	if err != nil {
		t.Fatal(err)
	}
}

func designSteeredInput(t *testing.T, f *fixture) (store.DesignTurn, store.DesignTurn) {
	turn := queueDesign(t, f, 0, "steered user")
	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: f.clock.Now()})
	designOK(t, err)
	designOK(t, f.db.SetDesignTurnRun(f.ctx, turn.ID, run))
	next, err := f.db.AcceptDesignTurn(f.ctx, turn.ChatID, store.DesignTurnInput{Text: "first", Model: turn.Model, Mode: "steer", RequestID: "steer"}, f.clock.Now())
	designOK(t, err)
	if err := f.e.publishDesignTurn(f.ctx, turn, run, designSteeredResult(), store.DesignTurnMeta{}); !errors.Is(err, store.ErrDesignSteered) {
		t.Fatal(err)
	}
	designOK(t, f.db.FinishRun(f.ctx, run, "succeeded", "", "null", store.Usage{}, f.clock.Now()))
	rows, err := f.db.DesignDeliveries(f.ctx, turn.ChatID)
	designOK(t, err)
	if row := rows[0]; row.Delivery != "steered" || row.Answer != "" || row.Notice != store.DesignSteeredText || !row.Complete() {
		t.Fatal(row)
	}
	return rows[0].DesignTurn, next.DesignTurn
}

func checkDesignNoticeContext(t *testing.T, f *fixture, current store.DesignTurn, prior ...store.DesignTurn) {
	packet, _, err := f.e.designPacket(f.ctx, current, 166667)
	designOK(t, err)
	for _, text := range []string{packet, assistantConversation(prior, current.ID)} {
		for _, turn := range prior {
			requireText(t, text, turn.Text, turn.Answer)
			if turn.Notice == "" || strings.Contains(text, turn.Notice) {
				t.Fatal("notice in context", turn, text)
			}
		}
	}
}
