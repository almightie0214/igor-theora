package agent

import (
	"path/filepath"
	"strings"
	"testing"
)

func diffSpec(t *testing.T) Spec {
	s := Spec{Role: "implementer", Worktree: t.TempDir()}
	toolGit(t, s.Worktree, "init", "-q")
	for _, body := range []string{"base\n", "allowed\n", "candidate\n"} {
		for _, path := range []string{"file[1].txt", "other.txt"} {
			out, denied := invokeTool(t, s, "write_file", map[string]any{"path": path, "content": body})
			if denied || out != "ok" {
				t.Fatalf("write fixture: %s", out)
			}
		}
		toolGit(t, s.Worktree, "add", ".")
		toolGit(t, s.Worktree, "commit", "-qm", strings.TrimSpace(body))
		id := toolGit(t, s.Worktree, "rev-parse", "HEAD")
		switch body {
		case "base\n":
			s.BaseCommit = id
		case "allowed\n":
			s.DiffBases = []string{id}
		default:
			s.CandidateCommit = id
		}
	}
	s.Role = "reviewer"
	return s
}

func TestDiffToolFromAllowedBase(t *testing.T) {
	t.Parallel()
	s := diffSpec(t)
	out, denied := invokeTool(t, s, "diff", map[string]any{"from": s.DiffBases[0]})
	want := toolGit(t, s.Worktree, "diff", s.DiffBases[0]+".."+s.CandidateCommit, "--") + "\n"
	if denied || out != want || !strings.Contains(out, "-allowed") || strings.Contains(out, "-base") {
		t.Fatalf("allowed diff: %q denied=%v", out, denied)
	}
}

func TestDiffToolRejectsUnlistedFrom(t *testing.T) {
	t.Parallel()
	s := diffSpec(t)
	for _, from := range []string{s.CandidateCommit, "HEAD", s.DiffBases[0][:12], "--stat", "deadbeef"} {
		out, denied := invokeTool(t, s, "diff", map[string]any{"from": from})
		want := "tool_error: diff from must be one of: " + s.BaseCommit + ", " + s.DiffBases[0]
		if denied || out != want {
			t.Fatalf("from %q: %q denied=%v", from, out, denied)
		}
	}
}

func TestDiffToolPathLimitsFiles(t *testing.T) {
	t.Parallel()
	s := diffSpec(t)
	out, denied := invokeTool(t, s, "diff", map[string]any{"path": "file[1].txt"})
	if denied || !strings.Contains(out, "diff --git a/file[1].txt b/file[1].txt") || !strings.Contains(out, "+candidate") || strings.Contains(out, "other.txt") {
		t.Fatalf("single literal path: %q denied=%v", out, denied)
	}
	out, denied = invokeTool(t, s, "diff", map[string]any{"path": "file[[]1].txt"})
	if denied || out != "" {
		t.Fatalf("wildcard was expanded: %q denied=%v", out, denied)
	}
	toolDirectoryLink(t, t.TempDir(), filepath.Join(s.Worktree, "outside"))
	toolDirectoryLink(t, filepath.Join(s.Worktree, ".git"), filepath.Join(s.Worktree, "alias"))
	for _, path := range []string{"../other.txt", "sub/../other.txt", "/absolute", "C:\\absolute", "sub\\..\\other.txt", ".git/config", ".theora/file", "outside/secret", "alias/config"} {
		out, denied := invokeTool(t, s, "diff", map[string]any{"path": path})
		if !denied || !strings.HasPrefix(out, "tool_denied: ") {
			t.Fatalf("invalid path %q: %q denied=%v", path, out, denied)
		}
	}
}

func TestDiffToolDefaultUnchanged(t *testing.T) {
	t.Parallel()
	s := diffSpec(t)
	want := toolGit(t, s.Worktree, "diff", s.BaseCommit+".."+s.CandidateCommit, "--") + "\n"
	for _, args := range []map[string]any{{}, {"from": s.BaseCommit}, {"from": "", "path": ""}} {
		out, denied := invokeTool(t, s, "diff", args)
		if denied || out != want {
			t.Fatalf("default diff: %q denied=%v", out, denied)
		}
	}
	for _, args := range []map[string]any{{"from": 123}, {"path": []string{"other.txt"}}, {"from": nil}, {"path": nil}} {
		out, denied := invokeTool(t, s, "diff", args)
		if denied || !strings.HasPrefix(out, "tool_error: ") {
			t.Fatalf("invalid arguments: %q denied=%v", out, denied)
		}
	}
}
