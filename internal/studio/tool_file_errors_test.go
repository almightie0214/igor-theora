package studio

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspaceWriteFailureBeforeMutation(t *testing.T) {
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, "existing"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"../escape", ".git/config", "existing", "existing/child"} {
		call := ToolCall{Tool: "workspace.write", Path: path, Content: []byte("new")}
		source, err := workspaceTool(workspace, call)
		if err == nil {
			t.Fatal("unsafe write succeeded", path)
		}
		r := ToolResult{}
		fileToolResult(call, &r, source, err)
		if r.Status != ToolFailed || errors.Is(err, errParentsCreated) {
			t.Fatalf("%s: %+v %v", path, r, err)
		}
	}
	data, err := os.ReadFile(filepath.Join(workspace, "existing"))
	if err != nil || string(data) != "keep" {
		t.Fatal("existing file changed", err)
	}
}

func TestWorkspaceParentOnlyFailure(t *testing.T) {
	for _, tool := range []string{"workspace.write", "workspace.patch"} {
		t.Run(tool, func(t *testing.T) {
			workspace := t.TempDir()
			call := ToolCall{Tool: tool, Path: "nested/parent/" + strings.Repeat("x", 256)}
			var source []byte
			var err error
			if tool == "workspace.write" {
				source, err = workspaceTool(workspace, call)
			} else {
				source, err = patchWorkspace(context.Background(), workspace, []PatchFile{{Path: call.Path, Operation: "create"}})
			}
			if !errors.Is(err, errParentsCreated) {
				t.Fatalf("parent effect missing: %v", err)
			}
			r := ToolResult{}
			fileToolResult(call, &r, source, err)
			if r.Status != ToolFailed || !bytes.Contains(r.Output, []byte(errParentsCreated.Error())) {
				t.Fatalf("parent-only result: %+v", r)
			}
			files, err := os.ReadDir(filepath.Join(workspace, "nested/parent"))
			if err != nil || len(files) != 0 {
				t.Fatal("expected parents without file", files, err)
			}
		})
	}
}

type failingCreatedFile struct {
	n                           int
	writeErr, syncErr, closeErr error
	synced, closed              bool
}

func (f *failingCreatedFile) Write([]byte) (int, error) { return f.n, f.writeErr }
func (f *failingCreatedFile) Sync() error               { f.synced = true; return f.syncErr }
func (f *failingCreatedFile) Close() error              { f.closed = true; return f.closeErr }

func TestCreatedFileWriteFailureClassification(t *testing.T) {
	ioFailure := errors.New("injected I/O failure")
	for name, f := range map[string]*failingCreatedFile{
		"write":       {writeErr: ioFailure},
		"short_write": {n: 1},
		"sync":        {n: 2, syncErr: ioFailure},
		"close":       {n: 2, closeErr: ioFailure},
	} {
		t.Run(name, func(t *testing.T) {
			err := finishCreatedFile(f, []byte("ok"))
			if !errors.Is(err, errFileWriteUnknown) || !f.synced || !f.closed {
				t.Fatalf("lost write uncertainty: %v %+v", err, f)
			}
			if name == "short_write" && !errors.Is(err, io.ErrShortWrite) {
				t.Fatal(err)
			}
			r := ToolResult{}
			fileToolResult(ToolCall{Tool: "workspace.write"}, &r, nil, err)
			if r.Status != ToolEffectUnknown {
				t.Fatal(r)
			}
		})
	}
}
