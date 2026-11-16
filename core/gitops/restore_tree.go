package gitops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type treeChanges struct {
	paths, tracked, added, untracked []string
	head                             string
}

// TreeChanges compares both the index and worktree with the reviewed commit.
func (r *Repo) TreeChanges(ctx context.Context, worktree, source string) ([]string, error) {
	if err := commitID(source); err != nil {
		return nil, err
	}
	path, err := r.treePath(worktree)
	if err != nil {
		return nil, err
	}
	changes, err := r.readTreeChanges(ctx, path, source)
	return changes.paths, err
}

func (r *Repo) readTreeChanges(ctx context.Context, path, source string) (treeChanges, error) {
	var changes treeChanges
	for _, args := range [][]string{
		{"diff", "--name-status", "--no-renames", "--no-ext-diff", "--no-textconv", "-z", source, "--"},
		{"diff", "--cached", "--name-status", "--no-renames", "-z", source, "--"},
	} {
		out, err := r.run(ctx, path, nil, []string{"GIT_OPTIONAL_LOCKS=0"}, args...)
		if err != nil {
			return treeChanges{}, err
		}
		fields := nulNames(out)
		for i := 0; i+1 < len(fields); i += 2 {
			changes.tracked = append(changes.tracked, fields[i+1])
			if fields[i] == "A" {
				changes.added = append(changes.added, fields[i+1])
			}
		}
	}
	out, err := r.run(ctx, path, nil, nil, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return treeChanges{}, err
	}
	changes.untracked = nulNames(out)
	out, err = r.run(ctx, path, nil, nil, "rev-parse", "HEAD", source+"^{commit}")
	if err != nil {
		return treeChanges{}, err
	}
	ids := strings.Fields(string(out))
	if len(ids) != 2 || ids[1] != source {
		return treeChanges{}, errors.New("source must identify a commit")
	}
	changes.head = ids[0]
	slices.Sort(changes.tracked)
	changes.tracked = slices.Compact(changes.tracked)
	slices.Sort(changes.added)
	changes.added = slices.Compact(changes.added)
	changes.paths = append(append([]string(nil), changes.tracked...), changes.untracked...)
	if changes.head != source {
		changes.paths = append(changes.paths, "HEAD")
	}
	slices.Sort(changes.paths)
	changes.paths = slices.Compact(changes.paths)
	return changes, nil
}

// RestoreTree only restores engine-owned Task worktrees, leaving ignored files alone.
func (r *Repo) RestoreTree(ctx context.Context, worktree, source string) ([]string, error) {
	if err := commitID(source); err != nil {
		return nil, err
	}
	path, err := r.taskTree(ctx, worktree)
	if err != nil {
		return nil, err
	}
	changes, err := r.readTreeChanges(ctx, path, source)
	if err != nil || len(changes.paths) == 0 {
		return changes.paths, err
	}
	if changes.head != source {
		owner, err := os.ReadFile(path + ".owner")
		if err != nil {
			return nil, err
		}
		if _, err := r.run(ctx, path, nil, nil, "update-ref", "refs/heads/"+string(owner), source, changes.head); err != nil {
			return nil, err
		}
	}
	if err := removeTreeUntracked(path, changes.untracked); err != nil {
		return nil, err
	}
	// Remove source-absent entries before restoring source files: Git otherwise
	// attempts directory-to-file checkout before removing the indexed children.
	if err := r.restoreTreePaths(ctx, path, source, changes.added); err != nil {
		return nil, err
	}
	if err := removeTreeEmptyParents(path, changes.added); err != nil {
		return nil, err
	}
	remaining := slices.DeleteFunc(slices.Clone(changes.tracked), func(name string) bool {
		return slices.Contains(changes.added, name)
	})
	if err := r.restoreTreePaths(ctx, path, source, remaining); err != nil {
		return nil, err
	}
	after, err := r.readTreeChanges(ctx, path, source)
	if err != nil {
		return nil, err
	}
	if len(after.paths) != 0 {
		return nil, fmt.Errorf("worktree differs after restoration: %q", after.paths)
	}
	return changes.paths, nil
}

func removeTreeUntracked(path string, names []string) error {
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, name := range names {
		if err := root.Remove(name); err != nil {
			return fmt.Errorf("remove untracked path %q: %w", name, err)
		}
		removeEmptyParents(root, name)
	}
	return nil
}

func (r *Repo) restoreTreePaths(ctx context.Context, path, source string, names []string) error {
	if len(names) == 0 {
		return nil
	}
	input := strings.NewReader(strings.Join(names, "\x00") + "\x00")
	_, err := r.run(ctx, path, input, nil, "--literal-pathspecs", "restore", "--source="+source, "--staged", "--worktree", "--pathspec-from-file=-", "--pathspec-file-nul")
	return err
}

func removeTreeEmptyParents(path string, names []string) error {
	if len(names) == 0 {
		return nil
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, name := range names {
		removeEmptyParents(root, name)
	}
	return nil
}

func removeEmptyParents(root *os.Root, name string) {
	// Empty ancestors can otherwise obstruct a directory-to-file restoration.
	for parent := filepath.Dir(name); parent != "."; parent = filepath.Dir(parent) {
		if err := root.Remove(parent); err != nil {
			break
		}
	}
}
