package gitops

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
)

// The run and its read-only checkout must describe the same commit.
func (r *Repo) addDetachedTree(ctx context.Context, path, base string) error {
	if err := commitID(base); err != nil {
		return err
	}
	path, err := r.detachedPath(path)
	if err != nil {
		return err
	}
	return r.createTree(ctx, path, "", "worktree", "add", "--detach", path, base)
}

func (r *Repo) removeDetachedTree(ctx context.Context, path string) error {
	path, err := r.detachedPath(path)
	if err != nil {
		return err
	}
	return r.removeTree(ctx, path, "")
}

func (r *Repo) detachedPath(path string) (string, error) {
	if filepath.Base(filepath.Dir(path)) == "tmp" {
		name := filepath.Base(path)
		stem := strings.TrimSuffix(strings.TrimSuffix(name, "-gate-base"), "-cli")
		digits := strings.TrimPrefix(stem, "run-")
		if !decimalID(digits) || (name != "run-"+digits+"-gate-base" && name != "run-"+digits+"-cli") {
			return "", errors.New("temporary detached worktree requires run-<id>-gate-base or run-<id>-cli")
		}
		return r.treeAreaPath(path, "tmp")
	}
	path, err := r.treePath(path)
	if err != nil {
		return "", err
	}
	name := filepath.Base(path)
	digits := strings.TrimPrefix(name, "designer-")
	chatTree := digits != name && decimalID(digits)
	if name != "build" && name != "release" && name != "designer" && name != "retro" && name != "check" && name != "grade" && name != "wiki" && !chatTree {
		return "", errors.New("empty branch requires the build, release, designer, designer-<chat>, retro, check, grade, wiki detached worktree")
	}
	return path, nil
}

func decimalID(value string) bool {
	return len(value) > 0 && value[0] >= '1' && value[0] <= '9' && strings.Trim(value, "0123456789") == ""
}
