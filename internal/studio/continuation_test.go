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
	cmd := InvocationContextCommand{Lane: c.Lane, Run: c.Run, Checkpoint: "checkpoint", RemainingWork: "remaining", Request: contextInvocationFixture(t, s, c, "retireable")}
	old, err := s.ComposeInvocationContext(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	_, s = openJournal(t, path)
	cmd.Previous = old.ID
	cmd.Request.Content = nil
	v, err := s.ComposeInvocationContext(ctx, cmd)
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
	cmd := InvocationContextCommand{Lane: c.Lane, Run: c.Run, Checkpoint: "checkpoint", RemainingWork: "finish work", Request: contextInvocationFixture(t, s, c, strings.Repeat("x", 1100000))}
	parked, err := s.ComposeInvocationContext(ctx, cmd)
	if err != nil || parked.Reason != string(ContextCapacityExceeded) || parked.Resumable || parked.Observation.EnvelopeBytes == 0 {
		t.Fatalf("park: %+v %v", parked, err)
	}
	db.Close()
	_, s = openJournal(t, path)
	cmd.Previous = parked.ID
	if _, err = s.ComposeInvocationContext(ctx, cmd); !errors.Is(err, ErrContextUnchanged) {
		t.Fatalf("unchanged resume: %v", err)
	}
	cmd.Request.Content[0].Text = strings.Repeat("y", 1100000)
	if _, err = s.ComposeInvocationContext(ctx, cmd); !errors.Is(err, ErrContextUnchanged) {
		t.Fatalf("cosmetic resume: %v", err)
	}
	cmd.Request.Content = nil
	ready, err := s.ComposeInvocationContext(ctx, cmd)
	if err != nil || ready.State != "ready" || len(ready.Invocation.Instructions) == 0 {
		t.Fatalf("resume: %+v %v", ready, err)
	}
	cmd.Checkpoint = "dropped work"
	if _, err = s.ComposeInvocationContext(ctx, cmd); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed protected work: %v", err)
	}
	cmd.Checkpoint = "checkpoint"
	cmd.Request.Scope.Model = "gpt-4.1-mini-2025-04-14"
	if _, err = s.ComposeInvocationContext(ctx, cmd); !errors.Is(err, ErrConflict) {
		t.Fatalf("route override: %v", err)
	}
	cmd.Lane.Agent = "foreign"
	if _, err = s.ContextView(ctx, cmd.Lane, cmd.Run, ready.ID); err == nil {
		t.Fatal("foreign continuation reused")
	}
}

func contextInvocationFixture(t *testing.T, s *Store, c SelectionCommand, text string) InvocationRequest {
	t.Helper()
	r := codecRequest()
	a, err := s.Account(context.Background(), "account-a")
	if err != nil {
		t.Fatal(err)
	}
	r.Scope.Principal = a.PrincipalRef
	r.Scope.Model = "gpt-4.1-2025-04-14"
	r.RouteRevision = "catalog-account-a"
	r.OutputContract = "findings_and_verdict"
	r.Required = []Capability{Text, NativeTools}
	r.Tools, err = s.InvocationTools(context.Background(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	r.Content[0].Text = text
	return r
}
