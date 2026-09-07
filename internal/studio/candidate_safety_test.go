package studio

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCandidateRetainedAfterGCAndWorkspaceChanges(t *testing.T) {
	c, port, implementation := candidateFixture(t, "diverged")
	ctx := context.Background()
	ref, err := PrepareCandidate(ctx, c, port)
	if err != nil {
		t.Fatal(err)
	}
	before, err := ReadCandidate(ctx, c.Workspace.Repository, ref)
	if err != nil {
		t.Fatal(err)
	}
	r, err := AllocateWorktree(ctx, c.Workspace, port)
	if err != nil {
		t.Fatal(err)
	}
	// Only disposable fixture refs are reset: pins must be the GC reachability roots.
	for _, path := range []string{r.Path, implementation.Worktree.Path, c.Workspace.Repository} {
		worktreeGit(t, path, "reset", "--hard", implementation.Worktree.Base)
	}
	worktreeGit(t, c.Workspace.Repository, "reflog", "expire", "--expire=now", "--all")
	worktreeGit(t, c.Workspace.Repository, "gc", "--prune=now")
	candidateWrite(t, r.Path, "source.txt", "later edit")
	after, err := ReadCandidate(ctx, c.Workspace.Repository, ref)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("candidate lost after GC/reopen", err)
	}
	if worktreeGit(t, r.Repository, "show", after.Commit+":source.txt") != "implementation" || worktreeGit(t, r.Repository, "show", after.Head+":target.txt") != "target-only\n" {
		t.Fatal("candidate/head objects lost")
	}
	wrong := ref
	wrong.Digest[0] ^= 1
	if _, err = ReadCandidate(ctx, r.Repository, wrong); err == nil {
		t.Fatal("wrong digest accepted")
	}
	worktreeGit(t, r.Repository, "symbolic-ref", candidateRef(ref), c.TargetRef)
	if _, err = ReadCandidate(ctx, r.Repository, ref); err == nil {
		t.Fatal("symbolic retention pin accepted")
	}
}

func TestCandidateRejectsUnsafePreparation(t *testing.T) {
	for _, kind := range []string{"lease", "stale-head", "wrong-task", "same-run", "strategy", "short-ref", "dirty-workspace", "driver", "own-target", "symbolic-target"} {
		t.Run(kind, func(t *testing.T) {
			c, port, implementation := candidateFixture(t, "diverged")
			repo := c.Workspace.Repository
			head := c.Workspace.Base
			switch kind {
			case "lease":
				port.Validate = func(context.Context, WorktreeOrigin, string) error { return ErrConflict }
			case "stale-head":
				c.Workspace.Base = implementation.Worktree.Base
			case "wrong-task":
				c.Workspace.Origin.Task = "other-task"
			case "same-run":
				c.Workspace.Origin.RunID = implementation.Worktree.Origin.RunID
			case "strategy":
				c.StrategyRevision = "ours"
			case "short-ref":
				c.TargetRef = "HEAD"
			case "dirty-workspace":
				r, err := AllocateWorktree(context.Background(), c.Workspace, port)
				if err != nil {
					t.Fatal(err)
				}
				candidateWrite(t, r.Path, "foreign.txt", "preserve")
			case "symbolic-target":
				worktreeGit(t, repo, "symbolic-ref", "refs/heads/alias", c.TargetRef)
				c.TargetRef = "refs/heads/alias"
			case "own-target":
				r, err := AllocateWorktree(context.Background(), c.Workspace, port)
				if err != nil {
					t.Fatal(err)
				}
				c.TargetRef = r.Branch
			case "driver":
				worktreeGit(t, repo, "config", "merge.custom.driver", "must-not-execute")
			}
			if _, err := PrepareCandidate(context.Background(), c, port); err == nil {
				t.Fatal("unsafe preparation accepted")
			}
			assertCandidateFailureRefs(t, repo, head)
		})
	}
}

func assertCandidateFailureRefs(t *testing.T, repo, head string) {
	t.Helper()
	if strings.TrimSpace(worktreeGit(t, repo, "rev-parse", "HEAD")) != head {
		t.Fatal("target moved on failure")
	}
	if strings.TrimSpace(worktreeGit(t, repo, "for-each-ref", "--format=%(refname)", "refs/studio/candidates/")) != "" {
		t.Fatal("failed preparation retained as candidate")
	}
}

func TestCandidateIncompleteAttemptQuarantined(t *testing.T) {
	c, port, _ := candidateFixture(t, "conflict")
	ctx := context.Background()
	if _, err := PrepareCandidate(ctx, c, port); err == nil {
		t.Fatal("conflict returned valid candidate")
	}
	r, err := AllocateWorktree(ctx, c.Workspace, port)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(worktreeGit(t, r.Path, "rev-parse", "HEAD")) != c.Workspace.Base {
		t.Fatal("conflict advanced candidate checkout")
	}
	_, err = os.Stat(filepath.Join(filepath.Dir(r.Path), "candidate", "receipt.json"))
	if !os.IsNotExist(err) {
		t.Fatal("conflict sealed a receipt", err)
	}
	if _, err = PrepareCandidate(ctx, c, port); err == nil || !strings.Contains(err.Error(), "reconciliation required") {
		t.Fatal("incomplete attempt replayed", err)
	}
}

func TestCandidateReplayBindsIntentAndCheckout(t *testing.T) {
	c, port, _ := candidateFixture(t, "fast-forward")
	ctx := context.Background()
	if _, err := PrepareCandidate(ctx, c, port); err != nil {
		t.Fatal(err)
	}
	other := c
	other.TargetRef = "refs/heads/other-target"
	worktreeGit(t, c.Workspace.Repository, "update-ref", other.TargetRef, c.Workspace.Base)
	if _, err := PrepareCandidate(ctx, other, port); err == nil {
		t.Fatal("changed preparation intent reused")
	}
	r, err := AllocateWorktree(ctx, c.Workspace, port)
	if err != nil {
		t.Fatal(err)
	}
	candidateWrite(t, r.Path, "source.txt", "preserve later edit")
	if _, err = PrepareCandidate(ctx, c, port); err == nil {
		t.Fatal("dirty candidate reused")
	}
	data, err := os.ReadFile(filepath.Join(r.Path, "source.txt"))
	if err != nil || string(data) != "preserve later edit" {
		t.Fatal("dirty candidate overwritten", err)
	}
}
