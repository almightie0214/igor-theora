package gitops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// SubmitTree snapshots capture's add -A result without changing the real index
// or creating a commit. The engine owns the worktree's sole writer until capture.
func (r *Repo) SubmitTree(ctx context.Context, worktree, base string) (tree string, files []string, err error) {
	if err := commitID(base); err != nil {
		return "", nil, err
	}
	path, err := r.taskTree(ctx, worktree)
	if err != nil {
		return "", nil, err
	}
	out, err := r.run(ctx, path, nil, nil, "rev-parse", "--path-format=absolute", "--git-path", "index")
	if err != nil {
		return "", nil, err
	}
	// Remove only Git's line terminator: whitespace can belong to the path.
	index := strings.TrimSuffix(string(out), "\n")
	dir, err := os.MkdirTemp(filepath.Join(r.path, ".theora"), "index-")
	if err != nil {
		return "", nil, fmt.Errorf("submit temporary index directory: %w", err)
	}
	defer func() {
		if cleanup := os.RemoveAll(dir); cleanup != nil {
			err = errors.Join(err, fmt.Errorf("remove submit temporary index: %w", cleanup))
		}
	}()
	temporary := filepath.Join(dir, "index")
	if err := copySubmitIndex(index, temporary); err != nil {
		return "", nil, err
	}
	env := []string{"GIT_INDEX_FILE=" + temporary}
	if _, err := r.run(ctx, path, nil, env, "add", "-A"); err != nil {
		return "", nil, err
	}
	out, err = r.run(ctx, path, nil, env, "write-tree")
	if err != nil {
		return "", nil, err
	}
	tree = strings.TrimSpace(string(out))
	files, err = r.ChangedFiles(ctx, base, tree)
	if err != nil {
		return "", nil, err
	}
	sort.Strings(files)
	unique := files[:0]
	for _, file := range files {
		if len(unique) == 0 || unique[len(unique)-1] != file {
			unique = append(unique, file)
		}
	}
	return tree, unique, nil
}

// Keep both bytes and mtime: Git uses index mtime to detect racy cached file
// stats. A newer copy would let add trust entries that capture must rehash.
func copySubmitIndex(index, temporary string) error {
	data, err := os.ReadFile(index)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read submit index: %w", err)
	}
	info, err := os.Stat(index)
	if err != nil {
		return fmt.Errorf("stat submit index: %w", err)
	}
	if err := os.WriteFile(temporary, data, 0600); err != nil {
		return fmt.Errorf("copy submit index: %w", err)
	}
	if err := os.Chtimes(temporary, info.ModTime(), info.ModTime()); err != nil {
		return fmt.Errorf("timestamp submit index: %w", err)
	}
	return nil
}
