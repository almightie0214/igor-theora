package studio

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Git has prepared the expected-old branch transaction (and current HEAD lock).
// Keep index.lock until the ref transaction ends: git switch edits the checkout
// before updating HEAD, so HEAD.lock alone does not fence its file effects.
func prepareIntegrationProjectCheckout(ctx context.Context, c PublishIntegrationCommand) (func() error, error) {
	repo := c.IntegrationGitTarget.GitRepository
	bare, err := worktreeCommand(ctx, repo, "rev-parse", "--is-bare-repository")
	if err != nil || bare == "true" {
		return func() error { return nil }, err
	}
	index := filepath.Join(repo, ".git", "index")
	release, err := lockIntegrationIndex(index + ".lock")
	if err != nil {
		return nil, err
	}
	if err = validateIntegrationProjectCheckout(ctx, c); err == nil {
		err = checkoutIntegrationIndex(ctx, c, index)
	}
	if err != nil {
		return nil, errors.Join(err, release())
	}
	return release, nil
}

func lockIntegrationIndex(path string) (func() error, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, err
	}
	info, statErr := f.Stat()
	if err = errors.Join(statErr, f.Close()); err != nil {
		return nil, err
	}
	return func() error {
		current, err := os.Lstat(path)
		if err != nil || !os.SameFile(info, current) {
			return errors.New("integration index lock changed; requires reconciliation")
		}
		return os.Remove(path)
	}, nil
}

func validateIntegrationProjectCheckout(ctx context.Context, c PublishIntegrationCommand) error {
	repo := c.IntegrationGitTarget.GitRepository
	head, err := worktreeCommand(ctx, repo, "symbolic-ref", "--quiet", "--no-recurse", "HEAD")
	if err != nil || head != c.IntegrationGitTarget.BranchRef {
		return errors.New("integration branch is not the original project's checked out branch")
	}
	if err := validateIntegrationProjectIndex(ctx, repo); err != nil {
		return err
	}
	return validateIntegrationUntrackedPaths(ctx, c)
}

func validateIntegrationProjectIndex(ctx context.Context, repo string) error {
	status, err := worktreeCommand(ctx, repo, "status", "--porcelain=v1", "--untracked-files=no", "--ignore-submodules=none")
	if err != nil || status != "" {
		return errors.New("original project has uncommitted changes; preserve and reconcile them before publication")
	}
	flags, err := worktreeCommand(ctx, repo, "ls-files", "-v")
	if err != nil {
		return err
	}
	for _, line := range strings.Split(flags, "\n") {
		if line != "" && (line[0] == 'S' || line[0] >= 'a' && line[0] <= 'z') {
			return errors.New("publication requires a fully observed index without skip-worktree or assume-unchanged entries")
		}
	}
	return nil
}

// Use a private index while index.lock excludes ordinary Git checkout writers.
// Preflight protects ignored obstructions that Git read-tree would overwrite.
// Publish the resulting index before M, retaining index.lock across the ref CAS.
// Errors/cancellation preserve partial effects; never reset the user's checkout.
func checkoutIntegrationIndex(ctx context.Context, c PublishIntegrationCommand, index string) (err error) {
	data, err := os.ReadFile(index)
	if err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(index), "theora-index-")
	if err != nil {
		return err
	}
	path := temp.Name()
	defer os.Remove(path)
	_, writeErr := temp.Write(data)
	if err = errors.Join(writeErr, temp.Close()); err != nil {
		return err
	}
	cmd := newWorktreeGitCommand(ctx, c.IntegrationGitTarget.GitRepository, "read-tree", "--no-sparse-checkout", "-m", "-u", c.Admission.Head, c.Admission.Commit)
	// This path is generated here, never inherited or supplied by an Agent.
	cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+path)
	if _, err = runWorktreeGit(cmd); err != nil {
		return err
	}
	return os.Rename(path, index)
}

// read-tree permits overwriting ignored files. Enumerate without excludes and
// reject any candidate addition that overlaps an untracked file or directory.
func validateIntegrationUntrackedPaths(ctx context.Context, c PublishIntegrationCommand) error {
	repo := c.IntegrationGitTarget.GitRepository
	added, err := runWorktreeGit(newWorktreeGitCommand(ctx, repo, "diff-tree", "--no-commit-id", "--name-only", "-r", "-z", "--no-renames", "--diff-filter=A", c.Admission.Head, c.Admission.Commit))
	if err != nil {
		return err
	}
	others, err := runWorktreeGit(newWorktreeGitCommand(ctx, repo, "ls-files", "--others", "--directory", "-z"))
	if err != nil {
		return err
	}
	// Reject case aliases conservatively, including on case-sensitive hosts.
	// Git ignores and Windows filesystem casing need not match candidate bytes.
	for _, path := range strings.Split(strings.ToLower(string(added)), "\x00") {
		if path == "" {
			continue
		}
		for _, other := range strings.Split(strings.ToLower(string(others)), "\x00") {
			other = strings.TrimSuffix(other, "/")
			if other != "" && (path == other || strings.HasPrefix(path, other+"/") || strings.HasPrefix(other, path+"/")) {
				return errors.New("candidate overlaps original project's untracked or ignored files")
			}
		}
	}
	return nil
}
