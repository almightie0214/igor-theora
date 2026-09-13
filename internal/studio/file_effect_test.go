package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fileEffectFixture(t *testing.T) (*Store, ToolCall, string) {
	t.Helper()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "file-effects.sqlite"))
	a := manifestFixture(t, s)
	a.Execution.Workspace = t.TempDir()
	var crew map[string]any
	if err := json.Unmarshal([]byte(a.Crew.content), &crew); err != nil {
		t.Fatal(err)
	}
	crew["Tools"] = []string{"workspace.write", "workspace.patch", "workspace.read", "source.read"}
	raw, _ := json.Marshal(crew)
	a.Crew, _ = CaptureCrewMaterial(raw, sha256.Sum256(raw))
	m, err := s.Admit(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	return s, ToolCall{Lane: a.Lane, Run: m.ID, Invocation: "inv", ID: "write", Tool: "workspace.write", Path: "nested/parent/file", Content: []byte("original")}, a.Execution.Workspace
}

func TestFileNestedCreateAndReplay(t *testing.T) {
	for _, tool := range []string{"workspace.write", "workspace.patch"} {
		t.Run(tool, func(t *testing.T) {
			s, call, workspace := fileEffectFixture(t)
			call.Tool = tool
			if tool == "workspace.patch" {
				call.Files = []PatchFile{{Path: call.Path, Operation: "create", Content: string(call.Content)}}
			}
			ctx := context.Background()
			r, err := s.DispatchTool(ctx, call)
			if err != nil || r.Status != ToolSucceeded || r.FileEffect.State != "files" || len(r.FileEffect.Directories) != 2 {
				t.Fatalf("result: %+v %v", r, err)
			}
			if err := os.WriteFile(filepath.Join(workspace, call.Path), []byte("later edit"), 0600); err != nil {
				t.Fatal(err)
			}
			s.Shutdown()
			s, err = OpenStore(ctx, s.db)
			if err != nil {
				t.Fatal(err)
			}
			again, err := s.DispatchTool(ctx, call)
			if err != nil || again.Digest != r.Digest {
				t.Fatalf("replay: %+v %v", again, err)
			}
			data, err := os.ReadFile(filepath.Join(workspace, call.Path))
			if err != nil || string(data) != "later edit" {
				t.Fatalf("duplicate write: %q %v", data, err)
			}
			var directories int
			if err := s.db.QueryRow(`SELECT count(*) FROM studio_file_boundaries WHERE phase='directory_created'`).Scan(&directories); err != nil || directories != 2 {
				t.Fatalf("directory evidence %d %v", directories, err)
			}
		})
	}
}

func TestFileFailureBeforeMutation(t *testing.T) {
	s, call, workspace := fileEffectFixture(t)
	for _, name := range []string{"../escape", ".git/config", "nested/../escape", "existing", "existing/child"} {
		if err := os.WriteFile(filepath.Join(workspace, "existing"), []byte("keep"), 0600); err != nil {
			t.Fatal(err)
		}
		call.ID, call.Path = "case-"+strings.ReplaceAll(name, "/", "-"), name
		r, err := s.DispatchTool(context.Background(), call)
		if err != nil || r.Status != ToolFailed || r.FileEffect.State != "none" {
			t.Fatalf("%s: %+v %v", name, r, err)
		}
	}
	data, _ := os.ReadFile(filepath.Join(workspace, "existing"))
	if string(data) != "keep" {
		t.Fatal("existing file changed")
	}
	if _, err := os.Stat(filepath.Join(workspace, "nested")); !os.IsNotExist(err) {
		t.Fatal("parent created before path validation")
	}
}

func TestFileDirectoryOnlyFailure(t *testing.T) {
	for _, tool := range []string{"workspace.write", "workspace.patch"} {
		t.Run(tool, func(t *testing.T) {
			trace := &fileEffectTrace{effect: FileEffect{State: "none"}}
			trace.record = func(phase, _ string) error {
				if phase == "file_started" {
					return errors.New("injected file-open refusal")
				}
				return nil
			}
			ctx := context.WithValue(context.Background(), fileEffectKey{}, trace)
			workspace := t.TempDir()
			call := ToolCall{Tool: tool, Path: "new/parents/file", Content: []byte("content")}
			var raw []byte
			var err error
			if tool == "workspace.patch" {
				raw, err = patchWorkspace(ctx, workspace, []PatchFile{{Path: call.Path, Operation: "create", Content: "content"}})
			} else {
				raw, err = workspaceTool(ctx, workspace, call)
			}
			if err == nil {
				t.Fatal("expected file refusal")
			}
			r := ToolResult{FileEffect: &trace.effect}
			fileToolResult(call, &r, raw, err)
			if r.Status != ToolFailed || r.FileEffect.State != "directories" || len(r.FileEffect.Directories) != 2 {
				t.Fatalf("wrong effect: %+v", r)
			}
			if !bytes.Contains(r.Output, []byte("new")) {
				t.Fatalf("model output omitted parent effect: %s", r.Output)
			}
			if _, err = os.Stat(filepath.Join(workspace, "new/parents")); err != nil {
				t.Fatal(err)
			}
			if _, err = os.Stat(filepath.Join(workspace, call.Path)); !os.IsNotExist(err) {
				t.Fatal("file created")
			}
		})
	}
}

