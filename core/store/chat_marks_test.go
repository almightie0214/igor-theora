package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestChatMarks(t *testing.T) {
	t.Run("shared records", checkChatMarkRecords)
	t.Run("topic and forward creation", checkChatMarkCreation)
	t.Run("handover creation", checkChatMarkHandover)
}

func checkChatMarkRecords(t *testing.T) {
	ctx, at := context.Background(), designAt()
	path := filepath.Join(t.TempDir(), "marks.sqlite3")
	old, err := sql.Open("sqlite", writerDSN(path))
	designError(t, err, nil)
	defer old.Close()
	_, err = old.Exec(`CREATE TABLE telegram_messages (key TEXT PRIMARY KEY, chat_id INTEGER NOT NULL, message_id INTEGER NOT NULL, goal_id TEXT, task_id TEXT, sent_at TEXT NOT NULL)`)
	designError(t, err, nil)
	keys := [][3]string{
		{"newchat:1:2", "newchat:3:4", "newchat:5:6"},
		{"forward:src:1:2:dst", "forward:src:3:4:dst", "forward:src:5:6:dst"},
		{"handover:g/t:1", "handover:g/t:2", "handover:g/t:3"},
		{"handover-chat:1", "handover-chat:2", "handover-chat:3"},
		{"handover-told:1", "handover-told:2", "handover-told:3"},
	}
	for _, row := range keys {
		_, err = old.Exec(`INSERT INTO telegram_messages VALUES(?,0,0,'g','t',?)`, row[0], timestamp(at))
		designError(t, err, nil)
	}
	s, err := Open(path)
	designError(t, err, nil)
	ref := graph.TaskRef{GoalID: "g", ID: "t"}
	for _, row := range keys {
		checkChatMarkRoundTrip(t, s, old, row, ref, at)
	}
	checkChatMarkExcluded(t, s, old, at)
	designError(t, s.Close(), nil)
	s, err = Open(path)
	designError(t, err, nil)
	defer s.Close()
	for _, row := range keys {
		for _, key := range row {
			found, err := s.HasChatMark(ctx, key)
			if err != nil || !found {
				t.Fatal("record lost on open", key, found, err)
			}
		}
	}
}

func checkChatMarkRoundTrip(t *testing.T, s *Store, old *sql.DB, row [3]string, ref graph.TaskRef, at time.Time) {
	ctx := context.Background()
	_, err := old.Exec(`INSERT INTO telegram_messages VALUES(?,0,0,'g','t',?)`, row[1], timestamp(at))
	designError(t, err, nil)
	for _, key := range row[:2] {
		found, err := s.HasChatMark(ctx, key)
		if err != nil || !found {
			t.Fatal("old record missing", key, found, err)
		}
	}
	designError(t, s.SaveChatMark(ctx, row[2], ref, at), nil)
	designError(t, s.SaveChatMark(ctx, row[2], graph.TaskRef{GoalID: "other", ID: "other"}, at.Add(time.Hour)), nil)
	var chat, message int64
	var goal, task, sent string
	err = old.QueryRow(`SELECT chat_id,message_id,goal_id,task_id,sent_at FROM telegram_messages WHERE key=?`, row[2]).Scan(&chat, &message, &goal, &task, &sent)
	if err != nil || chat != 0 || message != 0 || goal != ref.GoalID || task != ref.ID || sent != timestamp(at) {
		t.Fatal("new record missing from old reader", row[2], chat, message, goal, task, sent, err)
	}
}

func checkChatMarkExcluded(t *testing.T, s *Store, old *sql.DB, at time.Time) {
	for _, row := range []struct {
		key           string
		chat, message int64
	}{
		{"newchat:0:2", 0, 0}, {"newchat:1:abc", 0, 0},
		{"forward:src:1:2", 0, 0}, {"handover:g/:1", 0, 0},
		{"handover-chat:0", 0, 0}, {"handover-told:-1", 0, 0},
		{"assistant-out:4", 0, 0}, {`newchat:1\:2`, 0, 0}, {"handover-chat:42", 42, 0},
		{"handover-told:42", 0, 42},
	} {
		_, err := old.Exec(`INSERT INTO telegram_messages VALUES(?,?,?,'g','t',?)`, row.key, row.chat, row.message, timestamp(at))
		designError(t, err, nil)
		found, err := s.HasChatMark(context.Background(), row.key)
		if err != nil || found {
			t.Fatal("non-mark exposed", row.key, found, err)
		}
	}
}

type chatMarkResult struct {
	chat, turn int64
	err        error
}

func checkChatMarkCreation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "creation.sqlite3")
	a, err := Open(path)
	designError(t, err, nil)
	defer a.Close()
	b, err := Open(path)
	designError(t, err, nil)
	defer b.Close()
	ctx, at := context.Background(), designAt()
	for _, topic := range []bool{true, false} {
		input := DesignTurnInput{Text: "first", ScopeMode: "sandbox"}
		key := "forward:source:1:2:target"
		create := func(s *Store, in DesignTurnInput) (int64, int64, error) {
			if topic {
				return s.AddTopicChat(ctx, 21, 22, false, in, at)
			}
			return s.AddForwardChat(ctx, key, in, at, true)
		}
		if topic {
			key = "newchat:21:22"
		}
		first := checkChatMarkRace(t, a, b, input, key, create)
		changed := input
		changed.Text = "later"
		chat, turn, err := create(b, changed)
		if err != nil || chat != first.chat || turn != first.turn {
			t.Fatal("existing input did not win", key, chat, turn, err)
		}
		rows, err := a.DesignDeliveries(ctx, chat)
		if err != nil || len(rows) != 1 || rows[0].Text != "first" {
			t.Fatal("existing input changed", rows, err)
		}
		designError(t, a.DeleteDesignChat(ctx, chat), nil)
		_, _, err = create(b, changed)
		if !errors.Is(err, ErrForwardDeleted) {
			t.Fatal("deleted chat recreated", key, err)
		}
		found, err := b.HasChatMark(ctx, key)
		if err != nil || !found {
			t.Fatal("deletion lost mark", key, found, err)
		}
		if !topic {
			checkChatMarkInputBeforeMark(t, a, b, key, input, changed)
		}
	}
	checkChatMarkRollback(t, a, b)
}

