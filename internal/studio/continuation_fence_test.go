package studio

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestContextCurrentViewFence(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "fence.sqlite")
	db, s := openJournal(t, path)
	c, _ := selectionFixture(t, s, true)
	cmd := ContextCommand{Lane: c.Lane, Run: c.Run, Checkpoint: "checkpoint", RemainingWork: "remaining", Input: ChatInput{Model: "gpt-4.1-2025-04-14", MaxOutputTokens: 32}, Recent: []ChatMessage{{Role: "user", Content: strings.Repeat("x", 1000)}}}
	first, err := s.ComposeContext(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	db, s = openJournal(t, path)
	cmd.Recent[0].Content = strings.Repeat("y", 1000)
	if _, err = s.ComposeContext(ctx, cmd); !errors.Is(err, ErrConflict) {
		t.Fatalf("omitted Previous accepted after reopen: %v", err)
	}
	cmd.Previous = first.ID
	if _, err = s.ComposeContext(ctx, cmd); !errors.Is(err, ErrContextUnchanged) {
		t.Fatalf("same-size replacement: %v", err)
	}
	cmd.Recent[0].Content = strings.Repeat("x", 500)
	second, err := s.ComposeContext(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	_, s = openJournal(t, path)
	cmd.Recent[0].Content = strings.Repeat("x", 700)
	if _, err = s.ComposeContext(ctx, cmd); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale ancestor accepted after reopen: %v", err)
	}
	cmd.Previous = ""
	cmd.Checkpoint = "replacement"
	if _, err = s.ComposeContext(ctx, cmd); !errors.Is(err, ErrConflict) {
		t.Fatalf("protected state bypass: %v", err)
	}
	cmd.Checkpoint = "checkpoint"
	cmd.Previous = second.ID
	cmd.Recent = nil
	if _, err = s.ComposeContext(ctx, cmd); err != nil {
		t.Fatalf("valid current resume: %v", err)
	}
}
