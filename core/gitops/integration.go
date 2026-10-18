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
// merge tree before publishing it.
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

// BranchHead returns the commit of refs/heads/branch. The bool is false when
// that ref does not exist.
func (r *Repo) BranchHead(ctx context.Context, branch string) (string, bool, error) {
	if err := r.checkRef(ctx, branch); err != nil {
		return "", false, err
	}
	out, err := r.run(ctx, r.path, nil, nil, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch+"^{commit}")
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return "", false, nil
		}
		return "", false, err
	}
	id := strings.TrimSpace(string(out))
	if err := commitID(id); err != nil {
		return "", false, err
	}
	return id, true, nil
}

// AdvanceBranch only advances a checked-out branch, using ff-only after
// comparing HEAD with expectedOld. Unchecked-out user refs are never written.
var ErrBranchNotCheckedOut = errors.New("branch not checked out")

func (r *Repo) AdvanceBranch(ctx context.Context, branch, commit, expectedOld string) (CommandResult, error) {
	if err := r.checkRef(ctx, branch); err != nil {
		return refusedCommand(err)
	}
	if err := commitID(commit); err != nil {
		return refusedCommand(err)
	}
	if expectedOld != "" {
		if err := commitID(expectedOld); err != nil {
			return refusedCommand(err)
		}
	}
	forward, err := r.descends(ctx, expectedOld, commit)
	if err != nil {
		return refusedCommand(err)
	}
	if !forward {
		return CommandResult{ExitCode: 1}, errors.New("not a descendant")
	}
	path, checked, err := r.branchCheckout(ctx, branch)
	if err != nil {
		return refusedCommand(err)
	}
	if checked {
		return r.mergeForward(ctx, path, commit, expectedOld)
	}
	return refusedCommand(ErrBranchNotCheckedOut)
}

func refusedCommand(err error) (CommandResult, error) {
	return CommandResult{ExitCode: -1}, err
}

func (r *Repo) descends(ctx context.Context, old, next string) (bool, error) {
	if old == "" || old == next {
		return true, nil
	}
	return r.IsAncestor(ctx, old, next)
}

func (r *Repo) branchCheckout(ctx context.Context, branch string) (string, bool, error) {
	trees, err := r.checkouts(ctx)
	if err != nil {
		return "", false, err
	}
	name := "refs/heads/" + branch
	for _, tree := range trees {
		if tree.branch == name {
			return tree.path, true, nil
		}
	}
	return "", false, nil
}

func (r *Repo) mergeForward(ctx context.Context, path, commit, expectedOld string) (CommandResult, error) {
	out, err := r.run(ctx, path, nil, nil, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return refusedCommand(err)
	}
	actual := strings.TrimSpace(string(out))
	if expectedOld == "" || actual != expectedOld {
		return refusedCommand(fmt.Errorf("branch head is %s, not %s", actual, expectedOld))
	}
	return r.commandIn(ctx, path, "merge", "--ff-only", commit)
}

// CasRef publishes only to the engine's namespace; never dereference a symref.
func (r *Repo) CasRef(ctx context.Context, ref, commit, expectedOld string) (CommandResult, error) {
	if err := r.checkTheoraRef(ctx, ref); err != nil {
		return refusedCommand(err)
	}
	if err := commitID(commit); err != nil {
		return refusedCommand(err)
	}
	old := expectedOld
	if old == "" {
		old = strings.Repeat("0", len(commit))
	} else if err := commitID(old); err != nil {
		return refusedCommand(err)
	}
	return r.commandIn(ctx, r.path, "update-ref", "--no-deref", ref, commit, old)
}

func (r *Repo) checkTheoraRef(ctx context.Context, ref string) error {
	branch, ok := strings.CutPrefix(ref, "refs/theora/")
	if !ok || branch == "" {
		return errors.New("expected refs/theora/<branch>")
	}
	return r.checkRef(ctx, branch)
}

var ErrSymbolicTheoraRef = errors.New("symbolic theora ref")

// RefHead returns an empty head for an absent ref, and rejects symbolic refs.
func (r *Repo) RefHead(ctx context.Context, ref string) (string, error) {
	if err := r.checkTheoraRef(ctx, ref); err != nil {
		return "", err
	}
	if _, err := r.run(ctx, r.path, nil, nil, "symbolic-ref", "-q", ref); err == nil {
		return "", fmt.Errorf("%w: %s는 symbolic ref다: 지우고 다시 시작하라", ErrSymbolicTheoraRef, ref)
	} else {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			return "", err
		}
	}
	out, err := r.run(ctx, r.path, nil, nil, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return "", nil
		}
		return "", err
	}
	id := strings.TrimSpace(string(out))
	return id, commitID(id)
}

func (r *Repo) commandIn(ctx context.Context, dir string, args ...string) (CommandResult, error) {
	result, truncated, err := r.executeCommand(ctx, dir, nil, nil, outputLimit/2, args...)
	if err == nil && truncated {
		err = errors.New("git output exceeded capture limit")
	}
	return result, err
}
