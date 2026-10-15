package main

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

// Creation order A, B, C differs from dispatch order A, promoted C, queued B.
// Keep the injected time identical so execution identity, not a timestamp tie,
// decides which completed request supplies the chat measurement.
func TestConsoleDesignContextDispatch(t *testing.T) {
	_, s, _, h := writeConsole(t)
	ctx := context.Background()
	at := time.Date(2026, 10, 14, 12, 0, 0, 0, time.UTC)
	a, err := s.AcceptDesignTurn(ctx, 0, store.DesignTurnInput{Text: "A"}, at)
	if err != nil {
		t.Fatal(err)
	}
	finish := func(d store.DesignDelivery, model string, used int64) {
		run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.ClaimDesignQueue(ctx, d.ChatID, d.ID, d.EditVersion, run, at); err != nil {
			t.Fatal(err)
		}
		meta := store.DesignTurnMeta{AnsweredModel: model, ContextUsed: used, ContextWindow: 1000}
		if err := s.AnswerDesignTurn(ctx, d.ID, run, "answer", meta, at); err != nil {
			t.Fatal(err)
		}
		if err := s.FinishRun(ctx, run, "succeeded", "", "{}", store.Usage{}, at); err != nil {
			t.Fatal(err)
		}
	}
	b, err := s.AcceptDesignTurn(ctx, a.ChatID, store.DesignTurnInput{Text: "B", Mode: "queue", RequestID: "B"}, at)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.AcceptDesignTurn(ctx, a.ChatID, store.DesignTurnInput{Text: "C", Mode: "queue", RequestID: "C"}, at)
	if err != nil {
		t.Fatal(err)
	}
	finish(a, "codex/A", 10)
	c, err = s.PromoteDesignQueue(ctx, a.ChatID, c.ID, c.EditVersion, at)
	if err != nil {
		t.Fatal(err)
	}
	finish(c, "claude/C", 30)
	path := fmt.Sprintf("/api/design/%d", a.ChatID)
	if got := designRead(t, h, path)["chat"].(map[string]any); got["context_turn"] != float64(c.ID) {
		t.Fatal("promoted request not measured", got)
	}
	finish(b, "codex/B", 20)
	value := designRead(t, h, path)
	chat := value["chat"].(map[string]any)
	if chat["context_turn"] != float64(b.ID) || chat["context_model"] != "codex/B" || chat["context_used"] != float64(20) || chat["context_window"] != float64(1000) {
		t.Fatal("last completed queue request must own context", chat)
	}
	turns := value["turns"].([]any)
	if turns[1].(map[string]any)["previous_turn_id"] != float64(c.ID) {
		t.Fatal("fixture did not dispatch B after C", turns)
	}
}

func TestConsoleDesignContext(t *testing.T) {
	t.Parallel()
	_, s, _, h := writeConsole(t)
	ctx := context.Background()
	at := time.Date(2026, 10, 14, 12, 0, 0, 0, time.UTC)
	chat, first, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "첫 요청"}, at)
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/design/%d", chat)
	check := func(model string, turn, used, window int64) {
		value := designRead(t, h, path)
		row := value["chat"].(map[string]any)
		if row["context_model"] != model || row["context_turn"] != float64(turn) || row["context_used"] != float64(used) || row["context_window"] != float64(window) {
			t.Fatalf("context=%v; want %q turn %d used %d window %d", row, model, turn, used, window)
		}
		if turn > 0 {
			for _, item := range value["turns"].([]any) {
				target := item.(map[string]any)
				if target["id"] == float64(turn) && (target["answered_model"] != model || target["context_used"] != float64(used) || target["context_window"] != float64(window)) {
					t.Fatal("chat measurement does not match its turn", target)
				}
			}
		}
	}
	check("", 0, 0, 0)
	if err := s.AnswerDesignTurn(ctx, first, 0, "첫 답", store.DesignTurnMeta{AnsweredModel: "codex/first", ContextUsed: 100, ContextWindow: 200000}, at); err != nil {
		t.Fatal(err)
	}
	check("codex/first", first, 100, 200000)
	observedModel, observedTurn, observedUsed, observedWindow := "codex/first", first, int64(100), int64(200000)
	for _, tc := range []struct {
		name, state string
		meta        store.DesignTurnMeta
	}{
		{"failed measured", "failed", store.DesignTurnMeta{AnsweredModel: "xai/other", ContextUsed: 70, ContextWindow: 500000}},
		{"failed unmeasured", "failed", store.DesignTurnMeta{}},
		{"answered unmeasured", "answered", store.DesignTurnMeta{}},
		{"stopped measured unknown window", "stopped", store.DesignTurnMeta{AnsweredModel: "claude/unknown", ContextUsed: 30}},
		{"stopped unmeasured", "stopped", store.DesignTurnMeta{}},
		{"real zero", "answered", store.DesignTurnMeta{AnsweredModel: "codex/zero", ContextWindow: 1000}},
		{"missing model", "failed", store.DesignTurnMeta{AnsweredModel: "codex/", ContextUsed: 200}},
		{"missing provider", "failed", store.DesignTurnMeta{AnsweredModel: "/model", ContextUsed: 200}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, next, err := s.AddDesignTurn(ctx, chat, store.DesignTurnInput{Text: tc.name}, at)
			if err != nil {
				t.Fatal(err)
			}
			check(observedModel, observedTurn, observedUsed, observedWindow)
			switch tc.state {
			case "stopped":
				err = s.StopDesignTurn(ctx, chat, next, at)
				if err == nil {
					err = s.FinishStoppedDesignTurn(ctx, next, 0, tc.meta)
				}
			case "answered":
				err = s.AnswerDesignTurn(ctx, next, 0, "답", tc.meta, at)
			default:
				err = s.FailDesignTurn(ctx, next, 0, "실패", tc.meta)
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.meta.AnsweredModel != "" && tc.meta.AnsweredModel != "codex/" && tc.meta.AnsweredModel != "/model" {
				observedModel, observedTurn, observedUsed, observedWindow = tc.meta.AnsweredModel, next, tc.meta.ContextUsed, tc.meta.ContextWindow
			}
			check(observedModel, observedTurn, observedUsed, observedWindow)
			rows := designRead(t, h, path)["turns"].([]any)
			latest := rows[len(rows)-1].(map[string]any)
			if latest["id"] != float64(next) || latest["answered_model"] != tc.meta.AnsweredModel || latest["context_used"] != float64(tc.meta.ContextUsed) || latest["context_window"] != float64(tc.meta.ContextWindow) {
				t.Fatal("latest turn must retain only its own measurement", latest)
			}
		})
	}
}
