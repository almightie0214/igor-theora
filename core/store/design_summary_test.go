package store

import (
	"context"
	"fmt"
	"testing"
)

func TestDesignChatSummary(t *testing.T) {
	t.Run("draft existence", checkDesignSummaryDrafts)
	t.Run("bounded selects", checkDesignSummarySelects)
	t.Run("read failures", checkDesignSummaryErrors)
}

func checkDesignSummaryDrafts(t *testing.T) {
	s := newStore(t)
	chat, turn, _ := newDesignRun(t, s)
	other, _, _ := newDesignRun(t, s)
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
				newDesignRun(t, s)
			}
			statements := wrapWriterWait(t, s, path, nil, nil)
			*statements = 0
			chats, err := s.DesignChats(t.Context())
			designError(t, err, nil)
			if *statements != 1 || len(chats) != count {
				t.Fatalf("statements=%d chats=%d want=%d", *statements, len(chats), count)
			}
		})
	}
}

func checkDesignSummaryErrors(t *testing.T) {
	s := newStore(t)
	newDesignRun(t, s)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := s.DesignChats(ctx)
	designError(t, err, context.Canceled)
	_, err = s.db.Exec(`DROP TABLE design_drafts`)
	designError(t, err, nil)
	if _, err := s.DesignChats(t.Context()); err == nil {
		t.Fatal("summary read failure hidden")
	}
}

func newDesignRun(t *testing.T, s *Store) (int64, int64, int64) {
	ctx := t.Context()
	chat, err := s.AddDesignChat(ctx, designAt())
	designError(t, err, nil)
	turn, err := s.AcceptDesignTurn(ctx, chat, DesignTurnInput{Text: "design goal"}, designAt())
	designError(t, err, nil)
	run, err := s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "design", StartedAt: designAt()})
	designError(t, err, nil)
	designError(t, s.seedDesignRun(ctx, turn.ID, run), nil)
	return chat, turn.ID, run
}
