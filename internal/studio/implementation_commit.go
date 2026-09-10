package studio

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// CommitImplementation is the trusted Git executor after the model has drained.
// The model never chooses a command, identity, ref or commit to accept. A durable
// create-only intent fences interrupted commits; there is no reset or blind retry.
func CommitImplementation(ctx context.Context, r WorktreeReceipt, runID string, lease WorktreeLeasePort) (string, error) {
	if lease.Validate == nil || !validKey(runID) {
		return "", ErrConflict
	}
	if err := lease.Validate(ctx, r.Origin, r.Path); err != nil {
		return "", err
	}
	if err := validateOwnedWorktree(ctx, r); err != nil {
		return "", err
	}
	slot := filepath.Join(filepath.Dir(r.Path), fmt.Sprintf("implementation-commit-%x", sha256.Sum256([]byte(runID))))
	if err := lease.Validate(ctx, r.Origin, slot); err != nil {
		return "", err
	}
	if err := os.Mkdir(slot, 0700); err != nil {
		return "", errors.New("implementation commit attempt exists; reconcile before retry")
	}
	if err := writeWorktreeRecord(filepath.Join(slot, "intent.json"), r); err != nil {
		return "", err
	}
	if _, err := worktreeCommand(ctx, r.Path, "add", "--all", "--", "."); err != nil {
		return "", err
	}
	if err := lease.Validate(ctx, r.Origin, r.Path); err != nil {
		return "", err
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
