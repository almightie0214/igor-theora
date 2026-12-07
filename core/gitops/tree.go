package gitops

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// WorktreeFiles returns the sorted, unique slash paths of existing tracked
// and non-ignored untracked files relative to root, which must be in a worktree.
// Cacheable Go tests must not select their inputs with this list: the test
// cache cannot see the index, .gitignore, .git/info/exclude, or global
// excludes read by the Git subprocess.
func WorktreeFiles(ctx context.Context, root string) ([]string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	executable, err := gitExecutable()
	if err != nil {
		return nil, err
	}
	r := &Repo{executable: executable}
	inside, err := r.run(ctx, root, nil, nil, "rev-parse", "--is-inside-work-tree")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(string(inside)) != "true" {
		return nil, errors.New("root must be in a Git worktree")
	}
	var out bytes.Buffer
	if _, _, err := r.executeGit(ctx, root, nil, nil, &out, outputLimit/2, "ls-files", "-z", "--cached", "--others", "--exclude-standard"); err != nil {
		return nil, err
	}
	names := nulNames(out.Bytes())
	slices.Sort(names)
	files := names[:0]
	for _, name := range slices.Compact(names) {
		exists, err := worktreeFileExists(root, name)
		if err != nil {
			return nil, err
		}
		if exists {
			files = append(files, name)
		}
	}
	return files, nil
}

// An indexed directory can have been replaced by a symlink or file. Do not
// descend through it, but keep symlink entries themselves for the consumers.
func worktreeFileExists(dir, name string) (bool, error) {
	if strings.HasSuffix(name, "/") {
		return false, nil // Git reports an untracked embedded repository as a directory.
	}
	for {
		part, rest, hasChild := strings.Cut(name, "/")
		dir = filepath.Join(dir, part)
		info, err := os.Lstat(dir)
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !hasChild {
			return !info.IsDir(), nil
		}
		if !info.IsDir() {
			return false, nil
		}
		name = rest
	}
}

func nulNames(out []byte) []string {
	if len(out) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
}
