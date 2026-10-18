package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAssistantChatSingle(t *testing.T) {
	t.Parallel()
	path := oldAssistantDB(t)
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	second, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	ctx := context.Background()
	id := concurrentAssistantChat(t, s, second)
	chats, err := s.DesignChats(ctx)
	if err != nil || len(chats) != 1 || chats[0].Title != "old" {
		t.Fatal(chats, err)
	}
	chat, turns, err := s.DesignChat(ctx, id)
	if err != nil || chat.Kind != "assistant" || chat.Title != "비서" || len(turns) != 0 {
		t.Fatal(chat, turns, err)
	}
	var count int
	if err := s.db.QueryRow(`SELECT count(*) FROM design_chats WHERE kind='assistant'`).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	if _, err := s.AcceptDesignTurn(ctx, id, DesignTurnInput{Text: "안녕"}, designAt()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func oldAssistantDB(t *testing.T) string {
	path := filepath.Join(t.TempDir(), "chat.sqlite3")
	// Exercise the documented old-schema column addition without losing old rows.
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	old := strings.Replace(schema, "  kind TEXT NOT NULL DEFAULT '',\n", "", 1)
	if _, err := db.Exec(old); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO design_chats(title,created_at,updated_at) VALUES('old',?,?)`, timestamp(designAt()), timestamp(designAt())); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func concurrentAssistantChat(t *testing.T, s, second *Store) int64 {
	ctx := context.Background()
	type result struct {
		id  int64
		err error
	}
	results := make(chan result, 8)
	for i := 0; i < 8; i++ {
		target := s
		if i%2 == 0 {
			target = second
		}
		go func() {
			id, err := target.AssistantChat(ctx, designAt())
			results <- result{id, err}
		}()
	}
	id := int64(0)
	for i := 0; i < 8; i++ {
		got := <-results
		if got.err != nil {
			t.Fatal(got.err)
		}
		if id != 0 && got.id != id {
			t.Fatal(id, got.id)
		}
		id = got.id
	}
	again, err := s.AssistantChat(ctx, designAt())
	if err != nil || again != id {
		t.Fatal(again, id, err)
	}
	return id
}

func TestAcceptAssistantTelegram(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	first, err := s.AcceptAssistantTelegram(ctx, 42, 1, "first", at)
	designError(t, err, nil)
	chat, err := s.AssistantChat(ctx, at)
	designError(t, err, nil)
	// Ready, queued, and console inputs all participate in the same order.
	console, err := s.AcceptDesignTurn(ctx, chat, DesignTurnInput{Text: "console", Mode: "queue", RequestID: "console:1"}, at)
	designError(t, err, nil)
	second, err := s.AcceptAssistantTelegram(ctx, 42, 2, "second", at)
	designError(t, err, nil)
	ds, err := s.DesignDeliveries(ctx, chat)
	if err != nil || len(ds) != 3 || ds[0].ID != first || ds[0].Delivery != "ready" || ds[1].ID != console.ID || ds[1].Delivery != "queued" || ds[2].ID != second || ds[2].Delivery != "queued" {
		t.Fatal(ds, err)
	}
	checkAssistantTelegramPaused(t, s, chat, first, console.ID)
	// Simulate a turn committed without its Telegram key by an earlier writer.
	old, err := s.AcceptDesignTurn(ctx, chat, DesignTurnInput{Text: "old", Mode: "queue", RequestID: "tg:42:4"}, at)
	designError(t, err, nil)
	again, err := s.AcceptAssistantTelegram(ctx, 42, 4, "old", at)
	if err != nil || again != old.ID {
		t.Fatal(again, old, err)
	}
	for _, id := range []int64{first, second, old.ID} {
		var count int
		err := s.db.QueryRow(`SELECT count(*) FROM telegram_messages WHERE key=?`, fmt.Sprintf("assistant-in:%d", id)).Scan(&count)
		if err != nil || count != 1 {
			t.Fatal(id, count, err)
		}
	}
	checkAssistantTelegramAtomic(t, s, chat)
}

func checkAssistantTelegramAtomic(t *testing.T, s *Store, chat int64) {
	ctx, at := context.Background(), designAt()
	designError(t, s.PauseDesignQueue(ctx, chat), nil)
	_, err := s.db.Exec(`CREATE TRIGGER reject_telegram BEFORE INSERT ON telegram_messages BEGIN SELECT RAISE(ABORT,'test insertion failure'); END`)
	designError(t, err, nil)
	if _, err := s.AcceptAssistantTelegram(ctx, 42, 5, "rolled back", at); err == nil {
		t.Fatal("expected key write failure")
	}
	var count, paused int
	designError(t, s.db.QueryRow(`SELECT count(*) FROM design_turns WHERE request_id='tg:42:5'`).Scan(&count), nil)
	designError(t, s.db.QueryRow(`SELECT queue_paused FROM design_chats WHERE id=?`, chat).Scan(&paused), nil)
	if count != 0 || paused != 1 {
		t.Fatal("partial transaction", count, paused)
	}
	_, err = s.db.Exec(`DROP TRIGGER reject_telegram`)
	designError(t, err, nil)
	if _, err := s.AcceptAssistantTelegram(ctx, 42, 6, " ", at); err == nil {
		t.Fatal("blank input accepted")
	}
}

func TestAcceptAssistantTelegramConcurrent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "telegram.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	defer s.Close()
	second, err := Open(path)
	designError(t, err, nil)
	defer second.Close()
	type result struct {
		id  int64
		err error
	}
	results := make(chan result, 8)
	for i := 0; i < 8; i++ {
		target := s
		if i%2 == 0 {
			target = second
		}
		go func() {
			id, err := target.AcceptAssistantTelegram(context.Background(), 42, 1, "once", designAt())
			results <- result{id, err}
		}()
	}
	var id int64
	for i := 0; i < 8; i++ {
		r := <-results
		if r.err != nil || (id != 0 && r.id != id) {
			t.Fatal(r, id)
		}
		id = r.id
	}
	var turns, keys int
	designError(t, s.db.QueryRow(`SELECT count(*) FROM design_turns`).Scan(&turns), nil)
	designError(t, s.db.QueryRow(`SELECT count(*) FROM telegram_messages`).Scan(&keys), nil)
	if turns != 1 || keys != 1 {
		t.Fatal(turns, keys)
	}
}

func checkAssistantTelegramPaused(t *testing.T, s *Store, chat, first, console int64) {
	ctx, at := context.Background(), designAt()
	designError(t, s.StopDesignTurn(ctx, chat, first, at), nil)
	again, err := s.AcceptAssistantTelegram(ctx, 42, 1, "first", at)
	if err != nil || again != first {
		t.Fatal(again, err)
	}
	pending, err := s.PendingDesignTurn(ctx)
	if err != nil || pending != nil {
		t.Fatal("retry unpaused queue", pending, err)
	}
	_, err = s.AcceptAssistantTelegram(ctx, 42, 3, "third", at)
	designError(t, err, nil)
	pending, err = s.PendingDesignTurn(ctx)
	if err != nil || pending == nil || pending.ID != console {
		t.Fatal("new input did not unpause queue", pending, err)
	}
}
