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

func contractCommitBudget(c *gitContract) []any {
	path, err := c.git.PrepareGoalDesign(c.ctx, c.base)
	c.must(err)
	data := []byte("{\"core_lines\":110}\n")
	id, err := c.git.CommitBudget(c.ctx, path, data, "Budget g/t\n\nBudget-Grant: core_lines 100→110")
	c.must(err)
	files, err := c.git.ChangedFiles(c.ctx, c.base, id)
	c.must(err)
	body, err := c.git.FileAt(c.ctx, id, "theora.budget.json")
	c.must(err)
	_, bad := c.git.CommitBudget(c.ctx, c.tree("wrong", c.base), data, "Budget g/t")
	return []any{len(c.parents(id)) == 1, c.parents(id)[0] == c.base, len(files) == 1 && files[0] == "theora.budget.json", string(body) == string(data), c.treeHead(path) == id, bad != nil}
}
