package studio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// IntegrationBranchSwitchError authorizes fresh preparation on main only after
// Git refused an occupied saved branch without changing this checkout. It is not
// publication evidence and never settles an admitted integration intent.
type IntegrationBranchSwitchError struct {
	Target IntegrationGitTarget
	Cause  error
}

func (e *IntegrationBranchSwitchError) Error() string {
	return "saved integration branch is checked out elsewhere: " + e.Cause.Error()
}
func (e *IntegrationBranchSwitchError) Unwrap() error { return e.Cause }

// EnsureIntegrationBranch runs before publication admission. A different saved
// branch is restored with Git's ordinary switch protections, never force/reset.
// Dirty, locked, cancelled and uncertain failures cannot authorize main fallback.
func EnsureIntegrationBranch(ctx context.Context, target IntegrationGitTarget, validateAuthority func(context.Context) error) (err error) {
	if err = validateIntegrationRepository(ctx, target); err != nil {
		return err
	}
	release, err := acquireIntegrationCheckoutFence(PublishIntegrationCommand{IntegrationGitTarget: target})
	if err != nil {
		return err
	}
	err = switchIntegrationBranch(ctx, target, validateAuthority)
	if releaseErr := release(); releaseErr != nil {
		// Losing the owner fence invalidates even an otherwise safe refusal.
		return fmt.Errorf("branch checkout requires reconciliation: %v: %w", err, releaseErr)
	}
	return err
}

func switchIntegrationBranch(ctx context.Context, target IntegrationGitTarget, validateAuthority func(context.Context) error) (err error) {
	repo := target.GitRepository
	bare, err := worktreeCommand(ctx, repo, "rev-parse", "--is-bare-repository")
	if err != nil || bare == "true" {
		return err
	}
	headPath := filepath.Join(repo, ".git", "HEAD")
	head, err := os.ReadFile(headPath)
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(head)) == "ref: "+target.BranchRef {
		return nil
	}
	index := filepath.Join(repo, ".git", "index")
	release, err := lockIntegrationIndex(index + ".lock")
	if err != nil {
		return err
	}
	defer func() {
		if releaseErr := release(); releaseErr != nil {
			err = fmt.Errorf("branch index requires reconciliation: %v: %w", err, releaseErr)
		}
	}()
	if err = validateIntegrationProjectIndex(ctx, repo); err != nil {
		return err
	}
	if validateAuthority != nil {
		if err = validateAuthority(ctx); err != nil {
			return err
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return switchIntegrationPrivateIndex(ctx, target, index, head)
}

// Keep the real index locked from validation through replacement. Git owns the
// temporary index's lock and HEAD update; all regular switch/add writers remain
// excluded from the original index. Hooks are disabled by newWorktreeGitCommand.
func switchIntegrationPrivateIndex(ctx context.Context, target IntegrationGitTarget, index string, head []byte) error {
	data, err := os.ReadFile(index)
	if err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(index), "theora-switch-index-")
	if err != nil {
		return err
	}
	path := temp.Name()
	defer os.Remove(path)
	_, writeErr := temp.Write(data)
	if err = errors.Join(writeErr, temp.Close()); err != nil {
		return err
	}
	cmd := newWorktreeGitCommand(ctx, target.GitRepository, "switch", "--no-guess", "--no-overwrite-ignore", "--", strings.TrimPrefix(target.BranchRef, "refs/heads/"))
	cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+path)
	if _, err = runWorktreeGit(cmd); err != nil {
		if unchangedIntegrationSwitch(ctx, target, index, path, head, data) && integrationBranchOccupied(ctx, target) {
			return &IntegrationBranchSwitchError{Target: target, Cause: err}
		}
		return err
	}
	// Switch may have already changed HEAD/files. Any error below is uncertain;
	// preserve effects for reconciliation and never restore a user checkout.
	if err = os.Rename(path, index); err != nil {
		return err
	}
	actual, err := worktreeCommand(ctx, target.GitRepository, "symbolic-ref", "--quiet", "--no-recurse", "HEAD")
	if err != nil || actual != target.BranchRef {
		return errors.New("integration branch changed during switch")
	}
	return validateIntegrationProjectIndex(ctx, target.GitRepository)
}

func unchangedIntegrationSwitch(ctx context.Context, target IntegrationGitTarget, index, temporary string, head, data []byte) bool {
	if ctx.Err() != nil || validateIntegrationGitRepository(ctx, target) != nil {
		return false
	}
	for path, want := range map[string][]byte{index: data, temporary: data, filepath.Join(target.GitRepository, ".git", "HEAD"): head} {
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, want) {
			return false
		}
	}
	for _, path := range []string{temporary + ".lock", filepath.Join(target.GitRepository, ".git", "HEAD.lock"), filepath.Join(target.GitRepository, ".git", filepath.FromSlash(target.BranchRef)+".lock")} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			return false
		}
	}
	return validateIntegrationProjectIndex(ctx, target.GitRepository) == nil
}

func integrationBranchOccupied(ctx context.Context, target IntegrationGitTarget) bool {
	raw, err := runWorktreeGit(newWorktreeGitCommand(ctx, target.GitRepository, "worktree", "list", "--porcelain", "-z"))
	if err != nil {
		return false
	}
	// The original checkout still names a different branch. Any exact branch
	// registration therefore belongs to another checkout; never --ignore-other-worktrees.
	for _, field := range strings.Split(string(raw), "\x00") {
		if field == "branch "+target.BranchRef {
			return true
		}
	}
	return false
}
