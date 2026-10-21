package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

// Every chat turn builds one fresh packet: earlier turns' user words and answers
// only, never an earlier run's tool calls or results.
func caseDesignerContinuesTurn(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	steered, first := designSteeredInput(t, f)
	requests := make(chan codex.Request, 10)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		requests <- req
		r := response(toolCall("reply", map[string]any{"text": fmt.Sprintf("answer %d", n), "draft_action": &agent.DraftAction{Action: "register", Goal: "draft", Revision: 2}}))
		if n == 0 {
			requireText(t, req.Items[0].Text, "steered user")
			if strings.Contains(req.Items[0].Text, store.DesignSteeredText) {
				t.Error("notice in fresh request", req.Items)
			}
			r = response(toolCall("save_draft", map[string]any{"design": "current draft 原文", "goal": draftGoal("draft")}))
		}
		r.Provider, r.Model = req.Provider, req.Model
		return r, nil
	})
	f.tick()
	finishDesigner(t, f)
	first = readDesignTurn(t, f, first)
	awaitSignal(t, f.waitCtx, requests)
	if first.Answer != "answer 1" || !strings.Contains(first.Notice, "등록하지 않았습니다") {
		t.Fatal("notice storage", first)
	}
	last := awaitSignal(t, f.waitCtx, requests)
	second := queueDesign(t, f, first.ChatID, "continue 原文")
	f.tick()
	finishDesigner(t, f)
	next := awaitSignal(t, f.waitCtx, requests)
	if len(next.Items) != 1 || next.CacheKey != last.CacheKey {
		t.Fatalf("chat packet is one item with the chat cache key: %d %q %q", len(next.Items), next.CacheKey, last.CacheKey)
	}
	message := next.Items[0]
	if message.Role != "user" || !strings.HasPrefix(message.Text, "# Chat\n") {
		t.Fatal(message)
	}
	requireText(t, message.Text, "# Conversation\n", "current draft 原文", "# Draft\n## draft revision 1", "\n# Goals\n", "## Message\ncontinue 原文", "## Base: ", "## Finish")
	if strings.Contains(message.Text, `"function_call"`) || strings.Contains(message.Text, "function_call_output") || strings.Contains(message.Text, store.DesignSteeredText) {
		t.Fatal("an earlier tool call, result or notice entered the packet", message.Text)
	}
	second = readDesignTurn(t, f, second)
	if second.Answer != "answer 2" || second.Error != "" {
		t.Fatal("first noncached input charged to turn budget", second)
	}
	checkDesignNoticeContext(t, f, second, steered, first)
}

func designOK(t *testing.T, err error) {
	if err != nil {
		t.Fatal(err)
	}
}

// A fallback response's window is that model's own saved capability, never a
// role entry's former window value.
func caseDesignerOtherModelWindow(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	f.write(".theora/config/theora.json", `{"roles":{"reviewer":{"provider":"codex","model":"reviewer","effort":"high"},"implementer":[{"provider":"codex","model":"other","effort":"high","context_tokens":9999}]},"models":{"shown":["codex:other"],"capabilities":{"codex:other":{"context_tokens":4321}}}}`)
	turn := queueDesign(t, f, 0, "other model")
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		r := response(toolCall("reply", map[string]any{"text": "other answer"}))
		r.Provider, r.Model = "codex", "other"
		return r, nil
	})
	f.tick()
	finishDesigner(t, f)
	row := readDesignTurn(t, f, turn)
	if row.Answer != "other answer" || row.AnsweredModel != "codex/other" || row.ContextWindow != 4321 {
		t.Fatal(row)
	}
}

// chatPacket builds the packet one queued turn would receive, using the same
// chat context the run path assembles. A turn without a model snapshot (a
// review) borrows the standard one so the packet can be inspected.
func chatPacket(t *testing.T, f *fixture, turn store.DesignTurn) string {
	if turn.Model == "" {
		turn.Model = `{"provider":"codex","model":"designer","effort":"high","context_tokens":166667}`
	}
	a := &attemptState{runID: 1}
	spec, err := f.e.designSpec(f.ctx, a, turn)
	designOK(t, err)
	return spec.Packet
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
	packet := chatPacket(t, f, current)
	for _, turn := range prior {
		requireText(t, packet, turn.Text, turn.Answer)
		if turn.Notice == "" || strings.Contains(packet, turn.Notice) {
			t.Fatal("notice in context", turn, packet)
		}
	}
}
