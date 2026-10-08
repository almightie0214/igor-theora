package gitops

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitTest(t *testing.T, dir string, args ...string) string {
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=Test", "-c", "user.email=test@local", "-c", "commit.gpgsign=false"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func put(t *testing.T, dir, name, data string) {
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func repository(t *testing.T) (*Repo, string, string) {
	dir := t.TempDir()
	gitTest(t, dir, "init", "-b", "main")
	gitTest(t, dir, "config", "core.autocrlf", "false")
	put(t, dir, ".gitignore", ".theora/\nignored\n")
	put(t, dir, "file", "base\n")
	gitTest(t, dir, "add", "-A")
	gitTest(t, dir, "commit", "-m", "initial")
	r, err := Open(context.Background(), dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	return r, dir, gitTest(t, dir, "rev-parse", "HEAD")
}

func taskTree(t *testing.T, r *Repo, dir, base string) string {
	path := filepath.Join(dir, ".theora", "worktrees", "g--t--a1")
	if err := r.AddWorktree(context.Background(), path, "theora/g/t/a1", base); err != nil {
		t.Fatal(err)
	}
	return path
}

func capture(t *testing.T, r *Repo, path string, round int) string {
	commit, err := r.Capture(context.Background(), path, Message{Summary: "implement task", Task: "g/t", Attempt: 1, Round: round})
	if err != nil {
		t.Fatal(err)
	}
	return commit
}

func TestOpenRejectsBareLinkedAndWrongBranch(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	bare := t.TempDir()
	gitTest(t, bare, "init", "--bare")
	linked := taskTree(t, r, dir, base)
	for _, tc := range []struct{ path, branch string }{{bare, "main"}, {linked, "main"}, {dir, "absent"}, {filepath.Join(dir, ".git"), "main"}} {
		if _, err := Open(context.Background(), tc.path, tc.branch); err == nil {
			t.Errorf("accepted %s %s", tc.path, tc.branch)
		}
	}
}

func TestCaptureCommitsOnlyTrackedChanges(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	path := taskTree(t, r, dir, base)
	put(t, path, "ignored", "omit\n")
	put(t, path, "new file", "include\n")
	first := capture(t, r, path, 1)
	if got := gitTest(t, path, "ls-tree", "--name-only", first); strings.Contains(got, "ignored") || !strings.Contains(got, "new file") {
		t.Fatal(got)
	}
	if _, err := r.Capture(context.Background(), path, Message{Summary: "empty", Task: "g/t", Attempt: 1, Round: 2}); !errors.Is(err, ErrNothingToCommit) {
		t.Fatal(err)
	}
	put(t, path, "file", "second\n")
	second := capture(t, r, path, 2)
	if got := gitTest(t, path, "rev-parse", second+"^"); got != first {
		t.Fatal(got)
	}
	if got := gitTest(t, path, "show", "-s", "--format=%B", second); got != "implement task\n\nTask: g/t\nAttempt: 1\nRound: 2" {
		t.Fatal(got)
	}
}

func TestSalvageIncludesUntrackedAndLeavesIndexUntouched(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	path := taskTree(t, r, dir, base)
	put(t, path, "file", "staged\n")
	gitTest(t, path, "add", "file")
	index := gitTest(t, path, "rev-parse", "--path-format=absolute", "--git-path", "index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	put(t, path, "file", "unstaged\n")
	put(t, path, "extra", "untracked\n")
	large := strings.Repeat("large untracked line\n", 32*1024)
	put(t, path, "large", large)
	put(t, path, "ignored", "omit\n")
	patch := filepath.Join(dir, ".theora", "salvage", "task.patch")
	n, err := r.Salvage(context.Background(), path, base, patch)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(patch)
	if err != nil {
		t.Fatal(err)
	}
	if n != len(data) || !bytes.Contains(data, []byte("+untracked")) || !bytes.Contains(data, []byte("+unstaged")) || bytes.Contains(data, []byte("omit")) {
		t.Fatalf("%d: %s", n, data)
	}
	after, err := os.ReadFile(index)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("index changed: %v", err)
	}
	gitTest(t, dir, "apply", "--check", patch)
	gitTest(t, dir, "apply", patch)
	got, err := os.ReadFile(filepath.Join(dir, "large"))
	if err != nil || string(got) != large {
		t.Fatalf("large untracked content incomplete: %v (got %d bytes, want %d)", err, len(got), len(large))
	}
}

func TestMergeFastForwardAndNoFF(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	path := taskTree(t, r, dir, base)
	put(t, path, "candidate", "candidate\n")
	candidate := capture(t, r, path, 1)
	integration, err := r.PrepareIntegration(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	merged, err := r.Merge(context.Background(), integration, base, candidate)
	if err != nil || merged != candidate {
		t.Fatalf("%s %v", merged, err)
	}
	put(t, dir, "main-file", "main\n")
	gitTest(t, dir, "add", "main-file")
	gitTest(t, dir, "commit", "-m", "advance")
	head := gitTest(t, dir, "rev-parse", "HEAD")
	merged, err = r.Merge(context.Background(), integration, head, candidate)
	if err != nil {
		t.Fatal(err)
	}
	if parents := gitTest(t, integration, "show", "-s", "--format=%P", merged); parents != head+" "+candidate {
		t.Fatal(parents)
	}
	if got := gitTest(t, dir, "rev-parse", "HEAD"); got != head {
		t.Fatal("merge advanced main")
	}
}

func TestMergeConflictAbortsCleanly(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	path := taskTree(t, r, dir, base)
	put(t, path, "file", "candidate\n")
	candidate := capture(t, r, path, 1)
	put(t, dir, "file", "main\n")
	gitTest(t, dir, "add", "file")
	gitTest(t, dir, "commit", "-m", "advance")
	head := gitTest(t, dir, "rev-parse", "HEAD")
	integration, err := r.PrepareIntegration(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.Merge(context.Background(), integration, head, candidate)
	var conflict *ErrMergeConflict
	if !errors.As(err, &conflict) || strings.Join(conflict.Files, ",") != "file" {
		t.Fatalf("%+v", err)
	}
	if got := gitTest(t, integration, "status", "--porcelain"); got != "" {
		t.Fatal(got)
	}
	if got := gitTest(t, integration, "rev-parse", "HEAD"); got != head {
		t.Fatal(got)
	}
}

func TestUpdateBranchCAS(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	path := taskTree(t, r, dir, base)
	put(t, path, "new", "candidate\n")
	candidate := capture(t, r, path, 1)
	gitTest(t, dir, "checkout", "--detach")
	err := r.UpdateBranch(context.Background(), candidate, candidate)
	var moved *ErrBranchMoved
	if !errors.As(err, &moved) || moved.Actual != base {
		t.Fatalf("%+v", err)
	}
	if got := gitTest(t, dir, "rev-parse", "main"); got != base {
		t.Fatal(got)
	}
	if err := r.UpdateBranch(context.Background(), candidate, base); err != nil {
		t.Fatal(err)
	}
	if got := gitTest(t, dir, "rev-parse", "main"); got != candidate {
		t.Fatal(got)
	}
	// An otherwise valid fast-forward still fails at Git's CAS when another
	// update has already advanced the branch beyond our expected head.
	err = r.UpdateBranch(context.Background(), candidate, base)
	if !errors.As(err, &moved) || moved.Actual != candidate {
		t.Fatalf("stale expected head accepted: %v", err)
	}
	if err := r.UpdateBranch(context.Background(), base, candidate); err == nil {
		t.Fatal("accepted branch rewind")
	}
	if got := gitTest(t, dir, "rev-parse", "main"); got != candidate {
		t.Fatal(got)
	}
}

func TestPrimaryCheckoutLocatesDirtyTree(t *testing.T) {
	t.Parallel()
	r, dir, _ := repository(t)
	for _, file := range []string{"untracked", "file"} {
		put(t, dir, file, "change\n")
		path, checked, err := r.PrimaryCheckout(context.Background())
		if err != nil || !checked || !samePath(path, dir) {
			t.Fatalf("%s %v %v", path, checked, err)
		}
	}
}
