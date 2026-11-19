package engine

import (
	"context"
	"crypto/sha1"
	"encoding/json"
	"fmt"
)

func (g *fakeGitBound) SnapshotCommit(ctx context.Context, tree, parent string) (string, error) {
	err := g.begin(ctx, "SnapshotCommit", tree, parent)
	defer g.state.mu.Unlock()
	if err != nil {
		return "", err
	}
	files, ok := g.state.trees[tree]
	if !ok {
		return "", fmt.Errorf("unknown snapshot tree %s", tree)
	}
	if _, ok := g.state.commits[parent]; !ok {
		return "", fmt.Errorf("unknown snapshot parent %s", parent)
	}
	return g.state.commit([]string{parent}, files), nil
}

func (s *fakeGitState) changedTrees(base, head string) ([]string, error) {
	files := func(id string) (map[string][]byte, error) {
		if commit, ok := s.commits[id]; ok {
			return commit.files, nil
		}
		if tree, ok := s.trees[id]; ok {
			return tree, nil
		}
		return nil, fmt.Errorf("unknown tree or commit %s", id)
	}
	before, err := files(base)
	if err != nil {
		return nil, err
	}
	after, err := files(head)
	if err != nil {
		return nil, err
	}
	return fakeChanges(before, after), nil
}

// Observes content without creating commits or moving a branch; JSON map order is enough, Git's hash is not.
func (g *fakeGitBound) SubmitTree(ctx context.Context, path, base string) (string, []string, error) {
	err := g.begin(ctx, "SubmitTree", path, base)
	defer g.state.mu.Unlock()
	if err != nil {
		return "", nil, err
	}
	if _, err := g.state.tree(path); err != nil {
		return "", nil, err
	}
	before, ok := g.state.commits[base]
	if !ok {
		return "", nil, fmt.Errorf("unknown submit base %s", base)
	}
	files, err := fakeReadTree(path)
	if err != nil {
		return "", nil, err
	}
	data, err := json.Marshal(files)
	if err != nil {
		return "", nil, err
	}
	tree := fmt.Sprintf("%x", sha1.Sum(data))
	g.state.trees[tree] = fakeClone(files)
	return tree, fakeChanges(before.files, files), nil
}
