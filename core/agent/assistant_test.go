package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func newAssistantLoop(t *testing.T, folder string) *loop {
	a := &Assistant{Policy: AssistantPolicy{Mode: "sandbox", Folders: []string{folder}}, UndoDir: filepath.Join(t.TempDir(), "undo")}
	if err := prepareAssistant(a); err != nil {
		t.Fatal(err)
	}
	return &loop{spec: Spec{Role: "assistant", Assistant: a}}
}

func assistantTool(t *testing.T, l *loop, name string, args any, want string) string {
	data, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	_, out, err := l.assistantCall(context.Background(), call(name, string(data)))
	if err != nil || !strings.Contains(out, want) {
		t.Fatalf("%s: %s, %v; want %s", name, out, err, want)
	}
	return out
}

func assistantDisk(t *testing.T, path, text string) {
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func assistantContents(t *testing.T, path, want string) {
	data, err := os.ReadFile(path)
	if err != nil || string(data) != want {
		t.Fatalf("%s: %q %v; want %q", path, data, err, want)
	}
}

func TestAssistantFileTools(t *testing.T) {
	t.Parallel()
	t.Run("ordinary files and undo", testAssistantWrites)
	t.Run("outside reads and policy", testAssistantReads)
	t.Run("directory links", testAssistantLinks)
	t.Run("changed parent on undo", testAssistantUndoLink)
	t.Run("invalid and large", testAssistantInvalid)
}

func testAssistantWrites(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	l := newAssistantLoop(t, dir)
	fresh, edit, gone, later := filepath.Join(dir, "fresh"), filepath.Join(dir, "edit"), filepath.Join(dir, "gone"), filepath.Join(dir, "later")
	assistantDisk(t, edit, "original")
	assistantDisk(t, gone, "deleted")
	assistantDisk(t, later, "before")
	assistantTool(t, l, "write_file", map[string]any{"path": fresh, "content": "new"}, "ok")
	assistantTool(t, l, "write_file", map[string]any{"path": fresh, "content": "newer"}, "ok")
	assistantTool(t, l, "edit_file", map[string]any{"path": edit, "old": "original", "new": "edited"}, "ok")
	assistantTool(t, l, "delete_file", map[string]any{"path": gone}, "ok")
	assistantTool(t, l, "write_file", map[string]any{"path": later, "content": "assistant"}, "ok")
	files, err := assistantIndex(l.spec.Assistant.UndoDir)
	if err != nil || len(files) != 4 || files[0].Path != fresh || files[1].Path != edit || files[2].Path != gone {
		t.Fatal(files, err)
	}
	for _, file := range files {
		if file.Root != dir {
			t.Fatal(file)
		}
	}
	cycle := filepath.Join(dir, "cycle")
	assistantTool(t, l, "write_file", map[string]any{"path": cycle, "content": "temporary"}, "ok")
	assistantTool(t, l, "delete_file", map[string]any{"path": cycle}, "ok")
	assistantContents(t, fresh, "newer")
	assistantContents(t, edit, "edited")
	assistantDisk(t, later, "user changed")
	skipped, err := RestoreAssistantTurn(l.spec.Assistant.UndoDir)
	if err != nil || len(skipped) != 1 || skipped[0] != later {
		t.Fatal(skipped, err)
	}
	if _, err := os.Stat(fresh); !os.IsNotExist(err) {
		t.Fatal("new file not removed", err)
	}
	assistantContents(t, edit, "original")
	assistantContents(t, gone, "deleted")
	assistantContents(t, later, "user changed")
	if _, err := os.Stat(l.spec.Assistant.UndoDir); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if _, err := RestoreAssistantTurn(l.spec.Assistant.UndoDir); !os.IsNotExist(err) {
		t.Fatal("second undo", err)
	}
}

func testAssistantReads(t *testing.T) {
	t.Parallel()
	dir, outside := t.TempDir(), t.TempDir()
	l := newAssistantLoop(t, dir)
	local, remote := filepath.Join(dir, "local.txt"), filepath.Join(outside, "remote.txt")
	assistantDisk(t, local, "local needle")
	assistantDisk(t, remote, "remote needle")
	assistantTool(t, l, "read_file", map[string]any{"path": local}, "local needle")
	if l.tainted {
		t.Fatal("local read tainted turn")
	}
	assistantTool(t, l, "read_file", map[string]any{"path": remote}, "remote needle")
	if !l.tainted {
		t.Fatal("outside read did not taint")
	}
	assistantTool(t, l, "list_dir", map[string]any{"path": outside}, "remote.txt")
	assistantTool(t, l, "search", map[string]any{"path": outside, "pattern": "needle", "glob": "*.txt"}, "remote.txt:1:remote needle")
	assistantTool(t, l, "write_file", map[string]any{"path": local, "content": "bad"}, "tool_denied")
	assistantContents(t, local, "local needle")
	l = newAssistantLoop(t, dir)
	target := filepath.Join(outside, "new")
	assistantTool(t, l, "write_file", map[string]any{"path": target, "content": "bad"}, "tool_denied: 승인이 필요하다(승인 경로 없음)")
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	l.spec.Assistant.Policy.Mode = "unrestricted"
	assistantTool(t, l, "write_file", map[string]any{"path": target, "content": "allowed"}, "ok")
	assistantContents(t, target, "allowed")
	skipped, err := RestoreAssistantTurn(l.spec.Assistant.UndoDir)
	if err != nil || len(skipped) != 0 {
		t.Fatal(skipped, err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func testAssistantLinks(t *testing.T) {
	t.Parallel()
	parent, actual, outside := t.TempDir(), t.TempDir(), t.TempDir()
	alias := filepath.Join(parent, "alias")
	toolDirectoryLink(t, actual, alias)
	nested := filepath.Join(actual, "outside")
	toolDirectoryLink(t, outside, nested)
	assistantDisk(t, filepath.Join(actual, "local"), "inside")
	assistantDisk(t, filepath.Join(outside, "remote"), "outside")
	l := newAssistantLoop(t, alias)
	if l.spec.Assistant.Policy.Folders[0] != actual {
		t.Fatal(l.spec.Assistant.Policy)
	}
	assistantTool(t, l, "read_file", map[string]any{"path": filepath.Join(alias, "local")}, "inside")
	if l.tainted {
		t.Fatal("folder alias read tainted")
	}
	target := filepath.Join(alias, "new")
	assistantTool(t, l, "write_file", map[string]any{"path": target, "content": "created"}, "ok")
	assistantTool(t, l, "write_file", map[string]any{"path": filepath.Join(alias, "outside", "new"), "content": "bad"}, "tool_denied")
	if _, err := os.Stat(filepath.Join(outside, "new")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	files, err := assistantIndex(l.spec.Assistant.UndoDir)
	if err != nil || len(files) != 1 || files[0].Root != actual || files[0].Path != filepath.Join(actual, "new") {
		t.Fatal(files, err)
	}
	skipped, err := RestoreAssistantTurn(l.spec.Assistant.UndoDir)
	if err != nil || len(skipped) != 0 {
		t.Fatal(skipped, err)
	}
	if _, err := os.Stat(filepath.Join(actual, "new")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	assistantTool(t, l, "read_file", map[string]any{"path": filepath.Join(alias, "outside", "remote")}, "outside")
	if !l.tainted {
		t.Fatal("nested outside alias did not taint")
	}
}

func testAssistantUndoLink(t *testing.T) {
	t.Parallel()
	dir, outside := t.TempDir(), t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(sub, "file")
	assistantDisk(t, path, "before")
	l := newAssistantLoop(t, dir)
	assistantTool(t, l, "write_file", map[string]any{"path": path, "content": "after"}, "ok")
	if err := os.RemoveAll(sub); err != nil {
		t.Fatal(err)
	}
	assistantDisk(t, filepath.Join(outside, "file"), "after")
	toolDirectoryLink(t, outside, sub)
	skipped, err := RestoreAssistantTurn(l.spec.Assistant.UndoDir)
	if err != nil || len(skipped) != 1 || skipped[0] != path {
		t.Fatal(skipped, err)
	}
	assistantContents(t, filepath.Join(outside, "file"), "after")
}

func testAssistantInvalid(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	l := newAssistantLoop(t, dir)
	assistantTool(t, l, "read_file", map[string]any{"path": "relative"}, "tool_error")
	assistantTool(t, l, "read_file", map[string]any{"path": dir, "limit": 2001}, "tool_error")
	assistantTool(t, l, "write_file", map[string]any{"path": dir, "content": "bad"}, "tool_error")
	assistantTool(t, l, "write_file", map[string]any{"path": dir}, "missing argument")
	assistantTool(t, l, "reply", map[string]any{"text": "hi", "draft_action": map[string]any{}}, "tool_error")
	path := filepath.Join(dir, "file")
	assistantDisk(t, path, "two two")
	assistantTool(t, l, "edit_file", map[string]any{"path": path, "old": "two", "new": "x"}, "tool_error")
	assistantContents(t, path, "two two")
	large := filepath.Join(dir, "large")
	file, err := os.Create(large)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate((100 << 20) + 1); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	assistantTool(t, l, "delete_file", map[string]any{"path": large}, "tool_denied")
	assistantDisk(t, filepath.Join(dir, "binary"), "needle\x00")
	out := assistantTool(t, l, "search", map[string]any{"path": dir, "pattern": "needle"}, "")
	if strings.Contains(out, "binary") || strings.Contains(out, "large") {
		t.Fatal(out)
	}
	if _, err := os.Stat(l.spec.Assistant.UndoDir); !os.IsNotExist(err) {
		t.Fatal("invalid actions made undo records", err)
	}
}

func TestAssistantEmptySearchBoundary(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	data, _ := json.Marshal(map[string]any{"path": dir, "pattern": "absent"})
	s, p := testSpec(t, response(call("search", string(data))), response(call("reply", `{"text":"none"}`)))
	s.Role, s.Worktree = "assistant", ""
	s.RoleContracts = filepath.Join("..", "..", "roles")
	s.Assistant = &Assistant{Policy: AssistantPolicy{Mode: "sandbox", Folders: []string{dir}}}
	result, err := Run(context.Background(), s)
	if err != nil || result.Kind != "reply" || len(p.requests) != 2 {
		t.Fatal(result.Kind, err, len(p.requests))
	}
	items := p.requests[1].Items
	last := items[len(items)-1]
	if last.Kind != "function_call_output" || last.CallID != "search" || last.Output != "" {
		t.Fatal(last)
	}
}

func TestAssistantFileFailures(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	l := newAssistantLoop(t, dir)
	target := filepath.Join(dir, "target")
	assistantDisk(t, target, "before")
	blocked := filepath.Join(t.TempDir(), "not-a-directory")
	assistantDisk(t, blocked, "blocked")
	l.spec.Assistant.UndoDir = blocked
	assistantTool(t, l, "write_file", map[string]any{"path": target, "content": "after"}, "tool_error")
	assistantContents(t, target, "before")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	data, _ := json.Marshal(map[string]any{"path": target, "content": "after"})
	_, _, err := l.assistantCall(ctx, call("write_file", string(data)))
	if err != context.Canceled {
		t.Fatal(err)
	}
	assistantContents(t, target, "before")
}

func TestAssistantCheckpointNoWorktree(t *testing.T) {
	t.Parallel()
	s, p := testSpec(t, deltaResponse(`{"notes":["kept"]}`), response(call("reply", `{"text":"done"}`)))
	s.Role, s.Worktree, s.BaseCommit = "assistant", "", ""
	s.RoleContracts = filepath.Join("..", "..", "roles")
	s.ContextTokens = 10000
	s.Assistant = &Assistant{Policy: AssistantPolicy{Mode: "sandbox"}}
	s.Prior = &Conversation{CharsPerToken: 2.4, Items: []codex.Item{
		{Kind: "message", Role: "user", Text: "packet"},
		{Kind: "function_call", CallID: "old", Name: "read_file", Arguments: `{"path":"unused"}`},
		{Kind: "function_call_output", CallID: "old", Output: strings.Repeat("x", 14000)},
		{Kind: "message", Role: "assistant", Text: "latest"},
	}}
	result, err := Run(context.Background(), s)
	if err != nil || result.Kind != "reply" || len(p.requests) != 2 {
		t.Fatal(result.Kind, err, len(p.requests))
	}
	if p.requests[0].Instructions != CheckpointInstructions {
		t.Fatal("no compaction")
	}
	if !checkpointMessage(p.requests[1].Items[1]) {
		t.Fatal("no checkpoint")
	}
	changed, err := checkpointChangedFiles(context.Background(), s)
	if err != nil || changed == nil || len(changed) != 0 {
		t.Fatal(changed, err)
	}
	if strings.Contains(p.requests[1].Instructions, "relative to the assigned worktree") || !strings.Contains(p.requests[1].Instructions, "All paths must be absolute PC paths") {
		t.Fatal("wrong tool contract")
	}
}
