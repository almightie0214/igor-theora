package store

import (
	"context"
	"database/sql"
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
