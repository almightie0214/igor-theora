package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestDesignChatScope(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	folder := filepath.Join(t.TempDir(), "work")
	defaults := []string{folder}
	chat, err := s.AddDesignChat(ctx, "sandbox", defaults, at)
	designError(t, err, nil)
	checkDesignChatDefaults(t, s, chat, defaults)
	checkDesignChatScopeRejected(t, s, chat, folder)
}

// A new chat starts from the range the caller copied out of the settings, so the
// first turn runs under those defaults instead of an empty range.
func checkDesignChatDefaults(t *testing.T, s *Store, chat int64, folders []string) {
	ctx, at := context.Background(), designAt()
	c, _ := readDesignChat(t, s, chat)
	if c.Mode != "sandbox" || len(c.Folders) != 1 || c.Folders[0] != folders[0] {
		t.Fatalf("new chat = %+v", c)
	}
	designError(t, s.SetDesignChatScope(ctx, chat, "unrestricted", []string{}, at), nil)
	c, _ = readDesignChat(t, s, chat)
	if c.Mode != "unrestricted" || len(c.Folders) != 0 {
		t.Fatalf("changed chat = %+v", c)
	}
	// A chat created by its first turn keeps the schema range.
	other, _ := newDesignChat(t, s, "ordinary", at)
	plain, _ := readDesignChat(t, s, other)
	if plain.Mode != "sandbox" || len(plain.Folders) != 0 {
		t.Fatalf("turn chat = %+v", plain)
	}
}

func checkDesignChatScopeRejected(t *testing.T, s *Store, chat int64, folder string) {
	ctx, at := context.Background(), designAt()
	var before int
	designError(t, s.db.QueryRow(`SELECT count(*) FROM design_chats`).Scan(&before), nil)
	for _, tc := range []struct {
		name, mode string
		folders    []string
		want       error
	}{
		{"mode", "open", nil, ErrDesignChatMode},
		{"mode empty", "", nil, ErrDesignChatMode},
		{"relative", "sandbox", []string{"relative/path"}, ErrDesignChatFolders},
		{"duplicate", "sandbox", []string{folder, folder}, ErrDesignChatFolders},
		{"empty path", "sandbox", []string{""}, ErrDesignChatFolders},
	} {
		if _, err := s.AddDesignChat(ctx, tc.mode, tc.folders, at); !errors.Is(err, tc.want) {
			t.Fatalf("%s: new chat error = %v, want %v", tc.name, err, tc.want)
		}
		designError(t, s.SetDesignChatScope(ctx, chat, tc.mode, tc.folders, at), tc.want)
	}
	var chats int
	designError(t, s.db.QueryRow(`SELECT count(*) FROM design_chats`).Scan(&chats), nil)
	if chats != before {
		t.Fatalf("rejected ranges created %d chats, want %d", chats, before)
	}
	c, _ := readDesignChat(t, s, chat)
	if c.Mode != "unrestricted" || len(c.Folders) != 0 {
		t.Fatalf("rejected ranges changed the chat: %+v", c)
	}
}
