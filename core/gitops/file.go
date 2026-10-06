package gitops

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"
)

// ErrFileNotFound means the requested path is absent from the commit's tree.
var ErrFileNotFound = errors.New("file not found in commit")

// FileAt reads a repository-relative file from a full commit object id.
func (r *Repo) FileAt(ctx context.Context, commit, name string) ([]byte, error) {
	if err := commitID(commit); err != nil {
		return nil, err
	}
	if name == "" || path.IsAbs(name) || path.Clean(name) != name || name == "." || name == ".." || strings.HasPrefix(name, "../") || strings.ContainsRune(name, 0) {
		return nil, errors.New("file path must be repository-relative and canonical")
	}
	data, err := r.run(ctx, r.path, nil, nil, "show", "--no-ext-diff", "--no-textconv", commit+":"+name, "--")
	if err == nil {
		return data, nil
	}
	if ctx.Err() != nil {
		return nil, err
	}
	// Check the tree instead of matching localized Git diagnostics. An invalid
	// commit or other Git failure must not be reported as a missing file.
	entry, treeErr := r.run(ctx, r.path, nil, nil, "--literal-pathspecs", "ls-tree", "-z", "--full-tree", commit, "--", name)
	if treeErr == nil && len(entry) == 0 {
		return nil, fmt.Errorf("read file at commit: %w", ErrFileNotFound)
	}
	return nil, fmt.Errorf("read file at commit: %w", err)
}
