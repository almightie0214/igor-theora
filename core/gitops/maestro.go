package gitops

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
)

// Maestro uses the same ownership and registration checks as integration, but
// takes an explicit head so the run and its read-only checkout describe one commit.
func (r *Repo) addMaestroTree(ctx context.Context, path, base string) error {
	if err := commitID(base); err != nil {
		return err
	}
	path, err := r.maestroPath(path)
	if err != nil {
		return err
	}
	return r.createTree(ctx, path, "", "worktree", "add", "--detach", path, base)
}

func (r *Repo) removeMaestroTree(ctx context.Context, path string) error {
	path, err := r.maestroPath(path)
	if err != nil {
		return err
	}
	return r.removeTree(ctx, path, "")
}

func (r *Repo) maestroPath(path string) (string, error) {
	path, err := r.treePath(path)
	if err != nil {
		return "", err
	}
	name := filepath.Base(path)
	digits := strings.TrimPrefix(name, "designer-")
	chatTree := digits != name && len(digits) > 0 && digits[0] >= '1' && digits[0] <= '9' && strings.Trim(digits, "0123456789") == ""
	if name != "maestro" && name != "build" && name != "release" && name != "designer" && name != "retro" && !chatTree {
		return "", errors.New("empty branch requires the maestro, build, release, designer, designer-<chat>, retro detached worktree")
	}
	return path, nil
}
