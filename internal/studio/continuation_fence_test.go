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
	cmd := InvocationContextCommand{Lane: c.Lane, Run: c.Run, Checkpoint: "checkpoint", RemainingWork: "remaining", Request: contextInvocationFixture(t, s, c, strings.Repeat("x", 1000))}
	first, err := s.ComposeInvocationContext(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	db, s = openJournal(t, path)
	cmd.Request.Content[0].Text = strings.Repeat("y", 1000)
	if _, err = s.ComposeInvocationContext(ctx, cmd); !errors.Is(err, ErrConflict) {
		t.Fatalf("omitted Previous accepted after reopen: %v", err)
	}
	cmd.Previous = first.ID
	if _, err = s.ComposeInvocationContext(ctx, cmd); !errors.Is(err, ErrContextUnchanged) {
		t.Fatalf("same-size replacement: %v", err)
	}
	cmd.Request.Content[0].Text = strings.Repeat("x", 500)
	second, err := s.ComposeInvocationContext(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	_, s = openJournal(t, path)
	cmd.Request.Content[0].Text = strings.Repeat("x", 700)
	if _, err = s.ComposeInvocationContext(ctx, cmd); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale ancestor accepted after reopen: %v", err)
	}
	cmd.Previous = ""
	cmd.Checkpoint = "replacement"
	if _, err = s.ComposeInvocationContext(ctx, cmd); !errors.Is(err, ErrConflict) {
		t.Fatalf("protected state bypass: %v", err)
	}
	cmd.Checkpoint = "checkpoint"
	cmd.Previous = second.ID
	cmd.Request.Content = nil
	if _, err = s.ComposeInvocationContext(ctx, cmd); err != nil {
		t.Fatalf("valid current resume: %v", err)
	}
}
