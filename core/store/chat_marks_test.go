package store

import (
	"context"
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
	t.Run("handover history", checkChatMarkHandover)
}

func checkChatMarkRecords(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	ref := graph.TaskRef{GoalID: "G-1", ID: "T-1"}
	for _, key := range []string{"newchat:1:2", "delivery:1:2", "forward:src:1:2:dst", "handover:G-1/T-1:1", "handover-chat:1", "handover-told:1"} {
		designError(t, s.seedChatMark(ctx, key, ref, at), nil)
		designError(t, s.seedChatMark(ctx, key, graph.TaskRef{GoalID: "G-2", ID: "T-2"}, at.Add(time.Hour)), nil)
		checkStoredChatMark(t, s, key, ref, at)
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
		mark := fmt.Sprintf("delivery:%d:%d", first.chat, first.turn)
		found, err := chatMark(ctx, b.db, mark)
		if err != nil || !found {
			t.Fatal("delivery mark missing", mark, err)
		}
		checkDeliveryMarkOpen(t, path, first)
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
		found, err = chatMark(ctx, b.db, key)
		if err != nil || !found {
			t.Fatal("deletion lost mark", key, found, err)
		}
		if !topic {
			checkChatMarkInputBeforeMark(t, a, b, key, input, changed)
		}
	}
	checkChatMarkRollback(t, a, b)
	checkDeliveryMarkRollback(t, a, b)
}

func checkDeliveryMarkOpen(t *testing.T, path string, source chatMarkResult) {
	ctx := context.Background()
	fresh, err := Open(path)
	designError(t, err, nil)
	mark := fmt.Sprintf("delivery:%d:%d", source.chat, source.turn)
	found, err := chatMark(ctx, fresh.db, mark)
	if err != nil || !found {
		t.Fatal("delivery mark lost after reopen", mark, err)
	}
	notices, err := fresh.DesignNotices(ctx)
	designError(t, err, nil)
	present := false
	for _, n := range notices {
		present = present || n.ChatID == source.chat && n.Key == fmt.Sprintf("delivery:%d", source.turn)
	}
	if !present {
		t.Fatal("reopened source missing", mark, notices)
	}
	designError(t, fresh.Close(), nil)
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
	found, err := chatMark(ctx, b.db, key)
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

func checkDeliveryMarkRollback(t *testing.T, a, b *Store) {
	ctx, at := context.Background(), designAt()
	_, err := a.db.Exec(`CREATE TRIGGER reject_delivery BEFORE INSERT ON chat_marks WHEN NEW.key LIKE 'delivery:%' BEGIN SELECT RAISE(ABORT,'delivery write failed'); END`)
	designError(t, err, nil)
	input := DesignTurnInput{Text: "will fail", ScopeMode: "sandbox", Attachments: []DesignAttachment{{Name: "note.txt", Mime: "text/plain", Data: []byte("body")}}}
	for _, topic := range []bool{false, true} {
		counts := make(map[string]int)
		for _, table := range []string{"design_chats", "design_turns", "design_attachments", "chat_marks"} {
			var count int
			designError(t, b.db.QueryRow("SELECT count(*) FROM "+table).Scan(&count), nil)
			counts[table] = count
		}
		if topic {
			_, _, err = a.AddTopicChat(ctx, 100, 200, true, input, at)
		} else {
			_, _, err = a.AddForwardChat(ctx, "forward:src:100:200:dst", input, at, true)
		}
		if err == nil {
			t.Fatal("delivery write failure ignored")
		}
		for table, before := range counts {
			var after int
			designError(t, b.db.QueryRow("SELECT count(*) FROM "+table).Scan(&after), nil)
			if before != after {
				t.Fatal("failed delivery changed", table, before, after)
			}
		}
	}
	_, err = a.db.Exec(`DROP TRIGGER reject_delivery`)
	designError(t, err, nil)
}

func checkChatMarkHandover(t *testing.T) {
	path := filepath.Join(t.TempDir(), "handover.sqlite3")
	a, err := Open(path)
	designError(t, err, nil)
	defer a.Close()
	ctx, at := context.Background(), designAt()
	ref := graph.TaskRef{GoalID: "G-1", ID: "T-1"}
	key := "handover:G-1/T-1:1"
	file := DesignAttachment{Name: "handover.md", Mime: "text/plain", Data: []byte("reason")}
	chat, turn, err := a.AddDesignTurn(ctx, 0, DesignTurnInput{Text: "handover", Attachments: []DesignAttachment{file}}, at)
	designError(t, err, nil)
	_, err = a.db.Exec(`UPDATE design_turns SET request_id=? WHERE id=?`, key, turn)
	designError(t, err, nil)
	owner := fmt.Sprintf("handover-chat:%d", chat)
	for _, mark := range []string{key, owner} {
		designError(t, a.seedChatMark(ctx, mark, ref, at), nil)
	}
	for range 2 {
		b, err := Open(path)
		designError(t, err, nil)
		got, err := b.HandoverTurn(ctx, key)
		designError(t, err, nil)
		attachments, err := b.DesignAttachments(ctx, chat)
		designError(t, err, nil)
		if got.ID != turn || got.ChatID != chat || got.Text != "handover" || len(attachments) != 1 || string(attachments[0].Data) != string(file.Data) {
			t.Fatal("historical handover changed", got, attachments)
		}
		for _, mark := range []string{key, owner} {
			checkStoredChatMark(t, b, mark, ref, at)
		}
		designError(t, b.Close(), nil)
	}
	designError(t, a.DeleteDesignChat(ctx, chat), nil)
	for _, mark := range []string{key, owner} {
		found, err := chatMark(ctx, a.db, mark)
		if err != nil || !found {
			t.Fatal("deleted handover lost mark", mark, err)
		}
	}
}

func checkStoredChatMark(t *testing.T, s *Store, key string, ref graph.TaskRef, at time.Time) {
	var goal, task, saved string
	err := s.db.QueryRow(`SELECT goal_id,task_id,at FROM chat_marks WHERE key=?`, key).Scan(&goal, &task, &saved)
	if err != nil || goal != ref.GoalID || task != ref.ID || saved != timestamp(at) {
		t.Fatal("mark metadata changed", key, goal, task, saved, err)
	}
}