func checkChatMarkRace(t *testing.T, a, b *Store, input DesignTurnInput, key string, create func(*Store, DesignTurnInput) (int64, int64, error)) chatMarkResult {
	results := make(chan chatMarkResult, 2)
	start := make(chan struct{})
	for _, s := range []*Store{a, b} {
		go func(s *Store) {
			<-start
			chat, turn, err := create(s, input)
			results <- chatMarkResult{chat, turn, err}
		}(s)
	}
	close(start)
	first, second := <-results, <-results
	if first.err != nil || second.err != nil || first.chat == 0 || first.turn == 0 || first.chat != second.chat || first.turn != second.turn {
		t.Fatal("creation did not return one result", key, first, second)
	}
	return first
}

func checkChatMarkInputBeforeMark(t *testing.T, a, b *Store, key string, input, changed DesignTurnInput) {
	ctx, at := context.Background(), designAt()
	newChat, newTurn, err := a.AddForwardChat(ctx, key, changed, at, false)
	if err != nil || newChat == 0 || newTurn == 0 {
		t.Fatal("explicit resend failed", newChat, newTurn, err)
	}
	chat, turn, err := b.AddForwardChat(ctx, key, input, at, true)
	if err != nil || chat != newChat || turn != newTurn {
		t.Fatal("existing input did not precede mark", chat, turn, err)
	}
	designError(t, a.DeleteDesignChat(ctx, newChat), nil)
}

func checkChatMarkRollback(t *testing.T, a, b *Store) {
	ctx, at := context.Background(), designAt()
	_, err := a.db.Exec(`CREATE TRIGGER reject_mark_turn BEFORE INSERT ON design_turns BEGIN SELECT RAISE(ABORT,'turn write failed'); END`)
	designError(t, err, nil)
	key := "forward:source:10:20:target"
	input := DesignTurnInput{Text: "will fail", ScopeMode: "sandbox"}
	if _, _, err := a.AddForwardChat(ctx, key, input, at, true); err == nil {
		t.Fatal("turn failure ignored")
	}
	found, err := b.HasChatMark(ctx, key)
	if err != nil || found {
		t.Fatal("failed creation left a mark", found, err)
	}
	chats, err := b.DesignChats(ctx)
	if err != nil || len(chats) != 0 {
		t.Fatal("failed creation left a chat", chats, err)
	}
	_, err = a.db.Exec(`DROP TRIGGER reject_mark_turn`)
	designError(t, err, nil)
	chat, turn, err := b.AddForwardChat(ctx, key, input, at, true)
	if err != nil || chat == 0 || turn == 0 {
		t.Fatal("retry after rollback failed", chat, turn, err)
	}
}

func checkChatMarkHandover(t *testing.T) {
	path := filepath.Join(t.TempDir(), "handover.sqlite3")
	a, err := Open(path)
	designError(t, err, nil)
	defer a.Close()
	b, err := Open(path)
	designError(t, err, nil)
	defer b.Close()
	ctx, at := context.Background(), designAt()
	ref, _ := askedTask(t, a)
	run := endedMaestro(t, a, ref, "succeeded", "", `{"action":"escalate","to":"human","reason":"question"}`)
	key := fmt.Sprintf("handover:%s/%s:%d", ref.GoalID, ref.ID, run)
	file := DesignAttachment{Name: "handover.md", Mime: "text/plain", Data: []byte("reason")}
	start := make(chan struct{})
	results := make(chan chatMarkResult, 2)
	for _, s := range []*Store{a, b} {
		go func(s *Store) {
			<-start
			chat, err := s.AddHandoverChat(ctx, ref, run, key, "handover", file, "", "sandbox", nil, at)
			results <- chatMarkResult{chat: chat, err: err}
		}(s)
	}
	close(start)
	first, second := <-results, <-results
	if first.err != nil || second.err != nil || (first.chat == 0) == (second.chat == 0) {
		t.Fatal("handover did not create exactly one chat", first, second)
	}
	chat := first.chat + second.chat
	owner := fmt.Sprintf("handover-chat:%d", chat)
	for _, mark := range []string{key, owner} {
		found, err := b.HasChatMark(ctx, mark)
		if err != nil || !found {
			t.Fatal("handover mark missing", mark, found, err)
		}
	}
	designError(t, a.DeleteDesignChat(ctx, chat), nil)
	again, err := b.AddHandoverChat(ctx, ref, run, key, "handover", file, "", "sandbox", nil, at.Add(time.Second))
	if err != nil || again != 0 {
		t.Fatal("deleted handover recreated", again, err)
	}
}
