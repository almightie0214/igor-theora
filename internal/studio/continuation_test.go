package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestContextResumePreservesUnknownEffect(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "unknown.sqlite")
	db, s := openJournal(t, path)
	c, _ := selectionFixture(t, s, true)
	receipt := ToolResult{Run: c.Run, Invocation: "inv", Call: "pending", Status: ToolEffectUnknown}
	raw, _ := json.Marshal(receipt)
	digest := sha256.Sum256([]byte("intent"))
	if _, err := db.Exec(`INSERT INTO studio_tool_calls(run_id,call_id,request_digest,receipt,source) VALUES(?,?,?,?,?)`, c.Run, receipt.Call, digest[:], raw, []byte{}); err != nil {
		t.Fatal(err)
	}
	cmd := ContextCommand{Lane: c.Lane, Run: c.Run, Checkpoint: "checkpoint", RemainingWork: "remaining", Input: ChatInput{Model: "gpt-4.1-2025-04-14", MaxOutputTokens: 32}, Recent: []ChatMessage{{Role: "user", Content: "retireable"}}}
	old, err := s.ComposeContext(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	_, s = openJournal(t, path)
	cmd.Previous = old.ID
	cmd.Recent = nil
	v, err := s.ComposeContext(ctx, cmd)
	if err != nil || v.State != "parked" || v.Reason != string(EffectUnknown) || v.Resumable || len(v.Effects) != 1 || v.Effects[0].Call != "pending" {
		t.Fatalf("unknown lost: %+v %v", v, err)
	}
	effects, err := s.ToolEffects(ctx, c.Lane, c.Run, "", 100)
	if err != nil || effects[0].Status != ToolEffectUnknown {
		t.Fatal("effect changed", err)
	}
	saved, err := s.ContextView(ctx, c.Lane, c.Run, v.ID)
	if err != nil || saved.EnvelopeDigest != v.EnvelopeDigest {
		t.Fatal("view not durable", err)
	}
}

func TestPortableContextResume(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "resume.sqlite")
	db, s := openJournal(t, path)
	c, _ := selectionFixture(t, s, true)
	cmd := ContextCommand{Lane: c.Lane, Run: c.Run, Checkpoint: "checkpoint", RemainingWork: "finish work", Input: ChatInput{Model: "gpt-4.1-2025-04-14", MaxOutputTokens: 32}, Recent: []ChatMessage{{Role: "user", Content: strings.Repeat("x", 1100000)}}}
	parked, err := s.ComposeContext(ctx, cmd)
	if err != nil || parked.Reason != string(ContextCapacityExceeded) || parked.Resumable || parked.Observation.EnvelopeBytes == 0 {
		t.Fatalf("park: %+v %v", parked, err)
	}
	db.Close()
	_, s = openJournal(t, path)
	cmd.Previous = parked.ID
	if _, err = s.ComposeContext(ctx, cmd); !errors.Is(err, ErrContextUnchanged) {
		t.Fatalf("unchanged resume: %v", err)
	}
	cmd.Recent[0].Content = strings.Repeat("y", 1100000)
	if _, err = s.ComposeContext(ctx, cmd); !errors.Is(err, ErrContextUnchanged) {
		t.Fatalf("cosmetic resume: %v", err)
	}
	cmd.Recent = nil
	ready, err := s.ComposeContext(ctx, cmd)
	if err != nil || ready.State != "ready" || len(ready.Input.Messages) < 2 {
		t.Fatalf("resume: %+v %v", ready, err)
	}
	cmd.Checkpoint = "dropped work"
	if _, err = s.ComposeContext(ctx, cmd); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed protected work: %v", err)
	}
	cmd.Checkpoint = "checkpoint"
	cmd.Input.Model = "gpt-4.1-mini-2025-04-14"
	if _, err = s.ComposeContext(ctx, cmd); !errors.Is(err, ErrConflict) {
		t.Fatalf("route override: %v", err)
	}
	cmd.Lane.Agent = "foreign"
	if _, err = s.ContextView(ctx, cmd.Lane, cmd.Run, ready.ID); err == nil {
		t.Fatal("foreign continuation reused")
	}
}