func TestFileDirectoryOnlyOSFailure(t *testing.T) {
	for _, tool := range []string{"workspace.write", "workspace.patch"} {
		t.Run(tool, func(t *testing.T) {
			s, call, workspace := fileEffectFixture(t)
			call.Tool = tool
			call.Path = "nested/parent/" + strings.Repeat("x", 256)
			if tool == "workspace.patch" {
				call.Files = []PatchFile{{Path: call.Path, Operation: "create"}}
			}
			r, err := s.DispatchTool(context.Background(), call)
			if err != nil || r.Status != ToolFailed || r.FileEffect.State != "directories" {
				t.Fatalf("OS failure: %+v %v", r, err)
			}
			if len(r.FileEffect.Directories) != 2 {
				t.Fatalf("lost directories: %+v", r.FileEffect)
			}
			if _, err := os.Stat(filepath.Join(workspace, "nested/parent")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

type failingCreatedFile struct {
	synced, closed    bool
	syncErr, closeErr error
}

func (f *failingCreatedFile) Write(p []byte) (int, error) { return len(p) - 1, nil }
func (f *failingCreatedFile) Sync() error                 { f.synced = true; return f.syncErr }
func (f *failingCreatedFile) Close() error                { f.closed = true; return f.closeErr }

func TestFilePartialWriteUncertainty(t *testing.T) {
	syncErr, closeErr := errors.New("sync failed"), errors.New("close failed")
	f := &failingCreatedFile{syncErr: syncErr, closeErr: closeErr}
	err := finishCreatedFile(f, []byte("partial"))
	if !errors.Is(err, io.ErrShortWrite) || !errors.Is(err, syncErr) || !errors.Is(err, closeErr) || !f.synced || !f.closed {
		t.Fatalf("lost write evidence: %v %+v", err, f)
	}
	r := ToolResult{FileEffect: &FileEffect{State: "files"}}
	fileToolResult(ToolCall{Tool: "workspace.write"}, &r, nil, errors.Join(errFileUnknown, err))
	if r.Status != ToolEffectUnknown || r.FileEffect.State != "unknown" {
		t.Fatalf("partial write settled: %+v", r)
	}
}

func TestFileCreateSymlinkParentDenied(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "linked")); err != nil {
		t.Skipf("native symlink unavailable: %v", err)
	}
	assertFileLinkedParentDenied(t, root, outside)
}

func assertFileLinkedParentDenied(t *testing.T, root, outside string) {
	t.Helper()
	for _, tool := range []string{"workspace.write", "workspace.patch"} {
		trace := &fileEffectTrace{effect: FileEffect{State: "none"}}
		ctx := context.WithValue(context.Background(), fileEffectKey{}, trace)
		var err error
		if tool == "workspace.write" {
			_, err = workspaceTool(ctx, root, ToolCall{Tool: tool, Path: "linked/new/file"})
		} else {
			_, err = patchWorkspace(ctx, root, []PatchFile{{Path: "linked/new/file", Operation: "create"}})
		}
		if err == nil || trace.effect.State != "none" {
			t.Fatalf("link accepted: %s %v %+v", tool, err, trace.effect)
		}
	}
	if _, err := os.Stat(filepath.Join(outside, "new")); !os.IsNotExist(err) {
		t.Fatal("outside parent created")
	}
}

func TestFileOwnerConfirmLostFailurePublication(t *testing.T) {
	s, call, workspace := fileEffectFixture(t)
	call.Path = "existing"
	if err := os.WriteFile(filepath.Join(workspace, call.Path), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	// Crash window after the executor returned and before primary receipt publish.
	if _, err := s.db.Exec(`CREATE TRIGGER lose_file_result BEFORE UPDATE ON studio_tool_calls BEGIN SELECT RAISE(ABORT,'lost receipt publish'); END`); err != nil {
		t.Fatal(err)
	}
	if r, err := s.DispatchTool(context.Background(), call); err == nil || r.Status != ToolEffectUnknown {
		t.Fatalf("lost publication: %+v %v", r, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER lose_file_result`); err != nil {
		t.Fatal(err)
	}
	assertFileConfirmation(t, s, call)
}

func assertFileConfirmation(t *testing.T, s *Store, call ToolCall) {
	t.Helper()
	ctx := context.Background()
	var original []byte
	if err := s.db.QueryRow(`SELECT receipt FROM studio_tool_calls WHERE run_id=? AND call_id=?`, call.Run, call.ID).Scan(&original); err != nil {
		t.Fatal(err)
	}
	s.Shutdown()
	s, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	c := ConfirmFileToolCommand{Lane: call.Lane, Run: call.Run, Call: call.ID, OriginalDigest: sha256.Sum256(original)}
	changed := s.AvailabilityChanges()
	for i := 0; i < 2; i++ {
		r, err := s.ConfirmFileTool(ctx, c)
		if err != nil || r.Status != ToolFailed {
			t.Fatalf("confirm: %+v %v", r, err)
		}
	}
	select {
	case <-changed:
	default:
		t.Fatal("confirmed file outcome did not wake the same Run's capacity wait")
	}
	var preserved []byte
	if err := s.db.QueryRow(`SELECT receipt FROM studio_tool_calls WHERE run_id=? AND call_id=?`, call.Run, call.ID).Scan(&preserved); err != nil || !bytes.Equal(original, preserved) {
		t.Fatal("original receipt changed", err)
	}
	assertConfirmedReplay(t, s, call, c.OriginalDigest)
	c.OriginalDigest[0] ^= 1
	if _, err := s.ConfirmFileTool(ctx, c); !errors.Is(err, ErrConflict) {
		t.Fatal("wrong receipt accepted", err)
	}
}

func assertConfirmedReplay(t *testing.T, s *Store, call ToolCall, originalDigest [32]byte) {
	t.Helper()
	ctx := context.Background()
	r, err := s.DispatchTool(ctx, call)
	if err != nil || r.Status != ToolFailed {
		t.Fatalf("dispatch projection: %+v %v", r, err)
	}
	r, err = s.nativeToolReceipt(ctx, call.Run, call)
	if err != nil || r.Status != ToolFailed {
		t.Fatalf("native projection: %+v %v", r, err)
	}
	if err := s.nativeEffectFence(ctx, call.Lane, call.Run, InvocationResult{}); err != nil {
		t.Fatalf("resume fence stayed blocked: %v", err)
	}
	if err := s.persistFileResult(ctx, call, r, nil, false); err != nil {
		t.Fatal(err)
	}
	q, err := s.FileToolRecovery(ctx, call.Lane, call.Run, call.ID)
	if err != nil || !q.Confirmed || !q.ExecutorReturned || q.Original.Status != ToolEffectUnknown || q.OriginalDigest != originalDigest {
		t.Fatalf("recovery evidence: %+v %v", q, err)
	}
}

func TestFileMissingOrInterruptedEvidenceStaysUnknown(t *testing.T) {
	for _, phase := range []string{"", "mkdir_started", "directory_created", "file_started"} {
		t.Run(phase, func(t *testing.T) {
			s, call, workspace := fileEffectFixture(t)
			raw, _ := json.Marshal(call)
			digest := sha256.Sum256(raw)
			original, _ := json.Marshal(ToolResult{Run: call.Run, Invocation: call.Invocation, Call: call.ID, Status: ToolEffectUnknown, Error: "statat missing parent"})
			if _, err := s.db.Exec(`INSERT INTO studio_tool_calls VALUES(?,?,?,?,NULL)`, call.Run, call.ID, digest[:], original); err != nil {
				t.Fatal(err)
			}
			if phase != "" {
				m, _ := s.Manifest(context.Background(), call.Lane, call.Run)
				ctx, err := s.fileExecutionContext(context.Background(), m, call, raw)
				if err != nil {
					t.Fatal(err)
				}
				if err := fileBoundary(ctx, phase, call.Path); err != nil {
					t.Fatal(err)
				}
			}
			if phase == "file_started" {
				if err := os.MkdirAll(filepath.Join(workspace, "nested/parent"), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(workspace, call.Path), []byte("partial"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			s.Shutdown()
			s, err := OpenStore(context.Background(), s.db)
			if err != nil {
				t.Fatal(err)
			}
			_, err = s.ConfirmFileTool(context.Background(), ConfirmFileToolCommand{Lane: call.Lane, Run: call.Run, Call: call.ID, OriginalDigest: sha256.Sum256(original)})
			if !errors.Is(err, ErrFileEvidenceMissing) {
				t.Fatalf("incomplete evidence accepted: %v", err)
			}
			r, err := s.DispatchTool(context.Background(), call)
			if err != nil || r.Status != ToolEffectUnknown {
				t.Fatalf("unknown replay: %+v %v", r, err)
			}
			if err := s.nativeEffectFence(context.Background(), call.Lane, call.Run, InvocationResult{}); err == nil {
				t.Fatal("unknown fence released")
			}
		})
	}
}
