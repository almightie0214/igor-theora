package studio

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommitImplementationRequiresCurrentLease(t *testing.T) {
	_, err := CommitImplementation(context.Background(), WorktreeReceipt{}, "run", WorktreeLeasePort{})
	if err == nil {
		t.Fatal("commit without active lease")
	}
}

func TestCommitImplementationCreatesExactArtifactAndFencesReplay(t *testing.T) {
	repo := candidateTempDir(t)
	worktreeGit(t, repo, "init", "-q")
	candidateWrite(t, repo, "base.txt", "base\n")
	candidateCommit(t, repo)
	base := strings.TrimSpace(worktreeGit(t, repo, "rev-parse", "HEAD"))
	origin := WorktreeOrigin{Project: "p", Goal: "g", Task: "t", Node: "implement", RunID: "run", Epoch: 1, ClaimToken: "token"}
	lease := WorktreeLeasePort{Validate: func(context.Context, WorktreeOrigin, string) error { return nil }}
	w, err := AllocateWorktree(context.Background(), WorktreeCommand{Origin: origin, GitRepository: repo, Root: candidateTempDir(t), BaseCommit: base}, lease)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(w.Path, "new.txt"), []byte("new\n"), 0600); err != nil {
		t.Fatal(err)
	}
	checkoutOnly := WorktreeLeasePort{Validate: func(_ context.Context, _ WorktreeOrigin, path string) error {
		if path != w.Path {
			return ErrConflict
		}
		return nil
	}}
	if _, err := CommitImplementation(context.Background(), w, "denied", checkoutOnly); err == nil {
		t.Fatal("checkout-only lease authorized metadata mutation")
	}
	matches, err := filepath.Glob(filepath.Join(filepath.Dir(w.Path), "implementation-commit-*"))
	if err != nil || len(matches) != 0 {
		t.Fatal("intent created outside lease", matches, err)
	}
	commit, err := CommitImplementation(context.Background(), w, "run", lease)
	if err != nil || commit == base {
		t.Fatal(commit, err)
	}
	if _, err = CaptureImplementation(context.Background(), ImplementationCommand{Worktree: w, Commit: commit}, lease); err != nil {
		t.Fatal(err)
	}
	if _, err = CommitImplementation(context.Background(), w, "run", lease); err == nil {
		t.Fatal("commit replay was not fenced")
	}
	if strings.TrimSpace(worktreeGit(t, repo, "rev-parse", "HEAD")) != base {
		t.Fatal("source ref moved")
	}
}
