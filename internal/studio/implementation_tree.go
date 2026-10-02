package studio

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func prospectiveImplementationTree(ctx context.Context, w WorktreeReceipt, lease WorktreeLeasePort) (string, string, error) {
	return buildImplementationTree(ctx, w, lease, nil)
}

func buildImplementationTree(ctx context.Context, w WorktreeReceipt, lease WorktreeLeasePort, paths []string) (string, string, error) {
	if err := validateOwnedWorktree(ctx, w); err != nil {
		return "", "", err
	}
	if err := validateSubmissionIndex(ctx, w.Path, ""); err != nil {
		return "", "", err
	}
	head, err := worktreeCommand(ctx, w.Path, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", "", err
	}
	temp, err := os.CreateTemp(filepath.Dir(w.Path), "implementation-seal-index-")
	if err != nil {
		return "", "", err
	}
	index := temp.Name()
	if err = temp.Close(); err != nil {
		return "", "", err
	}
	if err = os.Remove(index); err != nil {
		return "", "", err
	}
	defer os.Remove(index)
	if err = lease.Validate(ctx, w.Origin, index); err != nil {
		return "", "", err
	}
	run := func(args ...string) (string, error) {
		cmd := newWorktreeGitCommand(ctx, w.Path, args...)
		cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+index)
		cmd.Stderr = io.Discard
		out, err := cmd.Output()
		if err != nil {
			return "", errors.New("private prospective tree construction failed")
		}
		return strings.TrimSpace(string(out)), nil
	}
	if _, err = run("read-tree", head); err != nil {
		return "", "", err
	}
	if err = stageImplementationPaths(w.Path, paths, run); err != nil {
		return "", "", err
	}
	tree, err := run("write-tree")
	if err != nil || !exactGitOID(tree) {
		return "", "", errors.Join(errors.New("invalid prospective implementation tree"), err)
	}
	if err = rejectImplementationGitlinks(ctx, w.Path, tree); err != nil {
		return "", "", err
	}
	return head, tree, nil
}

func stageImplementationPaths(root string, paths []string, run func(...string) (string, error)) error {
	if paths == nil {
		_, err := run("add", "--all", "--", ".")
		return err
	}
	for _, path := range paths {
		if err := validateSubmissionPath(root, path); err != nil {
			return err
		}
		if _, err := run("add", "--all", "--", ":(literal)"+path); err != nil {
			return err
		}
	}
	return nil
}
