package studio

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func revokedAfterIntentContext(t *testing.T, s *Store, lane LaneRef, run AgentRunID) context.Context {
	t.Helper()
	ctx := context.Background()
	m, err := s.Manifest(ctx, lane, run)
	if err != nil {
		t.Fatal(err)
	}
	claim := originExecutionClaim(m.Admission.Origin.WorkExecution)
	cursor := int64(0)
	if _, _, err := s.beginLoop(ctx, LoopCommand{Lane: lane, Run: run, Claim: &claim}); err != nil {
		t.Fatal(err)
	}
	revoked := false
	fence := loopExecutionContext{claim: &claim, cursor: &cursor, validate: func(context.Context) error {
		if revoked {
			return ErrConflict
		}
		return nil
	}, guard: func(_ context.Context, _ CallExecutionClaim, apply func() error) error {
		err := apply()
		revoked = true
		return err
	}}
	return context.WithValue(ctx, loopExecutionKey{}, fence)
}
func TestFileNoEffectAfterClaimRevocation(t *testing.T) {
	s, c, _ := loopFixture(t)
	ctx := revokedAfterIntentContext(t, s, c.Lane, c.Run)
	call := ToolCall{Lane: c.Lane, Run: c.Run, Invocation: "inv", ID: "denied-write", Tool: "workspace.write", Path: "not-created", Content: []byte("no")}
	r, err := s.dispatchTool(ctx, call, nil)
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.Manifest(context.Background(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(m.Admission.Execution.Workspace, call.Path)); !os.IsNotExist(err) {
		t.Fatal("file effect entered", err)
	}
	if saved, err := s.nativeToolReceipt(context.Background(), c.Run, call); err != nil || saved.Status != ToolFailed {
		t.Fatal("no-effect receipt not durable", err)
	}
	if r.Status != ToolFailed {
		t.Fatal("known unexecuted file intent remains unknown", r.Status)
	}
}
func TestProcessNoEffectAfterClaimRevocation(t *testing.T) {
	s, c := processFixture(t)
	ctx := revokedAfterIntentContext(t, s, c.Lane, c.Run)
	r, err := s.spawnProcess(ctx, c, func(context.Context, ProcessApproval) error { return nil })
	if saved, err := s.nativeToolReceipt(context.Background(), c.Run, ToolCall{ID: c.Call, Tool: "process.run"}); err != nil || saved.Status != ToolFailed {
		t.Fatal("no-effect receipt not durable", err)
	}
	if r.Status != ToolFailed || r.Activated {
		t.Fatal("known unexecuted process intent remains unknown", r.Status, errors.Is(err, ErrConflict))
	}
}
