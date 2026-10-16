package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestTelegramWaitsForMaestroHandover(t *testing.T) {
	t.Parallel()
	t.Run("needs_input without maestro", telegramWaitsNeedsInput)
	t.Run("needs_input answer", telegramWaitsAnswer)
	t.Run("needs_input escalate", telegramWaitsEscalate)
	t.Run("blocked without maestro", telegramWaitsBlocked)
	t.Run("blocked retry", telegramWaitsRetry)
	t.Run("blocked escalate", telegramWaitsBlockedEscalate)
	t.Run("new blocking run waits again", telegramWaitsNewBlock)
}

func telegramWaitsNeedsInput(t *testing.T) {
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	telegramAsked(t, s)
	if err := b.notify(context.Background(), s); err != nil || telegramSent(api, "❓") || telegramSent(api, "⛔") {
		t.Fatal(err, api.sends)
	}
}

func telegramWaitsAnswer(t *testing.T) {
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	ref, _ := telegramAsked(t, s)
	ctx := context.Background()
	id := seedRun(t, s, "maestro", 1)
	if err := s.Answer(ctx, ref, "설계대로 진행\n결정 상세", "maestro"); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, "succeeded", "", `{"action":"answer","text":"설계대로 진행\n결정 상세"}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := b.notify(ctx, s); err != nil {
		t.Fatal(err)
	}
	if telegramSent(api, "❓") || telegramSent(api, "⛔") || len(api.sends) != 1 || !strings.Contains(api.sends[0]["text"].(string), "🧭 Maestro 결정") {
		t.Fatal(api.sends)
	}
	yes, err := s.HasTelegramMessage(ctx, fmt.Sprintf("decision:g/t:%d", id))
	if err != nil || !yes {
		t.Fatal(yes, err)
	}
}

func telegramWaitsEscalate(t *testing.T) {
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	ref, id := telegramAsked(t, s)
	ctx := context.Background()
	if err := b.notify(ctx, s); err != nil || len(api.sends) != 0 {
		t.Fatal(err, api.sends)
	}
	telegramEscalate(t, s)
	if err := b.notify(ctx, s); err != nil {
		t.Fatal(err)
	}
	question := telegramQuestionID(api)
	if question == 0 || !strings.Contains(api.sends[question-1]["text"].(string), "어느 쪽?") || api.sends[question-1]["reply_markup"] == nil {
		t.Fatal(api.sends)
	}
	m := &telegramMessage{Chat: telegramChat{ID: 42}, Text: "A로 진행", Reply: &struct {
		ID int64 `json:"message_id"`
	}{question}}
	b.accept(ctx, s, b.session, telegramUpdate{Message: m})
	task, err := s.Task(ctx, ref)
	if err != nil || task.Status != graph.ReadyStatus {
		t.Fatal(task, err)
	}
	events, err := s.Events(ctx, id)
	if err != nil || len(events) != 1 || !strings.Contains(events[0].Payload, `"by":"human"`) || !strings.Contains(events[0].Payload, "A로 진행") {
		t.Fatal(events, err)
	}
}

func telegramWaitsBlocked(t *testing.T) {
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	telegramGateBlocked(t, s)
	if err := b.notify(context.Background(), s); err != nil || telegramSent(api, "⛔") || telegramSent(api, "❓") {
		t.Fatal(err, api.sends)
	}
}

func telegramWaitsRetry(t *testing.T) {
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	ref, _ := telegramGateBlocked(t, s)
	ctx := context.Background()
	id := seedRun(t, s, "maestro", 1)
	if err := s.FinishRun(ctx, id, "succeeded", "", `{"action":"retry"}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := b.notify(ctx, s); err != nil || telegramSent(api, "⛔") || telegramSent(api, "❓") {
		t.Fatal(err, api.sends)
	}
	if err := s.Retry(ctx, ref, "maestro"); err != nil {
		t.Fatal(err)
	}
	if err := b.notify(ctx, s); err != nil || len(api.sends) != 0 {
		t.Fatal(err, api.sends)
	}
	yes, err := s.HasTelegramMessage(ctx, fmt.Sprintf("decision:g/t:%d", id))
	if err != nil || yes {
		t.Fatal(yes, err)
	}
}

func telegramWaitsBlockedEscalate(t *testing.T) {
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	telegramGateBlocked(t, s)
	telegramEscalate(t, s)
	if err := b.notify(context.Background(), s); err != nil || !telegramSent(api, "⛔ T-4 | task") {
		t.Fatal(err, api.sends)
	}
}

func telegramWaitsNewBlock(t *testing.T) {
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	telegramGateBlocked(t, s)
	telegramEscalate(t, s)
	ctx := context.Background()
	id := seedRun(t, s, "implement", 2)
	if err := s.FinishRun(ctx, id, "failed", graph.ReviewRejected, `{}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := b.notify(ctx, s); err != nil || telegramSent(api, "⛔") {
		t.Fatal(err, api.sends)
	}
}

func TestTelegramSendsOnMaestroLimit(t *testing.T) {
	t.Parallel()
	t.Run("note on blocking run", func(t *testing.T) {
		b, s, api := newTelegramTest(t)
		telegramBind(t, b, s)
		_, id := telegramAsked(t, s)
		ctx := context.Background()
		if err := s.AppendEvent(ctx, id, "note", `{"maestro":"limit reached"}`, time.Now()); err != nil {
			t.Fatal(err)
		}
		if err := b.notify(ctx, s); err != nil || !telegramQuestion(api, "❓ T-4 | task") {
			t.Fatal(err, api.sends)
		}
	})
	t.Run("merged gate note on outer merge", func(t *testing.T) {
		b, s, api := newTelegramTest(t)
		telegramBind(t, b, s)
		telegramMergedGate(t, s, "merge")
		if err := b.notify(context.Background(), s); err != nil || !telegramSent(api, "⛔ T-4 | task") {
			t.Fatal(err, api.sends)
		}
	})
	t.Run("merged gate note on inner gate", func(t *testing.T) {
		b, s, api := newTelegramTest(t)
		telegramBind(t, b, s)
		telegramMergedGate(t, s, "gate")
		// A limit on any Task run at or after the blocking run hands over,
		// including the nested gate after its outer merge.
		if err := b.notify(context.Background(), s); err != nil || !telegramSent(api, "⛔ T-4 | task") || telegramSent(api, "❓") {
			t.Fatal(err, api.sends)
		}
	})
}

func telegramMergedGate(t *testing.T, s *store.Store, noted string) {
	telegramGateBlocked(t, s)
	ctx := context.Background()
	mergeID := seedRun(t, s, "merge", 1)
	gateID := seedRun(t, s, "gate", 1)
	if err := s.FinishRun(ctx, gateID, "failed", graph.MergedGateFailed, `{}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	notedID := mergeID
	if noted == "gate" {
		notedID = gateID
	}
	if err := s.AppendEvent(ctx, notedID, "note", `{"maestro":"limit reached"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func telegramSent(api *telegramFixture, prefix string) bool {
	for _, send := range api.sends {
		text, _ := send["text"].(string)
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}

func telegramQuestion(api *telegramFixture, prefix string) bool {
	for _, send := range api.sends {
		text, _ := send["text"].(string)
		if strings.HasPrefix(text, prefix) && send["reply_markup"] != nil {
			return true
		}
	}
	return false
}

func telegramQuestionID(api *telegramFixture) int64 {
	for i, send := range api.sends {
		text, _ := send["text"].(string)
		if strings.HasPrefix(text, "❓") {
			return int64(i + 1)
		}
	}
	return 0
}
