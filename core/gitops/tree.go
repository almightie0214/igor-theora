package gitops

import (
	"context"
	"fmt"
	"strings"
)

// BaseTreeFiles lists paths from the committed tree, never the working tree.
func (r *Repo) BaseTreeFiles(ctx context.Context, commit string) ([]string, error) {
	if err := commitID(commit); err != nil {
		return nil, err
	}
	data, err := r.run(ctx, r.path, nil, nil, "ls-tree", "-r", "--name-only", "-z", commit)
	if err != nil {
		return nil, fmt.Errorf("list base tree files: %w", err)
	}
	if len(data) == 0 {
		return []string{}, nil
	}
	return strings.Split(strings.TrimSuffix(string(data), "\x00"), "\x00"), nil
}
