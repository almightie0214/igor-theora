package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestToolBroker(t *testing.T) {
	ctx := context.Background()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "tools.sqlite"))
	c := manifestFixture(t, s)
	c.Execution.Workspace = t.TempDir()
	var material map[string]any
	if err := json.Unmarshal([]byte(c.Crew.content), &material); err != nil {
		t.Fatal(err)
	}
	material["Tools"] = []string{"workspace.read", "workspace.write", "source.read", "process.run", "git.commit", "git.update-ref"}
	data, _ := json.Marshal(material)
	c.Crew, _ = CaptureCrewMaterial(data, sha256.Sum256(data))
	m, err := admitSessionFixture(s, ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	call := ToolCall{Lane: c.Lane, Run: m.ID, Invocation: "inv", ID: "write", Tool: "workspace.write", Path: "nested/parents/new.txt", Content: []byte("hello")}
	r, err := s.DispatchTool(ctx, call)
	if err != nil || r.Status != ToolSucceeded {
		t.Fatalf("write: %+v %v", r, err)
	}
	again, err := s.DispatchTool(ctx, call)
	if err != nil || again.Digest != r.Digest {
		t.Fatalf("replay: %v", err)
	}
	call.ID = "read"
	call.Tool = "workspace.read"
	call.Content = nil
	r, err = s.DispatchTool(ctx, call)
	if err != nil || string(r.Output) != "hello" {
		t.Fatalf("read: %+v %v", r, err)
	}
	call.ID = "source"
	call.Tool = "source.read"
	call.Path = ""
	call.Source = "read"
	call.Offset = 1
	call.Limit = 2
	r, err = s.DispatchTool(ctx, call)
	if err != nil || string(r.Output) != "el" {
		t.Fatalf("source: %+v %v", r, err)
	}
	if err = s.ReconcileToolEffects(ctx, c.Lane, m.ID, func(context.Context, ToolQuarantine) error {
		t.Fatal("settled tools quarantined")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	assertToolFences(t, s, c, m)
	assertToolReopen(t, s, call)
}

func TestWorkspaceWriteReservationCoversEffectAndReceipt(t *testing.T) {
	ctx := context.Background()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "workspace-effect.sqlite"))
	c := manifestFixture(t, s)
	c.Execution.Workspace = t.TempDir()
	var material map[string]any
	if err := json.Unmarshal([]byte(c.Crew.content), &material); err != nil {
		t.Fatal(err)
	}
	material["Tools"] = []string{"workspace.write"}
	raw, _ := json.Marshal(material)
	c.Crew, _ = CaptureCrewMaterial(raw, sha256.Sum256(raw))
	m, err := admitSessionFixture(s, ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	call := ToolCall{Lane: c.Lane, Run: m.ID, Invocation: "inv", ID: "write", Tool: "workspace.write", Path: "protected.txt", Content: []byte("protected")}
	ready, wrapped := 0, false
	authority := &ToolEffectAuthority{
		WorkspaceWriteReady: func(context.Context) error { ready++; return nil },
		WithWorkspaceWrite: func(_ context.Context, _ string, execute func() (bool, error)) error {
			if _, err := os.Stat(filepath.Join(c.Execution.Workspace, call.Path)); !os.IsNotExist(err) {
				t.Fatal("file effect started before reservation", err)
			}
			settled, err := execute()
			if err != nil || !settled {
				return errors.Join(err, errors.New("workspace effect did not settle"))
			}
			var receipt []byte
			if err = s.db.QueryRow(`SELECT receipt FROM studio_tool_calls WHERE run_id=? AND call_id=?`, m.ID, call.ID).Scan(&receipt); err != nil {
				return err
			}
			var result ToolResult
			if json.Unmarshal(receipt, &result) != nil || result.Status != ToolSucceeded {
				t.Fatal("reservation ended before durable receipt", string(receipt))
			}
			wrapped = true
			return nil
		},
	}
	if err = s.authorizeLiveTool(ctx, call, authority); err != nil {
		t.Fatal(err)
	}
	result, err := s.dispatchTool(ctx, call, authority)
	if err != nil || result.Status != ToolSucceeded || ready != 1 || !wrapped {
		t.Fatal("workspace reservation boundary", result, ready, wrapped, err)
	}
}

func assertToolReopen(t *testing.T, s *Store, call ToolCall) {
	ctx := context.Background()
	s.Shutdown()
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	r, err := reopened.DispatchTool(ctx, call)
	if err != nil || string(r.Output) != "el" {
		t.Fatalf("reopen: %+v %v", r, err)
	}
	call.Limit = 1
	if _, err = reopened.DispatchTool(ctx, call); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflict: %v", err)
	}
	call.Lane.Agent = "other"
	if _, err = reopened.DispatchTool(ctx, call); err == nil {
		t.Fatal("foreign lane accepted")
	}
}

func assertToolFences(t *testing.T, s *Store, c AdmissionCommand, m RunManifest) {
	ctx := context.Background()
	call := ToolCall{Lane: c.Lane, Run: m.ID, Invocation: "inv", Path: "new.txt"}
	var r ToolResult
	var err error
	for _, tool := range []string{"hidden", "process.run", "git.commit", "git.update-ref"} {
		call.ID = tool
		call.Tool = tool
		if _, err = s.DispatchTool(ctx, call); err == nil || err.Error() != "Tool denied" {
			t.Fatalf("%s: expected Tool authorization denial, got %v", tool, err)
		}
	}
	for i, p := range []string{"../outside", ".git/config", "a/../../outside", "NUL", "file:stream"} {
		call = ToolCall{Lane: c.Lane, Run: m.ID, Invocation: "inv", ID: string(rune('a' + i)), Tool: "workspace.read", Path: p}
		r, err = s.DispatchTool(ctx, call)
		if err == nil && r.Status == ToolSucceeded {
			t.Fatal("unsafe path", p)
		}
	}
	if err = os.WriteFile(filepath.Join(c.Execution.Workspace, "big"), make([]byte, MaxToolOutputBytes+1), 0600); err != nil {
		t.Fatal(err)
	}
	call = ToolCall{Lane: c.Lane, Run: m.ID, Invocation: "inv", ID: "big", Tool: "workspace.read", Path: "big"}
	r, err = s.DispatchTool(ctx, call)
	if err != nil || !r.Truncated || len(r.Output) != MaxToolOutputBytes {
		t.Fatalf("bounded: %+v %v", r, err)
	}
}
