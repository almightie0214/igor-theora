package gitops

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"
)

var ErrFileNotFound = errors.New("file not found in commit")

func (r *Repo) FileAt(ctx context.Context, commit, name string) ([]byte, error) {
	if err := commitID(commit); err != nil {
		return nil, err
	}
	if err := treeFilePath(name); err != nil {
		return nil, err
	}
	data, err := r.run(ctx, r.path, nil, nil, "show", "--no-ext-diff", "--no-textconv", commit+":"+name, "--")
	if err == nil {
		return data, nil
	}
	if ctx.Err() != nil {
		return nil, err
	}
	// Checking the tree avoids depending on localized Git diagnostics.
	entry, treeErr := r.run(ctx, r.path, nil, nil, "--literal-pathspecs", "ls-tree", "-z", "--full-tree", commit, "--", name)
	if treeErr == nil && len(entry) == 0 {
		return nil, fmt.Errorf("read file at commit: %w", ErrFileNotFound)
	}
	return nil, fmt.Errorf("read file at commit: %w", err)
}

func treeFilePath(name string) error {
	if name == "" || path.IsAbs(name) || path.Clean(name) != name || name == "." || name == ".." || strings.HasPrefix(name, "../") || strings.ContainsRune(name, 0) {
		return errors.New("file path must be repository-relative and canonical")
	}
	return nil
}
