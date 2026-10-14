package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestTelegramRetroSummary(t *testing.T) {
	t.Parallel()
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 14, 9, 0, 0, 0, time.UTC)
	card := retroNoticeCard{Title: strings.Repeat("제", 80), Problem: strings.Repeat("문", 300), Improvement: strings.Repeat("개", 300), Effect: strings.Repeat("효", 300)}
	var cards []retroNoticeCard
	for i := 0; i < 5; i++ {
		cards = append(cards, card)
	}
	id := telegramRetroRun(t, s, cards, "succeeded", at)
	empty := telegramRetroRun(t, s, nil, "succeeded", at)
	telegramRetroRun(t, s, cards, "failed", at)
	if err := b.notify(ctx, s); err != nil {
		t.Fatal(err)
	}
	if err := b.notify(ctx, s); err != nil {
		t.Fatal(err)
	}
	api.mu.Lock()
	defer api.mu.Unlock()
	if len(api.sends) != 6 {
		t.Fatal(api.sends)
	}
	checkTelegramRetroText(t, api.sends, card)
	for i := 1; i <= 5; i++ {
		ok, err := s.HasTelegramMessage(ctx, fmt.Sprintf("retro:R%d.%d", id, i))
		if err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	ok, err := s.HasTelegramMessage(ctx, fmt.Sprintf("retro:%d", empty))
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
}

func checkTelegramRetroText(t *testing.T, sends []consoleRow, card retroNoticeCard) {
	var noCards int
	for _, send := range sends {
		text := send["text"].(string)
		if strings.Contains(text, "제안 없음") {
			noCards++
			if !strings.Contains(text, "2026-10-07 09:00 ~ 2026-10-14 09:00") {
				t.Fatal(text)
			}
			continue
		}
		if utf8.RuneCountInString(text) > 1100 || strings.Contains(text, "…") || !strings.Contains(text, card.Title) || !strings.Contains(text, card.Problem) || !strings.Contains(text, card.Improvement) || !strings.HasSuffix(text, card.Effect) {
			t.Fatal(text)
		}
	}
	if noCards != 1 {
		t.Fatal(noCards)
	}
}

func telegramRetroRun(t *testing.T, s *store.Store, cards []retroNoticeCard, status string, at time.Time) int64 {
	ctx := context.Background()
	id, err := s.StartRun(ctx, store.Run{GoalID: store.RetroGoal, TaskID: store.RetroTask, Stage: "retro", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]any{"cards": cards, "metrics": store.Metrics{Since: at.Add(-7 * 24 * time.Hour), Until: at}})
	if err != nil {
		t.Fatal(err)
	}
	var failure graph.Failure
	if status == "failed" {
		failure = graph.InternalError
	}
	if err := s.FinishRun(ctx, id, status, failure, string(data), store.Usage{}, at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	return id
}
