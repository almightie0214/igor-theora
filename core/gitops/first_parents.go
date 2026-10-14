package gitops

import (
	"context"
	"strings"
)

// FirstParents returns the entire main-tree history, newest first.
func (r *Repo) FirstParents(ctx context.Context, head string) ([]string, error) {
	if err := commitID(head); err != nil {
		return nil, err
	}
	out, err := r.run(ctx, r.path, nil, nil, "rev-list", "--first-parent", head)
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(out)), nil
}
