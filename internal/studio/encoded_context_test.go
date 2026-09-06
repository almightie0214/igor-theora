package studio

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestEncodedContextProtectedResume(t *testing.T) {
	ctx := context.Background()
	db, s := openJournal(t, filepath.Join(t.TempDir(), "context.sqlite"))
	defer db.Close()
	c, _ := selectionFixture(t, s, true)
	r := codecRequest()
	r.Scope.Model = "gpt-4.1-2025-04-14"
	r.OutputContract = "findings_and_verdict"
	r.Tools, _ = s.NativeTools(ctx, c.Lane, c.Run)
	cmd := InvocationContextCommand{Lane: c.Lane, Run: c.Run, Checkpoint: "checkpoint", RemainingWork: "work", Request: r}
	cmd.Request.Content[0].Text = strings.Repeat("<&", 1000)
	v, err := s.ComposeInvocationContext(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	if v.State != "parked" || v.Reason != "context_evidence_unavailable" || v.Observation.EnvelopeBytes == 0 || len(v.Invocation.Instructions) == 0 {
		t.Fatalf("missing protected admission: %+v", v)
	}
	cmd.Previous = v.ID
	if _, err = s.ComposeInvocationContext(ctx, cmd); !errors.Is(err, ErrContextUnchanged) {
		t.Fatalf("unchanged: %v", err)
	}
	cmd.Request.Content[0].Text = "short"
	next, err := s.ComposeInvocationContext(ctx, cmd)
	if err != nil || next.Observation.EnvelopeBytes >= v.Observation.EnvelopeBytes {
		t.Fatalf("resume: %v", err)
	}
	cmd.Previous = next.ID
	cmd.Request.Scope.Principal = "foreign"
	if _, err = s.ComposeInvocationContext(ctx, cmd); !errors.Is(err, ErrConflict) {
		t.Fatalf("foreign: %v", err)
	}
}

func TestEncodedContextCountsSchemaEscapingAndPrivate(t *testing.T) {
	r := codecRequest()
	base, err := EncodeCodexInvocation(r, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Tools[0].Schema = json.RawMessage(`{"type":"object","description":"<>&"}`)
	ref := InvocationPrivateRef{Scope: r.Scope, Reference: "private"}
	r.Private = []InvocationPrivateRef{ref}
	material := []CodexPrivateMaterial{{Ref: ref, Body: []byte(`{"type":"reasoning","id":"r","encrypted_content":"opaque"}`)}}
	wire, err := EncodeCodexInvocation(r, nil, material)
	if err != nil || len(wire.Body) <= len(base.Body) || !strings.Contains(string(wire.Body), `\u003c`) {
		t.Fatal("final encoding not measured", err)
	}
	material[0].Body = []byte(`{"type":"reasoning","id":"r","encrypted_content":"` + strings.Repeat("x", MaxCodexWireBytes) + `"}`)
	if _, err = EncodeCodexInvocation(r, nil, material); !errors.Is(err, ErrContextCapacity) {
		t.Fatalf("overflow: %v", err)
	}
}

func TestCodexPrivateRejectsPublicFields(t *testing.T) {
	r := codecRequest()
	ref := InvocationPrivateRef{Scope: r.Scope, Reference: "private"}
	r.Private = []InvocationPrivateRef{ref}
	private := []CodexPrivateMaterial{{Ref: ref, Body: []byte(`{"type":"reasoning","id":"r","encrypted_content":"opaque","text":"must not be forwarded"}`)}}
	if _, err := EncodeCodexInvocation(r, nil, private); err == nil {
		t.Fatal("unvalidated public material forwarded")
	}
}
