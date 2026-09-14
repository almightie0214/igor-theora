package studio

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func incompleteWorktree(t *testing.T, state string) (WorktreeReceipt, WorktreeLeasePort) {
	t.Helper()
	c, lease := worktreeFixture(t)
	r, slot, err := planWorktree(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(slot, 0700); err != nil {
		t.Fatal(err)
	}
	if err = writeWorktreeRecord(filepath.Join(slot, "intent.json"), r); err != nil {
		t.Fatal(err)
	}
	if state == "branch" {
		worktreeGit(t, c.GitRepository, "branch", strings.TrimPrefix(r.WorktreeBranchRef, "refs/heads/"), r.BaseCommit)
	}
	if state == "registered" {
		path, err := worktreeAddPath(r)
		if err != nil {
			t.Fatal(err)
		}
		worktreeGit(t, c.GitRepository, "worktree", "add", "--lock", "--reason", r.Owner, "-b", strings.TrimPrefix(r.WorktreeBranchRef, "refs/heads/"), path, r.BaseCommit)
	}
	return r, lease
}

func TestWorktreeRecoveryRetainsOriginalAllocation(t *testing.T) {
	for _, state := range []string{"intent", "branch", "registered"} {
		t.Run(state, func(t *testing.T) {
			r, lease := incompleteWorktree(t, state)
			intentPath := filepath.Join(filepath.Dir(r.Path), "intent.json")
			before, err := os.ReadFile(intentPath)
			if err != nil {
				t.Fatal(err)
			}
			if state == "registered" {
				if err = os.WriteFile(filepath.Join(r.Path, "source.txt"), []byte("dirty"), 0600); err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(filepath.Join(r.Path, "untracked"), []byte("keep"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			got, err := RecoverWorktreeAllocation(context.Background(), r, lease)
			if err != nil || got.Path != r.Path || got.WorktreeBranchRef != r.WorktreeBranchRef || got.Origin != r.Origin {
				t.Fatal(got, err)
			}
			again, err := RecoverWorktreeAllocation(context.Background(), r, lease)
			if err != nil || again != got {
				t.Fatal("repeated recovery", again, err)
			}
			after, err := os.ReadFile(intentPath)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("intent changed", err)
			}
			if state == "registered" {
				assertRecoveredDirtyFiles(t, r.Path)
			}
			list := worktreeGit(t, r.GitRepository, "worktree", "list", "--porcelain")
			if strings.Count(list, "worktree ") != 2 {
				t.Fatal("duplicate checkout", list)
			}
		})
	}
}

func assertRecoveredDirtyFiles(t *testing.T, path string) {
	t.Helper()
	for name, want := range map[string]string{"source.txt": "dirty", "untracked": "keep"} {
		data, err := os.ReadFile(filepath.Join(path, name))
		if err != nil || string(data) != want {
			t.Fatal("files changed", name, err)
		}
	}
}

func TestWorktreeRecoveryRejectsForeignOrLive(t *testing.T) {
	for _, state := range []string{"live", "foreign-directory", "foreign-lock", "missing-index", "branch-elsewhere", "changed-branch", "changed-intent"} {
		t.Run(state, func(t *testing.T) {
			initial := "branch"
			if state == "foreign-lock" || state == "missing-index" {
				initial = "registered"
			}
			r, lease := incompleteWorktree(t, initial)
			switch state {
			case "live":
				lease.Validate = func(context.Context, WorktreeOrigin, string) error { return ErrConflict }
			case "foreign-directory":
				if err := os.Mkdir(r.Path, 0700); err != nil {
					t.Fatal(err)
				}
			case "foreign-lock", "missing-index":
				gitdir, err := gitPhysicalPath(context.Background(), r.Path, "--absolute-git-dir")
				if err != nil {
					t.Fatal(err)
				}
				if state == "foreign-lock" {
					err = os.WriteFile(filepath.Join(gitdir, "locked"), []byte("someone else"), 0600)
				} else {
					err = os.Remove(filepath.Join(gitdir, "index"))
				}
				if err != nil {
					t.Fatal(err)
				}
			case "branch-elsewhere":
				worktreeGit(t, r.GitRepository, "worktree", "add", filepath.Join(candidateTempDir(t), "elsewhere"), strings.TrimPrefix(r.WorktreeBranchRef, "refs/heads/"))
			case "changed-branch":
				worktreeGit(t, r.GitRepository, "symbolic-ref", r.WorktreeBranchRef, "refs/heads/other")
			case "changed-intent":
				r.Origin.ClaimToken = "foreign"
			}
			if _, err := RecoverWorktreeAllocation(context.Background(), r, lease); err == nil {
				t.Fatal("unsafe allocation recovered")
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(r.Path), "receipt.json")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("receipt created", err)
			}
		})
	}
}
