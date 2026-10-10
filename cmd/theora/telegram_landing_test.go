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

func TestTelegramLandingNotices(t *testing.T) {
	t.Parallel()
	t.Run("start", func(t *testing.T) {
		b, s, api := newTelegramTest(t)
		telegramBind(t, b, s)
		seedTask(t, s)
		if err := s.SetGoalPR(context.Background(), "g", 7); err != nil {
			t.Fatal(err)
		}
		id := seedRun(t, s, "land", 1)
		appendLandStep(t, s, id, "sync")
		if err := b.notify(context.Background(), s); err != nil || len(api.sends) != 0 {
			t.Fatal(err, api.sends)
		}
		appendLandStep(t, s, id, "gate")
		for i := 0; i < 2; i++ {
			if err := b.notify(context.Background(), s); err != nil {
				t.Fatal(err)
			}
		}
		if len(api.sends) != 1 {
			t.Fatal(api.sends)
		}
		text := api.sends[0]["text"].(string)
		for _, part := range []string{"🚀 착륙 시작 G-3 | goal PR #7", "goal/g → main", "콘솔 Goal 카드"} {
			if !strings.Contains(text, part) {
				t.Fatal(text)
			}
		}
		if yes, err := s.HasTelegramMessage(context.Background(), fmt.Sprintf("land-start:%d", id)); err != nil || !yes {
			t.Fatal(yes, err)
		}
	})
	for _, tc := range []struct {
		name, status, result, want string
		failure                    graph.Failure
	}{
		{"landed", "succeeded", `{"pr":7,"url":"https://example.test/pull/7","merged_commit":"0123456789abcdef"}`, "main에 착륙 (0123456789ab)", ""},
		{"sync", "succeeded", `{"added_task":"sync-1"}`, "Task g/sync-1 등록, 끝나면 다시 착륙", ""},
		{"fix", "succeeded", `{"added_task":"fix-1"}`, "Task g/fix-1 등록, 끝나면 다시 착륙", ""},
		{"limit", "succeeded", `{"fix_limit":true}`, "수정 한도(3) 도달 — 사람 확인 필요", ""},
		{"failure", "failed", `{}`, "착륙 실패 G-3 | goal PR #7 release_failed", "release_failed"},
		{"review_failure", "failed", `{}`, "budget_exhausted", graph.BudgetExhausted},
		{"interrupted", "interrupted", `{}`, "", graph.Interrupted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, s, api := newTelegramTest(t)
			telegramBind(t, b, s)
			seedTask(t, s)
			if err := s.SetGoalPR(context.Background(), "g", 7); err != nil {
				t.Fatal(err)
			}
			id := seedRun(t, s, "land", 1)
			if err := s.FinishRun(context.Background(), id, tc.status, tc.failure, tc.result, store.Usage{}, time.Now()); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 2; i++ {
				if err := b.notify(context.Background(), s); err != nil {
					t.Fatal(err)
				}
			}
			if tc.want == "" {
				if len(api.sends) != 0 {
					t.Fatal(api.sends)
				}
				return
			}
			if len(api.sends) != 1 || !strings.Contains(api.sends[0]["text"].(string), tc.want) {
				t.Fatal(api.sends)
			}
			if tc.name == "landed" && !strings.HasSuffix(api.sends[0]["text"].(string), "\nhttps://example.test/pull/7") {
				t.Fatal(api.sends)
			}
			if yes, err := s.HasTelegramMessage(context.Background(), fmt.Sprintf("land:%d", id)); err != nil || !yes {
				t.Fatal(yes, err)
			}
		})
	}
}
