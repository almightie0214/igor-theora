package gitops

import (
	"context"
	"errors"
	"strconv"
	"strings"
)

// stagedObject reads an owned tree's index entry. Gitlinks have no file blob.
func (r *Repo) stagedObject(ctx context.Context, worktree, file string) (string, string, error) {
	path, err := r.taskTree(ctx, worktree)
	if err != nil {
		return "", "", err
	}
	out, err := r.run(ctx, path, nil, nil, "--literal-pathspecs", "ls-files", "--stage", "-z", "--", file)
	if err != nil {
		return "", "", err
	}
	entries := nulNames(out)
	if len(entries) != 1 {
		return "", "", errors.New("expected one staged file")
	}
	header, _, ok := strings.Cut(entries[0], "\t")
	fields := strings.Fields(header)
	if !ok || len(fields) != 3 || fields[2] != "0" {
		return "", "", errors.New("expected resolved index entry")
	}
	if fields[0] == "160000" {
		return path, "", nil
	}
	if fields[0] != "100644" && fields[0] != "100755" && fields[0] != "120000" {
		return "", "", errors.New("unexpected staged mode")
	}
	if err := commitID(fields[1]); err != nil {
		return "", "", err
	}
	return path, fields[1], nil
}

// StagedData reads the indexed blob, not a symlink target. Capture's content
// bound is the actual blob size rather than the diagnostic output bound.
func (r *Repo) StagedData(ctx context.Context, worktree, file string) ([]byte, error) {
	path, object, err := r.stagedObject(ctx, worktree, file)
	if err != nil {
		return nil, err
	}
	if object == "" {
		return nil, nil
	}
	out, err := r.run(ctx, path, nil, nil, "cat-file", "-s", object)
	if err != nil {
		return nil, err
	}
	size, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil || size < 0 {
		return nil, errors.New("invalid staged blob size")
	}
	limit := size
	if limit < outputLimit/2 {
		limit = outputLimit / 2
	}
	out, truncated, err := r.execute(ctx, path, nil, nil, limit, "cat-file", "blob", object)
	if err != nil {
		return nil, err
	}
	if truncated || len(out) != size {
		return nil, errors.New("incomplete staged blob")
	}
	return out, nil
}

// DropStagedFile discards only a selected changed path, including new files.
func (r *Repo) DropStagedFile(ctx context.Context, worktree, file string) error {
	path, err := r.taskTree(ctx, worktree)
	if err != nil {
		return err
	}
	_, err = r.run(ctx, path, nil, nil, "--literal-pathspecs", "restore", "--source=HEAD", "--staged", "--worktree", "--", file)
	return err
}
