package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"
)

func TestChatDelete(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	files := []DesignAttachment{{Name: "notes.md", Mime: "text/plain", Data: []byte("kept until the chat goes")}}
	chat, turn, err := s.AddDesignTurn(ctx, 0, DesignTurnInput{Text: "delete me", Attachments: files}, at)
	designError(t, err, nil)
	_, err = s.PutDesignDraft(ctx, chat, "draft", []byte(`{"title":"draft"}`), at)
	designError(t, err, nil)
	other, otherTurn := newDesignChat(t, s, "keep me", at.Add(-time.Hour))
	designError(t, s.AnswerDesignTurn(ctx, otherTurn, 17, "answer", DesignTurnMeta{}, at), nil)
	run := chatRun(t, s, turn, at)
	designError(t, s.AppendEvent(ctx, run, "note", `{"kind":"evidence"}`, at), nil)
	checkDesignChatRunning(t, s, chat)
	checkDesignChatDeleted(t, s, chat, other, otherTurn)
}

// chatRun links a run to the chat's turn, which is the unfinished turn a delete
// must refuse because its outcome is still owed to the run.
func chatRun(t *testing.T, s *Store, turn int64, at time.Time) int64 {
	run, err := s.StartRun(context.Background(), Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "design", StartedAt: at})
	designError(t, err, nil)
	designError(t, s.SetDesignTurnRun(context.Background(), turn, run), nil)
	return run
}

func checkDesignChatRunning(t *testing.T, s *Store, chat int64) {
	before, turns := readDesignChat(t, s, chat)
	designError(t, s.DeleteDesignChat(context.Background(), chat), ErrDesignChatRunning)
	after, now := readDesignChat(t, s, chat)
	if len(turns) != len(now) || before.Revision != after.Revision || before.ID != after.ID {
		t.Fatalf("refused delete changed the chat: %+v -> %+v, %d -> %d turns", before, after, len(turns), len(now))
	}
	checkChatRows(t, s, chat, 1, 1, 1)
}

func checkChatRows(t *testing.T, s *Store, chat int64, chats, turns, attachments int) {
	for name, tc := range map[string]struct {
		query string
		want  int
	}{
		"chats":       {"SELECT count(*) FROM design_chats WHERE id=?", chats},
		"turns":       {"SELECT count(*) FROM design_turns WHERE chat_id=?", turns},
		"drafts":      {"SELECT count(*) FROM design_drafts WHERE chat_id=?", chats},
		"attachments": {"SELECT count(*) FROM design_attachments", attachments},
	} {
		var got int
		designError(t, s.db.QueryRow(tc.query, chat).Scan(&got), nil)
		if got != tc.want {
			t.Fatalf("%s rows = %d, want %d", name, got, tc.want)
		}
	}
}

func checkDesignChatDeleted(t *testing.T, s *Store, chat, other, otherTurn int64) {
	ctx := context.Background()
	// A turn whose run already published its answer no longer blocks the delete.
	_, turns := readDesignChat(t, s, chat)
	designError(t, s.FailDesignTurn(ctx, turns[0].ID, turns[0].RunID, "설계자가 답하지 못했습니다 (no_submit).", DesignTurnMeta{}), nil)
	designError(t, s.DeleteDesignChat(ctx, chat), nil)
	checkChatRows(t, s, chat, 0, 0, 0)
	// Goals, runs and events stay as execution evidence.
	for name, tc := range map[string]struct {
		query string
		arg   any
		want  int
	}{
		"goals":  {"SELECT count(*) FROM goals WHERE id=?", DesignGoal, 1},
		"runs":   {"SELECT count(*) FROM runs WHERE stage='design'", 0, 1},
		"events": {"SELECT count(*) FROM events", 0, 1},
	} {
		var got int
		designError(t, s.db.QueryRow(tc.query, tc.arg).Scan(&got), nil)
		if got != tc.want {
			t.Fatalf("%s rows = %d, want %d", name, got, tc.want)
		}
	}
	if _, _, err := s.DesignChat(ctx, chat); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("deleted chat is still readable: %v", err)
	}
	if _, now := readDesignChat(t, s, other); len(now) != 1 || now[0].ID != otherTurn {
		t.Fatalf("delete touched another chat: %+v", now)
	}
}
