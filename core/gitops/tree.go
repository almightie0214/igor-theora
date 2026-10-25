package gitops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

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

// Only the named production blobs change; regression tests stay in the candidate tree.
func (r *Repo) BaseCheckCommit(ctx context.Context, candidate, base string, files []string) (commit string, err error) {
	for _, id := range []string{candidate, base} {
		if err := commitID(id); err != nil {
			return "", err
		}
	}
	if len(files) == 0 {
		return "", errors.New("base check requires production files")
	}
	var updates bytes.Buffer
	for _, file := range files {
		if err := treeFilePath(file); err != nil {
			return "", err
		}
		updates.WriteString("0 0000000000000000000000000000000000000000\t" + file + "\x00")
	}
	dir, env, err := r.temporaryIndex()
	if err != nil {
		return "", err
	}
	defer func() {
		if cleanup := os.RemoveAll(dir); cleanup != nil {
			err = errors.Join(err, fmt.Errorf("remove base check temporary index: %w", cleanup))
		}
	}()
	if _, err := r.run(ctx, r.path, nil, env, "read-tree", candidate); err != nil {
		return "", err
	}
	args := append([]string{"--literal-pathspecs", "ls-tree", "-z", base, "--"}, files...)
	entries, err := r.run(ctx, r.path, nil, env, args...)
	if err != nil {
		return "", err
	}
	for _, entry := range bytes.Split(entries, []byte{0}) {
		if len(entry) != 0 && !bytes.Contains(bytes.SplitN(entry, []byte{'\t'}, 2)[0], []byte(" blob ")) {
			return "", errors.New("base check path must name a blob")
		}
	}
	updates.Write(entries)
	if _, err := r.run(ctx, r.path, &updates, env, "update-index", "-z", "--index-info"); err != nil {
		return "", err
	}
	tree, err := r.run(ctx, r.path, nil, env, "write-tree")
	if err != nil {
		return "", err
	}
	out, err := r.run(ctx, r.path, strings.NewReader("Theora adjacent base check\n"), env, "-c", "user.name=Theora Implementer", "-c", "user.email=theora@local", "commit-tree", strings.TrimSpace(string(tree)), "-p", candidate, "-F", "-")
	return strings.TrimSpace(string(out)), err
}

func (r *Repo) temporaryIndex() (string, []string, error) {
	root := filepath.Join(r.path, ".theora")
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", nil, err
	}
	dir, err := os.MkdirTemp(root, "index-")
	if err != nil {
		return "", nil, fmt.Errorf("temporary index directory: %w", err)
	}
	return dir, []string{"GIT_INDEX_FILE=" + filepath.Join(dir, "index")}, nil
}
