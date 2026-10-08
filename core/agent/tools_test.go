package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestFileToolPathBoundary(t *testing.T) {
	t.Parallel()
	spec := Spec{Role: "implementer", Worktree: t.TempDir()}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	toolDirectoryLink(t, outside, filepath.Join(spec.Worktree, "outside"))
	if err := os.Mkdir(filepath.Join(spec.Worktree, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	toolDirectoryLink(t, filepath.Join(spec.Worktree, ".git"), filepath.Join(spec.Worktree, "alias"))
	for _, path := range []string{"../secret", filepath.Join(outside, "secret"), "/absolute", "C:\\absolute", "outside/secret", ".git/config", ".theora/x", ".GIT/config", ".THEORA/x", "alias/config", "nested/../file"} {
		for _, name := range []string{"read_file", "write_file", "delete_file", "edit_file", "list_dir"} {
			args := map[string]any{"path": path}
			if name == "write_file" {
				args["content"] = "bad"
			}
			if name == "edit_file" {
				args["old"] = "private"
				args["new"] = "bad"
			}
			out, denied := invokeTool(t, spec, name, args)
			if !denied {
				t.Fatalf("%s %q accepted: %s", name, path, out)
			}
		}
	}
	actual, err := os.ReadFile(filepath.Join(outside, "secret"))
	if err != nil || string(actual) != "private" {
		t.Fatalf("outside changed: %s %v", actual, err)
	}
}

func toolDirectoryLink(t *testing.T, target, link string) {
	if err := os.Symlink(target, link); err == nil {
		return
	}
	// Windows without symlink privilege still supports directory junctions.
	output, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
	if err != nil {
		t.Fatalf("create directory link: %s %v", output, err)
	}
}

func toolGit(t *testing.T, dir string, args ...string) string {
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=Tool Test", "-c", "user.email=tool@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
	data, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s %v", args, data, err)
	}
	return strings.TrimSpace(string(data))
}

func TestReadWriteListSearchAndDiff(t *testing.T) {
	t.Parallel()
	spec := Spec{Role: "implementer", Worktree: t.TempDir()}
	toolGit(t, spec.Worktree, "init", "-q")
	for path, content := range map[string]string{"sub/file.txt": "first\nneedle\nlast\n", "ignore.txt": "needle secret\n", ".gitignore": "ignore.txt\n"} {
		out, denied := invokeTool(t, spec, "write_file", map[string]any{"path": path, "content": content})
		if denied {
			t.Fatal(out)
		}
	}
	out, denied := invokeTool(t, spec, "read_file", map[string]any{"path": "sub/file.txt", "offset": 2, "limit": 1})
	if out != "sub/file.txt: 3 lines, showing 2-2\n2: needle\n" {
		t.Fatalf("read: %q %v", out, denied)
	}
	out, denied = invokeTool(t, spec, "list_dir", map[string]any{"path": "."})
	if denied || !strings.Contains(out, "sub/") || strings.Contains(out, ".git\n") {
		t.Fatalf("list: %q %v", out, denied)
	}
	out, denied = invokeTool(t, spec, "search", map[string]any{"pattern": "needle", "glob": "*.txt"})
	if denied || out != "sub/file.txt:2:needle\n" {
		t.Fatalf("search: %q %v", out, denied)
	}
	toolGit(t, spec.Worktree, "add", ".")
	toolGit(t, spec.Worktree, "add", "-f", "ignore.txt")
	out, denied = invokeTool(t, spec, "search", map[string]any{"pattern": "needle", "glob": "*.txt"})
	if denied || strings.Contains(out, "secret") {
		t.Fatalf("tracked ignored search: %q %v", out, denied)
	}
	toolGit(t, spec.Worktree, "commit", "-qm", "base")
	spec.BaseCommit = toolGit(t, spec.Worktree, "rev-parse", "HEAD")
	out, denied = invokeTool(t, spec, "write_file", map[string]any{"path": "sub/file.txt", "content": "changed\n"})
	if denied {
		t.Fatal(out)
	}
	toolGit(t, spec.Worktree, "add", ".")
	toolGit(t, spec.Worktree, "commit", "-qm", "candidate")
	spec.CandidateCommit = toolGit(t, spec.Worktree, "rev-parse", "HEAD")
	spec.Role = "reviewer"
	out, denied = invokeTool(t, spec, "diff", map[string]any{})
	if denied || !strings.Contains(out, "+changed") || !strings.Contains(out, "-needle") {
		t.Fatalf("diff: %q %v", out, denied)
	}
}

func TestFileToolRejectsBinaryAndBadArguments(t *testing.T) {
	t.Parallel()
	spec := Spec{Role: "implementer", Worktree: t.TempDir()}
	if err := os.WriteFile(filepath.Join(spec.Worktree, "binary"), []byte{'a', 0, 'b'}, 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"read_file", "edit_file"} {
		args := map[string]any{"path": "binary"}
		if name == "edit_file" {
			args["old"] = "a"
			args["new"] = "c"
		}
		out, denied := invokeTool(t, spec, name, args)
		if denied || !strings.Contains(out, "tool_error: binary") {
			t.Fatalf("%s: %q %v", name, out, denied)
		}
	}
	for _, args := range []map[string]any{{"path": "binary", "limit": 2001}, {"path": "binary", "offset": -1}} {
		out, denied := invokeTool(t, spec, "read_file", args)
		if denied || !strings.HasPrefix(out, "tool_error: ") {
			t.Fatal(out)
		}
	}
	out, denied := invokeTool(t, spec, "delete_file", map[string]any{"path": "."})
	if denied || !strings.Contains(out, "tool_error: delete_file requires a regular file") {
		t.Fatal(out)
	}
}

func TestToolOutputTruncationCountsBytes(t *testing.T) {
	t.Parallel()
	data := strings.Repeat("x", 100000)
	out := clipOutput(data, toolOutputLimit)
	marker := out[strings.Index(out, "\n["):]
	kept := len(out) - len(marker)
	if len(out) != toolOutputLimit || marker != fmt.Sprintf("\n[truncated %d bytes]", len(data)-kept) {
		t.Fatalf("len=%d marker=%s", len(out), marker)
	}
	capture := countedOutput{limit: 100}
	_, _ = capture.Write([]byte(data))
	out = capture.result()
	marker = out[strings.Index(out, "\n["):]
	kept = len(out) - len(marker)
	if len(out) != 100 || marker != fmt.Sprintf("\n[truncated %d bytes]", len(data)-kept) {
		t.Fatalf("diff len=%d marker=%s", len(out), marker)
	}
}

func invokeTool(t *testing.T, spec Spec, name string, args any) (string, bool) {
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return executeTool(context.Background(), spec, codex.Item{Name: name, Arguments: string(raw)})
}

func TestEditFileRequiresExactlyOneMatch(t *testing.T) {
	t.Parallel()
	spec := Spec{Role: "implementer", Worktree: t.TempDir()}
	for _, content := range []string{"none", "old old", "old"} {
		if err := os.WriteFile(filepath.Join(spec.Worktree, "file.txt"), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		out, denied := invokeTool(t, spec, "edit_file", map[string]any{"path": "file.txt", "old": "old", "new": "new"})
		if denied || strings.HasPrefix(out, "tool_error: ") != (content != "old") {
			t.Fatalf("content=%q denied=%v output=%s", content, denied, out)
		}
		actual, err := os.ReadFile(filepath.Join(spec.Worktree, "file.txt"))
		if err != nil {
			t.Fatal(err)
		}
		want := content
		if content == "old" {
			want = "new"
		}
		if string(actual) != want {
			t.Fatalf("got %q want %q", actual, want)
		}
	}
}

func TestReviewerHasNoWriteOrRunTools(t *testing.T) {
	t.Parallel()
	spec := Spec{Role: "reviewer", Worktree: t.TempDir()}
	for _, name := range []string{"write_file", "edit_file", "delete_file", "run"} {
		out, _ := invokeTool(t, spec, name, map[string]any{"path": "file.txt", "content": "bad", "argv": []string{"go", "version"}})
		if !strings.Contains(out, "unknown tool") {
			t.Fatalf("%s: %s", name, out)
		}
	}
}

func TestRunToolHonorsAllowlistAndLimits(t *testing.T) {
	t.Parallel()
	spec := Spec{Role: "implementer", Worktree: t.TempDir(), RunAllow: [][]string{{"go"}}}
	out, denied := invokeTool(t, spec, "run", map[string]any{"argv": []string{"go", "version"}})
	if denied || !strings.Contains(out, "go version") {
		t.Fatalf("go version: %q %v", out, denied)
	}
	out, denied = invokeTool(t, spec, "run", map[string]any{"argv": []string{"rm", "-rf"}})
	if !denied {
		t.Fatalf("rm allowed: %s", out)
	}
	spec.RunAllow = [][]string{{os.Args[0], "-test.run=TestToolProcess", "--"}}
	out, denied = invokeTool(t, spec, "run", map[string]any{"argv": append(append([]string{}, spec.RunAllow[0]...), "output")})
	if denied || len(out) > 64<<10 || !strings.Contains(out, "[truncated ") {
		t.Fatalf("output len=%d denied=%v tail=%q", len(out), denied, out[max(0, len(out)-100):])
	}
	spec.Limits.RunTimeout = 100 * time.Millisecond
	out, denied = invokeTool(t, spec, "run", map[string]any{"argv": append(append([]string{}, spec.RunAllow[0]...), "wait")})
	if denied || !strings.Contains(out, "deadline exceeded") {
		t.Fatalf("timeout: %q denied=%v", out, denied)
	}
}

func TestRunToolKeepsExitLineWhenTruncated(t *testing.T) {
	t.Parallel()
	spec := Spec{Role: "implementer", Worktree: t.TempDir(), RunAllow: [][]string{{os.Args[0], "-test.run=TestToolProcess", "--"}}}
	out, denied := invokeTool(t, spec, "run", map[string]any{"argv": append(append([]string{}, spec.RunAllow[0]...), "output")})
	if denied || len(out) > toolOutputLimit {
		t.Fatalf("len=%d denied=%v", len(out), denied)
	}
	if !strings.Contains(out, "\n[truncated ") || !strings.HasSuffix(out, "\n[exit 0]") {
		t.Fatalf("tail=%q", out[max(0, len(out)-120):])
	}
}

func TestToolProcess(t *testing.T) {
	t.Parallel()
	for i, arg := range os.Args {
		if arg != "--" || i+1 >= len(os.Args) {
			continue
		}
		switch os.Args[i+1] {
		case "output":
			_, _ = os.Stdout.WriteString(strings.Repeat("o", 100000))
			_, _ = os.Stderr.WriteString(strings.Repeat("e", 100000))
			os.Exit(0)
		case "tail":
			_, _ = os.Stdout.WriteString("FIRST LINE\n" + strings.Repeat("h", 20000) + strings.Repeat("m", 40000) + strings.Repeat("t", 60000) + "\nLAST LINE\n")
			os.Exit(7)
		case "wait":
			<-time.NewTimer(time.Hour).C
			os.Exit(0)
		}
	}
}
