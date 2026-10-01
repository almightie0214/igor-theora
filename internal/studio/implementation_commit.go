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
	observed, err := ObserveImplementationCommit(ctx, r, submission)
	if err != nil {
		return "", err
	}
	if observed.Commit != "" {
		if !observed.EffectsSettled {
			return "", ErrGitOwnerUnknown
		}
		if observed.Digest == ([32]byte{}) {
			if err = lease.Validate(ctx, r.Origin, slot); err == nil {
				err = writeCandidateRecord(filepath.Join(slot, "receipt.json"), observed.Commit)
			}
		}
		return observed.Commit, err
	}
	return createImplementationCommit(ctx, r, submission, lease, slot)
}

func prepareImplementationCommit(ctx context.Context, r WorktreeReceipt, submission ImplementationSubmission, lease WorktreeLeasePort) (string, error) {
	if lease.Validate == nil || !validKey(submission.WorkExecution) || submission.WorkspaceOwner != r.Owner || submission.SourceHead == "" || submission.ProspectiveTree == "" {
		return "", ErrConflict
	}
	if err := lease.Validate(ctx, r.Origin, r.Path); err != nil {
		return "", err
	}
	if err := validateOwnedWorktree(ctx, r); err != nil {
		return "", err
	}
	head, err := worktreeCommand(ctx, r.Path, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", err
	}
	if head == submission.SourceHead {
		if err := validateSealedWorkspace(ctx, r, submission, lease); err != nil {
			return "", err
		}
	}
	slot := implementationCommitSlot(r, submission)
	if err := lease.Validate(ctx, r.Origin, slot); err != nil {
		return "", err
	}
	if err := os.Mkdir(slot, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	identity, err := identifyGitAllocation(r, slot)
	if err != nil {
		return "", err
	}
	return slot, ensureImplementationCommitIntent(slot, implementationCommitIntent{Worktree: r, Submission: submission, Allocation: identity})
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
	if _, err := os.Lstat(filepath.Join(r.GitDir, "index.lock")); !errors.Is(err, os.ErrNotExist) {
		return "", errors.Join(ErrGitOwnerUnknown, err)
	}
	step := gitOwnerStep{Worktree: r, Slot: slot, Name: "implementation-stage", Repository: r.Path, Args: []string{"read-tree", submission.ProspectiveTree}}
	if _, err := gitOwnerCommand(ctx, step, lease); err != nil {
		return "", err
	}
	if err := lease.Validate(ctx, r.Origin, r.Path); err != nil {
		return "", err
	}
	step.Name, step.Args = "implementation-tree", []string{"write-tree"}
	tree, err := gitOwnerCommand(ctx, step, lease)
	if err != nil || tree != submission.ProspectiveTree {
		return "", errors.Join(ErrConflict, err)
	}
	if err = validateStagedImplementation(ctx, r, submission.ExcludedInventory); err != nil {
		return "", err
	}
	step.Name = "implementation-commit"
	step.Args = []string{"-c", "user.name=Studio", "-c", "user.email=studio@localhost", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "--no-verify", "-m", "Implementation " + r.Origin.RunID}
	if _, err := gitOwnerCommand(ctx, step, lease); err != nil {
		return "", err
	}
	commit, err := worktreeCommand(ctx, r.Path, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", err
	}
	if err := validateImplementationSourceCheckout(ctx, r, commit, submission.ExcludedInventory); err != nil {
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
	Allocation gitAllocationIdentity
}

func implementationCommitSlot(r WorktreeReceipt, submission ImplementationSubmission) string {
	return filepath.Join(filepath.Dir(r.Path), fmt.Sprintf("implementation-commit-%x", sha256.Sum256([]byte(submission.WorkExecution))))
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
		// Preserve semantic owner conflicts without classifying Git/IO failures as waits.
		return "", false, err
	}
	return head, true, nil
}

func validateCommittedSubmission(ctx context.Context, r WorktreeReceipt, submission ImplementationSubmission, commit string) error {
	parent, err := worktreeCommand(ctx, r.Path, "rev-parse", "--verify", commit+"^")
	if err != nil {
		return err
	}
	if parent != submission.SourceHead {
		return ErrConflict
	}
	tree, err := worktreeCommand(ctx, r.Path, "rev-parse", "--verify", commit+"^{tree}")
	if err != nil {
		return err
	}
	if tree != submission.ProspectiveTree {
		return ErrConflict
	}
	subject, err := worktreeCommand(ctx, r.Path, "show", "-s", "--format=%s", commit)
	if err != nil {
		return err
	}
	if subject != "Implementation "+r.Origin.RunID {
		return ErrConflict
	}
	return validateImplementationSourceCheckout(ctx, r, commit, submission.ExcludedInventory)
}

func validateSealedWorkspace(ctx context.Context, r WorktreeReceipt, submission ImplementationSubmission, lease WorktreeLeasePort) error {
	if err := validateSubmissionIndex(ctx, r.Path, ""); err != nil {
		return err
	}
	excluded, err := observeExcludedInventory(ctx, r.Path)
	if err != nil || excluded != submission.ExcludedInventory {
		return errors.Join(ErrConflict, err)
	}
	head, tree, err := prospectiveImplementationTree(ctx, r, lease)
	if err != nil || head != submission.SourceHead || tree != submission.ProspectiveTree {
		return errors.Join(ErrConflict, err)
	}
	return nil
}
