package gitops

import (
	"bytes"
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
	paths, err := r.run(ctx, r.path, nil, env, "--literal-pathspecs", "ls-files", "-z", "--", "theora.budget.json", "docs/design/")
	if err != nil {
		return "", err
	}
	var updates bytes.Buffer
	for _, name := range bytes.Split(paths, []byte{0}) {
		if len(name) != 0 {
			updates.WriteString("0 0000000000000000000000000000000000000000\t")
			updates.Write(name)
			updates.WriteByte(0)
		}
	}
	entries, err := r.run(ctx, r.path, nil, env, "--literal-pathspecs", "ls-tree", "-r", "-z", to, "--", "theora.budget.json", "docs/design/")
	if err != nil {
		return "", err
	}
	updates.Write(entries)
	if _, err := r.run(ctx, r.path, &updates, env, "update-index", "-z", "--index-info"); err != nil {
		return "", err
	}
	tree, err := r.run(ctx, r.path, nil, env, "write-tree")
	if err != nil {
		return "", err
	}
	out, err := r.run(ctx, r.path, strings.NewReader(message), env, "-c", "user.name=Theora Implementer", "-c", "user.email=theora@local", "commit-tree", strings.TrimSpace(string(tree)), "-p", to, "-F", "-")
	return strings.TrimSpace(string(out)), err
}
