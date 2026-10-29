package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
)

func (g *fakeGitBound) CommitBudget(ctx context.Context, path string, data []byte, message string) (string, error) {
	err := g.begin(ctx, "CommitBudget", path)
	defer g.state.mu.Unlock()
	if err != nil {
		return "", err
	}
	w, err := g.state.tree(path)
	if err != nil {
		return "", err
	}
	if path != filepath.Join(g.state.dir, ".theora", "worktrees", "integration") || w.branch != "" {
		return "", errors.New("budget commit requires detached integration worktree")
	}
	const rel = "theora.budget.json"
	info, err := os.Lstat(filepath.Join(path, rel))
	if err == nil && !info.Mode().IsRegular() {
		return "", errors.New("budget file must be regular without links")
	}
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(path, rel), data, 0600); err != nil {
		return "", err
	}
	files := fakeClone(g.state.commits[w.head].files)
	files[rel] = data
	id := g.state.commit([]string{w.head}, files, message)
	g.state.setHead(path, id)
	return id, nil
}
