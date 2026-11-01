package gitops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

func (r *Repo) RevertCommit(ctx context.Context, from, to, message string) (commit string, err error) {
	for _, id := range []string{from, to} {
		if err := commitID(id); err != nil {
			return "", err
		}
	}
	dir, env, err := r.temporaryIndex()
	if err != nil {
		return "", err
	}
	defer func() {
		if cleanup := os.RemoveAll(dir); cleanup != nil {
			err = errors.Join(err, fmt.Errorf("remove revert temporary index: %w", cleanup))
		}
	}()
	if _, err := r.run(ctx, r.path, nil, env, "read-tree", from); err != nil {
		return "", err
	}
	tree, err := r.run(ctx, r.path, nil, env, "write-tree")
	if err != nil {
		return "", err
	}
	out, err := r.run(ctx, r.path, strings.NewReader(message), env, "-c", "user.name=Theora Implementer", "-c", "user.email=theora@local", "commit-tree", strings.TrimSpace(string(tree)), "-p", to, "-F", "-")
	return strings.TrimSpace(string(out)), err
}
