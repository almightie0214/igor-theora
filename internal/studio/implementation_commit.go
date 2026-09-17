package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// CommitImplementation is the trusted Git executor after the model has drained.
// The model never chooses a command, identity, ref or commit to accept. A durable
// create-only intent fences interrupted commits; there is no reset or blind retry.
func CommitImplementation(ctx context.Context, r WorktreeReceipt, submission ImplementationSubmission, lease WorktreeLeasePort) (string, error) {
	slot, err := prepareImplementationCommit(ctx, r, submission, lease)
	if err != nil {
		return "", err
	}
	if commit, ok, err := readImplementationCommitReceipt(ctx, r, submission, slot); err != nil || ok {
		return commit, err
	}
	if commit, ok, err := reconcileImplementationCommit(ctx, r, submission); err != nil || ok {
		if err == nil {
			err = writeCandidateRecord(filepath.Join(slot, "receipt.json"), commit)
		}
		return commit, err
	}
	return createImplementationCommit(ctx, r, submission, lease, slot)
}

func prepareImplementationCommit(ctx context.Context, r WorktreeReceipt, submission ImplementationSubmission, lease WorktreeLeasePort) (string, error) {
	if lease.Validate == nil || !validKey(submission.NodeRun) || submission.WorkspaceOwner != r.Owner || submission.SourceHead == "" || submission.ProspectiveTree == "" {
		return "", ErrConflict
	}
	if err := lease.Validate(ctx, r.Origin, r.Path); err != nil {
		return "", err
	}
	if err := validateOwnedWorktree(ctx, r); err != nil {
		return "", err
	}
	slot := filepath.Join(filepath.Dir(r.Path), fmt.Sprintf("implementation-commit-%x", sha256.Sum256([]byte(submission.NodeRun))))
	if err := lease.Validate(ctx, r.Origin, slot); err != nil {
		return "", err
	}
	return slot, ensureImplementationCommitIntent(slot, implementationCommitIntent{Worktree: r, Submission: submission})
}

func ensureImplementationCommitIntent(slot string, intent implementationCommitIntent) error {
	if err := os.Mkdir(slot, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	path := filepath.Join(slot, "intent.json")
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return writeCandidateRecord(path, intent)
	}
	var previous implementationCommitIntent
	if err != nil || json.Unmarshal(raw, &previous) != nil || previous != intent {
		return errors.Join(ErrConflict, err)
	}
	return nil
}

func createImplementationCommit(ctx context.Context, r WorktreeReceipt, submission ImplementationSubmission, lease WorktreeLeasePort, slot string) (string, error) {
	if _, err := worktreeCommand(ctx, r.Path, "add", "--all", "--", "."); err != nil {
		return "", err
	}
	if err := lease.Validate(ctx, r.Origin, r.Path); err != nil {
		return "", err
	}
	tree, err := worktreeCommand(ctx, r.Path, "write-tree")
	if err != nil || tree != submission.ProspectiveTree {
		return "", errors.Join(ErrConflict, err)
	}
	if _, err := worktreeCommand(ctx, r.Path, "-c", "user.name=Studio", "-c", "user.email=studio@localhost", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "--no-verify", "-m", "Implementation "+r.Origin.RunID); err != nil {
		return "", err
	}
	commit, err := worktreeCommand(ctx, r.Path, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", err
	}
	if err := validateImplementationCheckout(ctx, r, commit); err != nil {
		return "", err
	}
	if err := writeCandidateRecord(filepath.Join(slot, "receipt.json"), commit); err != nil {
		return "", err
	}
	return commit, nil
}

type implementationCommitIntent struct {
	Worktree   WorktreeReceipt
	Submission ImplementationSubmission
}

func readImplementationCommitReceipt(ctx context.Context, r WorktreeReceipt, submission ImplementationSubmission, slot string) (string, bool, error) {
	raw, err := os.ReadFile(filepath.Join(slot, "receipt.json"))
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	var commit string
	if json.Unmarshal(raw, &commit) != nil || !exactGitOID(commit) {
		return "", false, ErrConflict
	}
	if err = validateCommittedSubmission(ctx, r, submission, commit); err != nil {
		return "", false, err
	}
	return commit, true, nil
}

func reconcileImplementationCommit(ctx context.Context, r WorktreeReceipt, submission ImplementationSubmission) (string, bool, error) {
	head, err := worktreeCommand(ctx, r.Path, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", false, err
	}
	if head == submission.SourceHead {
		return "", false, nil
	}
	if err = validateCommittedSubmission(ctx, r, submission, head); err != nil {
		return "", false, errors.New("implementation commit state is unknown; preserve workspace for owner reconciliation")
	}
	return head, true, nil
}

func validateCommittedSubmission(ctx context.Context, r WorktreeReceipt, submission ImplementationSubmission, commit string) error {
	parent, err := worktreeCommand(ctx, r.Path, "rev-parse", "--verify", commit+"^")
	if err != nil || parent != submission.SourceHead {
		return errors.Join(ErrConflict, err)
	}
	tree, err := worktreeCommand(ctx, r.Path, "rev-parse", "--verify", commit+"^{tree}")
	if err != nil || tree != submission.ProspectiveTree {
		return errors.Join(ErrConflict, err)
	}
	subject, err := worktreeCommand(ctx, r.Path, "show", "-s", "--format=%s", commit)
	if err != nil || subject != "Implementation "+r.Origin.RunID {
		return errors.Join(ErrConflict, err)
	}
	return validateImplementationCheckout(ctx, r, commit)
}
