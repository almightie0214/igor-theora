package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

func TestTelegramMainMergeIssueCloseFailed(t *testing.T) {
	t.Parallel()
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	seedTask(t, s)
	id := seedRun(t, s, "land", 1)
	if err := s.FinishRun(context.Background(), id, "succeeded", "", `{"merged_commit":"0123456789abcdef","issue_close_failed":9}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := b.notify(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	}
	if len(api.sends) != 1 {
		t.Fatal(api.sends)
	}
	text := api.sends[0]["text"].(string)
	if !strings.Contains(text, "main에 착륙 (0123456789ab)") || !strings.Contains(text, "main 병합됨, issue #9을 닫지 못함 — 직접 닫아 주세요") || strings.Contains(text, "PR #") {
		t.Fatal(text)
	}
}

func TestConsoleGoalCardWithoutPR(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedLandingGoal(t, s, "g", false)
	// Historical PR fields and events must not leak into the current Goal card.
	if err := s.SetGoalPR(context.Background(), "g", 7); err != nil {
		t.Fatal(err)
	}
	id := seedRun(t, s, "land", 1)
	appendLandingPRQuery(t, s, id, 0, `[{"number":7,"url":"https://example.test/pull/7"}]`)
	if err := s.MarkGoalLanded(context.Background(), "g", "main-head", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(context.Background(), id, "succeeded", "", `{"pr":7,"url":"https://example.test/pull/7","merged_commit":"main-head","issue_close_failed":6}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	d, err := consoleSnapshot(context.Background(), s, dir)
	if err != nil {
		t.Fatal(err)
	}
	g := d.Goals[0]
	row := g["landing"].(consoleRow)
	if g["status"] != "landed" || g["pr"] != nil || g["pr_url"] != nil || row["pr"] != nil || row["url"] != nil || g["issue"] != 6 {
		t.Fatal(g)
	}
	if text := row["text"].(string); !strings.Contains(text, "main 병합됨, issue #6을 닫지 못함 — 직접 닫아 주세요") {
		t.Fatal(text)
	}
	views := mustConsoleAsset(t, "views.js")
	if strings.Contains(views, "['pr','issue']") || !strings.Contains(views, "['issue']") || !strings.Contains(views, "g.status==='landed'?(r.state==='landed'?r.text:'착륙 완료')") {
		t.Fatal("Goal card must render issue-only links and the landed result message")
	}
}
