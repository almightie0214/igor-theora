package studio

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOriginalProjectSwitchesSavedBranch(t *testing.T) {
	c := projectPublishFixture(t, "fast-forward")
	repo := c.SourceGitRepository
	worktreeGit(t, repo, "switch", "-c", "user-branch")
	candidateWrite(t, repo, "user-only.txt", "other committed work")
	candidateCommit(t, repo)
	other := strings.TrimSpace(worktreeGit(t, repo, "rev-parse", "HEAD"))
	candidateWrite(t, repo, "untracked.txt", "keep")
	out, err := ExecuteIntegration(t.Context(), c)
	if err != nil || out.Outcome != "update_acknowledged" {
		t.Fatal(out, err)
	}
	if head := strings.TrimSpace(worktreeGit(t, repo, "symbolic-ref", "HEAD")); head != c.IntegrationGitTarget.BranchRef {
		t.Fatal(head)
	}
	if head := strings.TrimSpace(worktreeGit(t, repo, "rev-parse", "HEAD")); head != c.Admission.Commit {
		t.Fatal(head)
	}
	if head := strings.TrimSpace(worktreeGit(t, repo, "rev-parse", "user-branch")); head != other {
		t.Fatal("changed user branch", head)
	}
	if got, _ := os.ReadFile(filepath.Join(repo, "untracked.txt")); string(got) != "keep" {
		t.Fatal("untracked lost")
	}
	if got := strings.TrimSpace(worktreeGit(t, repo, "status", "--porcelain", "--untracked-files=no")); got != "" {
		t.Fatal(got)
	}
}

func TestEnsureIntegrationBranchPreservesUnsafeCheckout(t *testing.T) {
	for _, kind := range []string{"dirty", "staged", "assume-unchanged", "skip-worktree", "index-lock", "head-lock", "cancel"} {
		t.Run(kind, func(t *testing.T) {
			c := projectPublishFixture(t, "fast-forward")
			repo := c.SourceGitRepository
			worktreeGit(t, repo, "switch", "-c", "user-branch")
			switch kind {
			case "dirty", "staged":
				candidateWrite(t, repo, "source.txt", "preserved")
				if kind == "staged" {
					worktreeGit(t, repo, "add", "source.txt")
				}
			case "assume-unchanged", "skip-worktree":
				worktreeGit(t, repo, "update-index", "--"+kind, "source.txt")
				candidateWrite(t, repo, "source.txt", "preserved")
			case "index-lock":
				candidateWrite(t, repo, ".git/index.lock", "foreign lock")
			case "head-lock":
				candidateWrite(t, repo, ".git/HEAD.lock", "foreign lock")
			}
			before, _ := os.ReadFile(filepath.Join(repo, "source.txt"))
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if kind == "cancel" {
				cancel()
			}
			err := EnsureIntegrationBranch(ctx, c.IntegrationGitTarget, nil)
			var refusal *IntegrationBranchSwitchError
			if err == nil || errors.As(err, &refusal) {
				t.Fatal("unsafe fallback", err)
			}
			after, _ := os.ReadFile(filepath.Join(repo, "source.txt"))
			if string(before) != string(after) {
				t.Fatal("user bytes changed")
			}
			if got := strings.TrimSpace(worktreeGit(t, repo, "symbolic-ref", "HEAD")); got != "refs/heads/user-branch" {
				t.Fatal(got)
			}
		})
	}
}

func TestEnsureIntegrationBranchLinkedRefusal(t *testing.T) {
	c := projectPublishFixture(t, "fast-forward")
	repo := c.SourceGitRepository
	worktreeGit(t, repo, "switch", "-c", "user-branch")
	linked := candidateTempDir(t)
	worktreeGit(t, repo, "worktree", "add", linked, strings.TrimPrefix(c.IntegrationGitTarget.BranchRef, "refs/heads/"))
	err := EnsureIntegrationBranch(t.Context(), c.IntegrationGitTarget, nil)
	var refusal *IntegrationBranchSwitchError
	if !errors.As(err, &refusal) || refusal.Target != c.IntegrationGitTarget {
		t.Fatal("missing safe refusal", err)
	}
	if got := strings.TrimSpace(worktreeGit(t, repo, "symbolic-ref", "HEAD")); got != "refs/heads/user-branch" {
		t.Fatal(got)
	}
	if got := strings.TrimSpace(worktreeGit(t, repo, "status", "--porcelain")); got != "" {
		t.Fatal(got)
	}
}

func TestEnsureIntegrationBranchProtectsIgnoredAndUntracked(t *testing.T) {
	for _, ignored := range []bool{false, true} {
		t.Run(map[bool]string{false: "untracked", true: "ignored"}[ignored], func(t *testing.T) {
			c := projectPublishFixture(t, "fast-forward")
			repo := c.SourceGitRepository
			worktreeGit(t, repo, "switch", "-c", "user-branch")
			worktreeGit(t, repo, "rm", "source.txt")
			candidateCommit(t, repo)
			if ignored {
				candidateWrite(t, repo, ".git/info/exclude", "source.txt\n")
			}
			candidateWrite(t, repo, "source.txt", "untracked user bytes")
			err := EnsureIntegrationBranch(t.Context(), c.IntegrationGitTarget, nil)
			var refusal *IntegrationBranchSwitchError
			if err == nil || errors.As(err, &refusal) {
				t.Fatal("obstruction authorized fallback", err)
			}
			if got, _ := os.ReadFile(filepath.Join(repo, "source.txt")); string(got) != "untracked user bytes" {
				t.Fatal("obstruction overwritten")
			}
			if got := strings.TrimSpace(worktreeGit(t, repo, "symbolic-ref", "HEAD")); got != "refs/heads/user-branch" {
				t.Fatal(got)
			}
		})
	}
}

func TestEnsureIntegrationBranchFencesWritersAndHooks(t *testing.T) {
	c := projectPublishFixture(t, "fast-forward")
	repo := c.SourceGitRepository
	worktreeGit(t, repo, "switch", "-c", "user-branch")
	hook := filepath.Join(repo, ".git", "hooks", "post-checkout")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho hook > hook-ran.txt\n"), 0700); err != nil {
		t.Fatal(err)
	}
	err := EnsureIntegrationBranch(t.Context(), c.IntegrationGitTarget, func(ctx context.Context) error {
		if _, err := worktreeCommand(ctx, repo, "update-index", "--assume-unchanged", "source.txt"); err == nil {
			return errors.New("index writer crossed lock")
		}
		if _, err := worktreeCommand(ctx, repo, "switch", "main"); err == nil {
			return errors.New("switch crossed lock")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, "hook-ran.txt")); !os.IsNotExist(err) {
		t.Fatal("hook executed", err)
	}
}
