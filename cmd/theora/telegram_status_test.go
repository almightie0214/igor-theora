package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestTelegramStatusIncludesEngineAndRelease(t *testing.T) {
	t.Parallel()
	b, s, _ := newTelegramTest(t)
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	seedRun(t, s, "implement", 1)
	seedStatusRelease(t, s, releaseStatusCase{name: "fix", status: "succeeded", result: `{"pr":7,"url":"https://example.test/pull/7","fix_goal":"fix-7-1"}`})
	writeTestFile(t, filepath.Join(b.project, ".theora", "data", "run.state"), fmt.Sprintf(`{"parent":{"pid":%d},"auth_paused":{"provider":"claude","since":"2026-01-01T00:00:00Z"},"push_failed":{"count":2}}`, os.Getpid()))
	text, err := telegramStatus(context.Background(), s, b.project, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"엔진 running", "auth_paused", "push_failed", "T-3 implement r1", "PR #7 https://example.test/pull/7  fix goal fix-7-1"} {
		if !strings.Contains(text, part) {
			t.Fatal(part, text)
		}
	}
}

func TestTelegramDecisionLeavesTextStatusUnchanged(t *testing.T) {
	t.Parallel()
	_, s, _ := newTelegramTest(t)
	ref, _ := telegramAsked(t, s)
	id := seedRun(t, s, "maestro", 1)
	ctx := context.Background()
	if err := s.Answer(ctx, ref, "Proceed", "maestro"); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, "succeeded", "", `{"action":"answer","text":"Proceed"}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := maestroOutput(ctx, s, nil, &out); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 {
		t.Fatal(out.String())
	}
}

func TestTelegramStatusTrimsListsNotSummaries(t *testing.T) {
	t.Parallel()
	sections := []telegramSection{{title: "엔진 stopped"}, {title: "Running Tasks", items: []string{strings.Repeat("한", 3950), "짧은 항목"}}, {title: "받은편지함 2개"}, {title: "PR #7 merged"}}
	text := telegramStatusSections(sections)
	if !utf8.ValidString(text) || utf8.RuneCountInString(text) > 4000 || !strings.HasSuffix(text, "… 외 1개") {
		t.Fatal(text)
	}
	for _, part := range []string{"엔진 stopped", "짧은 항목", "받은편지함 2개", "PR #7 merged"} {
		if !strings.Contains(text, part) {
			t.Fatal(text)
		}
	}
}
