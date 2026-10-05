package gitops

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

type ErrMergeConflict struct{ Files []string }

func (e *ErrMergeConflict) Error() string { return "merge_conflict: " + strings.Join(e.Files, ", ") }

type ErrBranchMoved struct{ Actual string }

func (e *ErrBranchMoved) Error() string { return "integration branch moved to " + e.Actual }

var ErrMainCheckoutDirty = errors.New("main_checkout_dirty")

func (r *Repo) ancestor(ctx context.Context, old, next string) (bool, error) {
	if _, err := diffRange(old, next); err != nil {
		return false, err
	}
	_, err := r.run(ctx, r.path, nil, nil, "merge-base", "--is-ancestor", old, next)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}
	return err == nil, err
}

// Merge leaves the integration branch unchanged. The engine gates the returned
// merge tree before calling UpdateBranch or FastForwardCheckout.
func (r *Repo) Merge(ctx context.Context, integrationPath, head, candidate string) (string, error) {
	path, err := r.treePath(integrationPath)
	if err != nil {
		return "", err
	}
	if filepath.Base(path) != "integration" {
		return "", errors.New("merge requires the integration worktree")
	}
	if err := r.ownedTree(ctx, path, ""); err != nil {
		return "", err
	}
	ff, err := r.ancestor(ctx, head, candidate)
	if err != nil {
		return "", err
	}
	if ff {
		return candidate, nil
	}
	if _, err := r.run(ctx, path, nil, nil, "checkout", "--detach", head); err != nil {
		return "", err
	}
	_, err = r.run(ctx, path, nil, nil, "-c", "user.name=Theora Implementer", "-c", "user.email=theora@local", "merge", "--no-ff", "--no-commit", candidate)
	if err != nil {
		return "", r.abortMerge(ctx, path, err)
	}
	if _, err := r.run(ctx, path, nil, nil, "-c", "user.name=Theora Implementer", "-c", "user.email=theora@local", "commit", "-q", "-m", "Merge task candidate"); err != nil {
		return "", r.abortMerge(ctx, path, err)
	}
	out, err := r.run(ctx, path, nil, nil, "rev-parse", "HEAD")
	return strings.TrimSpace(string(out)), err
}

func (r *Repo) abortMerge(ctx context.Context, path string, cause error) error {
	files, readErr := r.run(ctx, path, nil, nil, "diff", "--name-only", "--diff-filter=U", "-z")
	_, abortErr := r.run(ctx, path, nil, nil, "merge", "--abort")
	if readErr != nil || abortErr != nil {
		return errors.Join(cause, readErr, abortErr)
	}
	if len(files) == 0 {
		return cause
	}
	return &ErrMergeConflict{Files: strings.Split(strings.TrimSuffix(string(files), "\x00"), "\x00")}
}

func (r *Repo) PrimaryCheckout(ctx context.Context) (path string, checkedOut, tidy bool, err error) {
	trees, err := r.checkouts(ctx)
	if err != nil {
		return "", false, false, err
	}
	for _, tree := range trees {
		if tree.branch != "refs/heads/"+r.branch {
			continue
		}
		status, err := r.run(ctx, tree.path, nil, nil, "status", "--porcelain", "--untracked-files=no")
		return tree.path, true, len(status) == 0, err
	}
	return "", false, false, nil
}

// UpdateBranch uses compare-and-swap only when the branch has no checkout.
func (r *Repo) UpdateBranch(ctx context.Context, next, expectedOld string) error {
	if err := r.requireForward(ctx, next, expectedOld); err != nil {
		return err
	}
	_, checked, _, err := r.PrimaryCheckout(ctx)
	if err != nil {
		return err
	}
	if checked {
		return errors.New("integration branch is checked out; use FastForwardCheckout")
	}
	_, err = r.run(ctx, r.path, nil, nil, "update-ref", "refs/heads/"+r.branch, next, expectedOld)
	if err == nil {
		return nil
	}
	actual, readErr := r.Head(ctx)
	if readErr != nil {
		return errors.Join(err, readErr)
	}
	if actual != expectedOld {
		return &ErrBranchMoved{Actual: actual}
	}
	return err
}

func (r *Repo) requireForward(ctx context.Context, next, expectedOld string) error {
	if _, err := diffRange(expectedOld, next); err != nil {
		return err
	}
	// Git's atomic update-ref checks the current head for CAS; checkout updates
	// check it immediately before merging. This guard checks only ancestry.
	ff, err := r.ancestor(ctx, expectedOld, next)
	if err != nil {
		return err
	}
	if !ff {
		return errors.New("integration target does not descend from expected head")
	}
	return nil
}

// FastForwardCheckout rechecks the exact expected head immediately before merging.
func (r *Repo) FastForwardCheckout(ctx context.Context, path, commit, expectedOld string) error {
	if err := r.requireForward(ctx, commit, expectedOld); err != nil {
		return err
	}
	primary, checked, tidy, err := r.PrimaryCheckout(ctx)
	if err != nil {
		return err
	}
	if !checked || !samePath(primary, path) {
		return errors.New("path is not the integration branch checkout")
	}
	if !tidy {
		return ErrMainCheckoutDirty
	}
	actual, err := r.Head(ctx)
	if err != nil {
		return err
	}
	if actual != expectedOld {
		return &ErrBranchMoved{Actual: actual}
	}
	_, err = r.run(ctx, primary, nil, nil, "merge", "--ff-only", commit)
	if err != nil {
		actual, readErr := r.Head(ctx)
		if readErr != nil {
			return errors.Join(err, readErr)
		}
		if actual != expectedOld {
			return &ErrBranchMoved{Actual: actual}
		}
		return fmt.Errorf("fast-forward checkout: %w", err)
	}
	return nil
}
