package studio

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
)

func worktreeGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s: %v", args, out, err)
	}
	return string(out)
}

func worktreeFixture(t *testing.T) (WorktreeCommand, WorktreeLeasePort) {
	t.Helper()
	repo := candidateTempDir(t)
	worktreeGit(t, repo, "init", "-q")
	if err := os.WriteFile(filepath.Join(repo, "source.txt"), []byte("base"), 0600); err != nil {
		t.Fatal(err)
	}
	worktreeGit(t, repo, "add", "source.txt")
	worktreeGit(t, repo, "-c", "user.name=fixture", "-c", "user.email=fixture@localhost", "-c", "core.hooksPath=", "commit", "-qm", "base")
	base := worktreeGit(t, repo, "rev-parse", "HEAD")
	c := WorktreeCommand{GitRepository: repo, Root: candidateTempDir(t), BaseCommit: base[:len(base)-1], Origin: WorktreeOrigin{Project: "p", Goal: "g", Task: "a", WorkUnit: "implement", RunID: "run-a", Epoch: 1, ClaimToken: "token-a"}}
	port := WorktreeLeasePort{Validate: func(context.Context, WorktreeOrigin, string) error { return nil }}
	return c, port
}

func TestWorktreeIsolationAndReopen(t *testing.T) {
	c, port := worktreeFixture(t)
	ctx := context.Background()
	a, err := AllocateWorktree(ctx, c, port)
	if err != nil {
		t.Fatal(err)
	}
	bCommand := c
	bCommand.Origin.Task, bCommand.Origin.RunID = "b", "run-b"
	b, err := AllocateWorktree(ctx, bCommand, port)
	if err != nil {
		t.Fatal(err)
	}
	if a.Path == b.Path || a.WorktreeBranchRef == b.WorktreeBranchRef || a.BaseCommit != c.BaseCommit {
		t.Fatal("allocation identity mixed")
	}
	for path, text := range map[string]string{a.Path: "task-a", b.Path: "task-b"} {
		if err = os.WriteFile(filepath.Join(path, "source.txt"), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	reopened, err := AllocateWorktree(ctx, c, port)
	if err != nil || reopened != a {
		t.Fatalf("reopen: %+v %v", reopened, err)
	}
	for path, want := range map[string]string{a.Path: "task-a", b.Path: "task-b", c.GitRepository: "base"} {
		got, err := os.ReadFile(filepath.Join(path, "source.txt"))
		if err != nil || string(got) != want {
			t.Fatalf("isolation %s: %s %v", path, got, err)
		}
	}
}

func TestWorktreeContentIdentityDetectsWorkspaceAndHeadChanges(t *testing.T) {
	c, port := worktreeFixture(t)
	ctx := context.Background()
	w, err := AllocateWorktree(ctx, c, port)
	if err != nil {
		t.Fatal(err)
	}
	original, err := ObserveWorktreeContentIdentity(ctx, w)
	if err != nil || original == ([32]byte{}) {
		t.Fatal(original, err)
	}
	if err = os.WriteFile(filepath.Join(w.Path, "partial.txt"), []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	dirty, err := ObserveWorktreeContentIdentity(ctx, w)
	if err != nil || dirty == original {
		t.Fatal("untracked content change not detected", dirty, err)
	}
	if err = os.WriteFile(filepath.Join(w.Path, "source.txt"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	changed, err := ObserveWorktreeContentIdentity(ctx, w)
	if err != nil || changed == dirty {
		t.Fatal("tracked content change not detected", changed, err)
	}
	worktreeGit(t, w.Path, "add", "--all")
	worktreeGit(t, w.Path, "-c", "user.name=fixture", "-c", "user.email=fixture@localhost", "-c", "core.hooksPath=", "commit", "-qm", "advance")
	advanced, err := ObserveWorktreeContentIdentity(ctx, w)
	if err != nil || advanced == changed {
		t.Fatal("HEAD change not detected", advanced, err)
	}
}

func TestWorktreeForeignAndIncompleteAllocation(t *testing.T) {
	for _, state := range []string{"foreign", "intent-only", "git-without-receipt"} {
		t.Run(state, func(t *testing.T) {
			c, port := worktreeFixture(t)
			ctx := context.Background()
			r, slot, err := planWorktree(ctx, c)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.Mkdir(slot, 0700); err != nil {
				t.Fatal(err)
			}
			marker := filepath.Join(slot, "user-file")
			if err = os.WriteFile(marker, []byte("preserve"), 0600); err != nil {
				t.Fatal(err)
			}
			if state != "foreign" {
				if err = writeWorktreeRecord(filepath.Join(slot, "intent.json"), r); err != nil {
					t.Fatal(err)
				}
			}
			if state == "git-without-receipt" {
				worktreeGit(t, c.GitRepository, "worktree", "add", "--lock", "--reason", r.Owner, "-b", r.WorktreeBranchRef[len("refs/heads/"):], r.Path, r.BaseCommit)
			}
			if _, err = AllocateWorktree(ctx, c, port); err == nil {
				t.Fatal("unreceipted directory adopted")
			}
			data, err := os.ReadFile(marker)
			if err != nil || string(data) != "preserve" {
				t.Fatal("foreign data changed", err)
			}
		})
	}
}

func TestWorktreeConcurrentAllocationAndClaimMismatch(t *testing.T) {
	c, port := worktreeFixture(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	results := make(chan WorktreeReceipt, 2)
	for range 2 {
		wg.Go(func() {
			if r, err := AllocateWorktree(ctx, c, port); err == nil {
				results <- r
			}
		})
	}
	wg.Wait()
	close(results)
	var receipt WorktreeReceipt
	for r := range results {
		if receipt.Path != "" && receipt != r {
			t.Fatal("duplicate ownership")
		}
		receipt = r
	}
	if receipt.Path == "" {
		t.Fatal("no allocation succeeded")
	}
	c.Origin.ClaimToken = "other-token"
	if _, err := AllocateWorktree(ctx, c, port); !errors.Is(err, ErrConflict) {
		t.Fatal("claim replacement accepted", err)
	}
	c.Origin.RunID = "next-run"
	next, err := AllocateWorktree(ctx, c, port)
	if err != nil || next.Path == receipt.Path {
		t.Fatal("new Run reused old workspace", err)
	}
}

func TestWorktreeReopenRejectsReplacementAndPreservesUntracked(t *testing.T) {
	c, port := worktreeFixture(t)
	ctx := context.Background()
	receipt, err := AllocateWorktree(ctx, c, port)
	if err != nil {
		t.Fatal(err)
	}
	untracked := filepath.Join(receipt.Path, "untracked.txt")
	if err = os.WriteFile(untracked, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = AllocateWorktree(ctx, c, port); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(untracked); err != nil || string(data) != "keep" {
		t.Fatal("untracked lost", err)
	}
	// Moving the owned checkout aside does not grant ownership of its replacement.
	if err = os.Rename(receipt.Path, receipt.Path+"-moved"); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(receipt.Path, 0700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(receipt.Path, "user-file")
	if err = os.WriteFile(marker, []byte("foreign"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = AllocateWorktree(ctx, c, port); err == nil {
		t.Fatal("replacement accepted")
	}
	if data, err := os.ReadFile(marker); err != nil || string(data) != "foreign" {
		t.Fatal("replacement changed", err)
	}
}

func TestWorktreeIgnoresInheritedGitDirectory(t *testing.T) {
	c, port := worktreeFixture(t)
	t.Setenv("GIT_DIR", filepath.Join(t.TempDir(), "not-a-repository"))
	t.Setenv("GIT_WORK_TREE", t.TempDir())
	t.Setenv("GIT_INDEX_FILE", filepath.Join(t.TempDir(), "foreign-index"))
	if _, err := AllocateWorktree(context.Background(), c, port); err != nil {
		t.Fatal(err)
	}
}

func TestWorktreeRequiresLeaseAndOwnership(t *testing.T) {
	c, port := worktreeFixture(t)
	ctx := context.Background()
	denied := errors.New("lease denied")
	if _, err := AllocateWorktree(ctx, c, WorktreeLeasePort{}); err == nil {
		t.Fatal("missing lease accepted")
	}
	if _, err := AllocateWorktree(ctx, c, WorktreeLeasePort{Validate: func(context.Context, WorktreeOrigin, string) error { return denied }}); !errors.Is(err, denied) {
		t.Fatal(err)
	}
	a, err := AllocateWorktree(ctx, c, port)
	if err != nil {
		t.Fatal(err)
	}
	// A branch switch is not silently repaired, even if the directory was owned.
	worktreeGit(t, a.Path, "checkout", "--detach", "-q")
	if _, err = AllocateWorktree(ctx, c, port); err == nil {
		t.Fatal("foreign checkout accepted")
	}
	if got := worktreeGit(t, a.Path, "rev-parse", "--abbrev-ref", "HEAD"); got != "HEAD\n" {
		t.Fatal("checkout overwritten")
	}
}
