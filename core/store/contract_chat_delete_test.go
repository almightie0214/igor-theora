package store

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestChatDelete(t *testing.T) {
	for _, state := range []string{"Unfinished", "InterruptedUnfinished", "Stopped", "Answered", "Waiting"} {
		t.Run(state, func(t *testing.T) {
			s := newStore(t)
			ctx, at := context.Background(), designAt()
			chat, turn := chatWithRows(t, s, "delete me", at)
			other, _ := chatWithRows(t, s, "keep me", at.Add(-time.Hour))
			otherBefore, otherTurns := readDesignChat(t, s, other)
			otherDrafts, err := s.DesignDrafts(ctx, other)
			designError(t, err, nil)
			var run int64
			if state == "Waiting" {
				_, _, err = s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "waiting", Mode: "queue", RequestID: "queued"}, at)
				designError(t, err, nil)
				checkChatRows(t, s, chat, 1, 2, 1)
			} else {
				run = chatRun(t, s, turn, at)
				designError(t, s.AppendEvent(ctx, run, "note", `{"kind":"evidence"}`, at), nil)
				switch state {
				case "InterruptedUnfinished":
					designError(t, s.FinishRun(ctx, run, "interrupted", graph.Interrupted, "", Usage{}, at), nil)
				case "Stopped":
					designError(t, s.StopDesignTurn(ctx, chat, turn, at), nil)
				case "Answered":
					designError(t, s.AnswerDesignTurn(ctx, turn, run, "answer", DesignTurnMeta{}, at), nil)
				}
				checkDesignChatRunning(t, s, chat)
				if state == "Unfinished" || state == "InterruptedUnfinished" {
					designError(t, s.FailDesignTurn(ctx, turn, run, "설계자가 답하지 못했습니다 (no_submit).", DesignTurnMeta{}), nil)
				}
				if state != "InterruptedUnfinished" {
					designError(t, s.FinishRun(ctx, run, "interrupted", graph.Interrupted, "", Usage{}, at), nil)
				}
			}
			checkChatRunningFlag(t, s, chat, false)
			checkDesignChatDeleted(t, s, chat, turn)
			otherAfter, now := readDesignChat(t, s, other)
			drafts, err := s.DesignDrafts(ctx, other)
			designError(t, err, nil)
			if !reflect.DeepEqual(otherBefore, otherAfter) || !reflect.DeepEqual(otherTurns, now) || !reflect.DeepEqual(otherDrafts, drafts) {
				t.Fatalf("delete changed another chat: %+v, %+v, %+v", otherAfter, now, drafts)
			}
			checkChatRows(t, s, other, 1, 1, 1)
		})
	}
}

func chatWithRows(t *testing.T, s *Store, text string, at time.Time) (int64, int64) {
	ctx := context.Background()
	files := []DesignAttachment{{Name: "notes.md", Mime: "text/plain", Data: []byte(text)}}
	chat, turn, err := s.AddDesignTurn(ctx, 0, DesignTurnInput{Text: text, Attachments: files}, at)
	designError(t, err, nil)
	_, err = s.PutDesignDraft(ctx, chat, "draft", []byte(`{"title":"draft"}`), at)
	designError(t, err, nil)
	return chat, turn
}

func chatRun(t *testing.T, s *Store, turn int64, at time.Time) int64 {
	run, err := s.StartRun(context.Background(), Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "design", StartedAt: at})
	designError(t, err, nil)
	designError(t, s.SetDesignTurnRun(context.Background(), turn, run), nil)
	return run
}

func checkChatRunningFlag(t *testing.T, s *Store, chat int64, want bool) {
	c, _ := readDesignChat(t, s, chat)
	if c.Running != want {
		t.Fatalf("detail Running = %v, want %v", c.Running, want)
	}
	chats, err := s.DesignChats(context.Background())
	designError(t, err, nil)
	for _, c := range chats {
		if c.ID == chat {
			if c.Running != want {
				t.Fatalf("list Running = %v, want %v", c.Running, want)
			}
			return
		}
	}
	t.Fatalf("chat %d absent from list", chat)
}

func checkDesignChatRunning(t *testing.T, s *Store, chat int64) {
	before, turns := readDesignChat(t, s, chat)
	drafts, err := s.DesignDrafts(context.Background(), chat)
	designError(t, err, nil)
	checkChatRunningFlag(t, s, chat, true)
	designError(t, s.DeleteDesignChat(context.Background(), chat), ErrDesignChatRunning)
	after, now := readDesignChat(t, s, chat)
	afterDrafts, err := s.DesignDrafts(context.Background(), chat)
	designError(t, err, nil)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turns, now) || !reflect.DeepEqual(drafts, afterDrafts) {
		t.Fatalf("refused delete changed rows: %+v -> %+v, %+v -> %+v", before, after, turns, now)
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
		"attachments": {"SELECT count(*) FROM design_attachments WHERE turn_id IN (SELECT id FROM design_turns WHERE chat_id=?)", attachments},
	} {
		var got int
		designError(t, s.db.QueryRow(tc.query, chat).Scan(&got), nil)
		if got != tc.want {
			t.Fatalf("%s rows = %d, want %d", name, got, tc.want)
		}
	}
}

func checkDesignChatDeleted(t *testing.T, s *Store, chat, turn int64) {
	ctx := context.Background()
	counts := map[string]int{"goals": 0, "runs": 0, "events": 0}
	for table := range counts {
		var n int
		designError(t, s.db.QueryRow("SELECT count(*) FROM "+table).Scan(&n), nil)
		counts[table] = n
	}
	designError(t, s.DeleteDesignChat(ctx, chat), nil)
	checkChatRows(t, s, chat, 0, 0, 0)
	var files int
	designError(t, s.db.QueryRow("SELECT count(*) FROM design_attachments WHERE turn_id=?", turn).Scan(&files), nil)
	if files != 0 {
		t.Fatalf("deleted turn still has %d attachments", files)
	}
	for table, want := range counts {
		var got int
		designError(t, s.db.QueryRow("SELECT count(*) FROM "+table).Scan(&got), nil)
		if got != want {
			t.Fatalf("%s rows = %d, want %d", table, got, want)
		}
	}
	if _, _, err := s.DesignChat(ctx, chat); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("deleted chat is still readable: %v", err)
	}
}
