package store

import (
	"context"
	"fmt"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestDesignChatSummary(t *testing.T) {
	for _, tc := range []struct {
		name string
		asks int64
	}{
		{"pending", 1}, {"allow", 0}, {"deny", 0}, {"closed", 0},
		{"succeeded", 0}, {"interrupted", 0}, {"failed", 0},
		{"answered", 0}, {"turn error", 0}, {"review", 0},
		{"shared run", 1}, {"completed predecessor", 1}, {"multiple asks", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			chat, turn, run := newAssistantAsk(t, s)
			other, _, _ := newAssistantAsk(t, s)
			setDesignSummaryState(t, s, chat, turn, run, tc.name)
			chats, err := s.DesignChats(t.Context())
			designError(t, err, nil)
			want := map[int64]int64{chat: tc.asks, other: 1}
			if len(chats) != len(want) {
				t.Fatal(chats)
			}
			for _, c := range chats {
				if c.Asks != want[c.ID] || c.HasDraft {
					t.Fatalf("summary=%+v want asks=%d, no draft", c, want[c.ID])
				}
			}
			active, err := s.AssistantRunActive(t.Context(), run)
			designError(t, err, nil)
			if active != (tc.asks > 0 || tc.name == "allow" || tc.name == "deny" || tc.name == "closed") {
				t.Fatalf("active=%t for %s", active, tc.name)
			}
		})
	}
	t.Run("draft existence", checkDesignSummaryDrafts)
	t.Run("bounded selects", checkDesignSummarySelects)
	t.Run("read failures", checkDesignSummaryErrors)
}

func setDesignSummaryState(t *testing.T, s *Store, chat, turn, run int64, state string) {
	t.Helper()
	ctx, at := t.Context(), designAt()
	switch state {
	case "allow", "deny", "closed":
		by := "human"
		if state == "closed" {
			by = "engine"
		}
		_, err := s.DecideAssistantAsk(ctx, run, 1, state, by, at)
		designError(t, err, nil)
	case "succeeded", "interrupted", "failed":
		failure := map[string]graph.Failure{"interrupted": graph.Interrupted, "failed": graph.NoSubmit}[state]
		designError(t, s.FinishRun(ctx, run, state, failure, "", at), nil)
	case "answered":
		designError(t, s.AnswerDesignTurn(ctx, turn, run, "done", DesignTurnMeta{}, at), nil)
	case "turn error":
		designError(t, s.FailDesignTurn(ctx, turn, run, "failed", DesignTurnMeta{}), nil)
	case "review":
		_, err := s.db.Exec(`UPDATE runs SET stage='design_review' WHERE id=?`, run)
		designError(t, err, nil)
	case "shared run", "completed predecessor":
		if state == "completed predecessor" {
			designError(t, s.AnswerDesignTurn(ctx, turn, run, "prior answer", DesignTurnMeta{}, at), nil)
		}
		_, err := s.db.Exec(`INSERT INTO design_turns(chat_id,text,created_at,run_id,delivery) VALUES(?,'next',?,?,'running')`, chat, timestamp(at), run)
		designError(t, err, nil)
	case "multiple asks":
		designError(t, s.AppendEvent(ctx, run, "note", `{"assistant_ask":{"seq":2,"kind":"write"}}`, at), nil)
	}
}

func checkDesignSummaryDrafts(t *testing.T) {
	s := newStore(t)
	chat, turn, _ := newAssistantAsk(t, s)
	other, _, _ := newAssistantAsk(t, s)
	_, _, err := s.SaveDesignTurnDraft(t.Context(), chat, turn, "", []byte(`{"id":"draft","title":"Draft"}`), designAt())
	designError(t, err, nil)
	// The current draft snapshot is not the existence authority in either direction.
	_, err = s.db.Exec(`UPDATE design_chats SET draft=CASE id WHEN ? THEN '' ELSE '{"id":"stale"}' END`, chat)
	designError(t, err, nil)
	chats, err := s.DesignChats(t.Context())
	designError(t, err, nil)
	if len(chats) != 2 {
		t.Fatal(chats)
	}
	for _, c := range chats {
		if c.HasDraft != (c.ID == chat) || c.ID != chat && c.ID != other {
			t.Fatal(c)
		}
	}
}

func checkDesignSummarySelects(t *testing.T) {
	for _, count := range []int{0, 1, 12} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			s, path := newExecutionStore(t)
			for range count {
				newAssistantAsk(t, s)
			}
			statements := wrapWriterWait(t, s, path, nil, nil)
			*statements = 0
			chats, err := s.DesignChats(t.Context())
			designError(t, err, nil)
			if *statements != 1 || len(chats) != count {
				t.Fatalf("statements=%d chats=%d want=%d", *statements, len(chats), count)
			}
			for _, c := range chats {
				if c.Asks != 1 {
					t.Fatal(c)
				}
			}
		})
	}
}

func checkDesignSummaryErrors(t *testing.T) {
	s := newStore(t)
	newAssistantAsk(t, s)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := s.DesignChats(ctx)
	designError(t, err, context.Canceled)
	_, err = s.db.Exec(`DROP TABLE events`)
	designError(t, err, nil)
	if _, err := s.DesignChats(t.Context()); err == nil {
		t.Fatal("summary read failure hidden")
	}
}
