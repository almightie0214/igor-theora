package studio

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommitImplementationRequiresCurrentLease(t *testing.T) {
	_, err := CommitImplementation(context.Background(), WorktreeReceipt{}, ImplementationSubmission{}, WorktreeLeasePort{})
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
	origin := WorktreeOrigin{Project: "p", Goal: "g", Task: "t", WorkUnit: "implement", RunID: "run", Epoch: 1, ClaimToken: "token"}
	lease := WorktreeLeasePort{Validate: func(context.Context, WorktreeOrigin, string) error { return nil }}
	w, err := AllocateWorktree(context.Background(), WorktreeCommand{Origin: origin, GitRepository: repo, Root: candidateTempDir(t), BaseCommit: base}, lease)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(w.Path, "new.txt"), []byte("new\n"), 0600); err != nil {
		t.Fatal(err)
	}
	head, tree, err := prospectiveImplementationTree(context.Background(), w, lease)
	if err != nil {
		t.Fatal(err)
	}
	submission := ImplementationSubmission{WorkExecution: "run", WorkspaceOwner: w.Owner, SourceHead: head, ProspectiveTree: tree}
	checkoutOnly := WorktreeLeasePort{Validate: func(_ context.Context, _ WorktreeOrigin, path string) error {
		if path != w.Path {
			return ErrConflict
		}
		return nil
	}}
	if _, err := CommitImplementation(context.Background(), w, submission, checkoutOnly); err == nil {
		t.Fatal("checkout-only lease authorized metadata mutation")
	}
	matches, err := filepath.Glob(filepath.Join(filepath.Dir(w.Path), "implementation-commit-*"))
	if err != nil || len(matches) != 0 {
		t.Fatal("intent created outside lease", matches, err)
	}
	commit, err := CommitImplementation(context.Background(), w, submission, lease)
	if err != nil || commit == base {
		t.Fatal(commit, err)
	}
	assertCommitReceiptRecovery(t, w, submission, lease, commit)
	command := ImplementationCommand{Worktree: w, Commit: commit, SourceAgentRun: "agent-run", Finalization: ImplementationFinalization{WorkUnit: "finalize", RunID: "finalize-run", Epoch: 1}}
	if _, err = CaptureImplementation(context.Background(), command, lease); err != nil {
		t.Fatal(err)
	}
	replayed, err := CommitImplementation(context.Background(), w, submission, lease)
	if err != nil || replayed != commit {
		t.Fatal("commit receipt did not replay", replayed, err)
	}
	if strings.TrimSpace(worktreeGit(t, repo, "rev-parse", "HEAD")) != base {
		t.Fatal("source ref moved")
	}
}

func assertCommitReceiptRecovery(t *testing.T, w WorktreeReceipt, submission ImplementationSubmission, lease WorktreeLeasePort, commit string) {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(filepath.Dir(w.Path), "implementation-commit-*"))
	if err != nil || len(matches) != 1 {
		t.Fatal("commit slot missing", matches, err)
	}
	if err = os.Remove(filepath.Join(matches[0], "receipt.json")); err != nil {
		t.Fatal(err)
	}
	reconciled, err := CommitImplementation(context.Background(), w, submission, lease)
	if err != nil || reconciled != commit {
		t.Fatal("lost commit response created a different commit", reconciled, err)
	}
}

func TestCommitImplementationRejectsChangedSealedContent(t *testing.T) {
	repo := candidateTempDir(t)
	worktreeGit(t, repo, "init", "-q")
	candidateWrite(t, repo, "source.txt", "base\n")
	candidateCommit(t, repo)
	base := strings.TrimSpace(worktreeGit(t, repo, "rev-parse", "HEAD"))
	origin := WorktreeOrigin{Project: "p", Goal: "g", Task: "t", WorkUnit: "implement", RunID: "run", Epoch: 1, ClaimToken: "token"}
	lease := WorktreeLeasePort{Validate: func(context.Context, WorktreeOrigin, string) error { return nil }}
	w, err := AllocateWorktree(context.Background(), WorktreeCommand{Origin: origin, GitRepository: repo, Root: candidateTempDir(t), BaseCommit: base}, lease)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(w.Path, "source.txt"), []byte("sealed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	head, tree, err := prospectiveImplementationTree(context.Background(), w, lease)
	if err != nil {
		t.Fatal(err)
	}
	submission := ImplementationSubmission{WorkExecution: "run", WorkspaceOwner: w.Owner, SourceHead: head, ProspectiveTree: tree}
	if err = os.WriteFile(filepath.Join(w.Path, "source.txt"), []byte("foreign\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = CommitImplementation(context.Background(), w, submission, lease); err == nil {
		t.Fatal("changed content matched sealed generation")
	}
	if got := strings.TrimSpace(worktreeGit(t, w.Path, "rev-parse", "HEAD")); got != base {
		t.Fatal("rejected content created a commit", got)
	}
}
