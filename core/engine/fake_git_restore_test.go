package engine

import (
	"context"
	"errors"
	"slices"
)

func (g *fakeGitBound) TreeChanges(ctx context.Context, path, source string) ([]string, error) {
	err := g.begin(ctx, "TreeChanges", path, source)
	defer g.state.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return g.treeChanges(path, source)
}

func (g *fakeGitBound) treeChanges(path, source string) ([]string, error) {
	w, err := g.state.tree(path)
	if err != nil {
		return nil, err
	}
	base, ok := g.state.commits[source]
	if !ok {
		return nil, errors.New("unknown tree comparison commit")
	}
	files, err := fakeReadTree(path)
	if err != nil {
		return nil, err
	}
	paths := fakeChanges(base.files, files)
	if w.head != source {
		paths = append(paths, "HEAD")
		slices.Sort(paths)
	}
	return paths, nil
}

func (g *fakeGitBound) RestoreTree(ctx context.Context, path, source string) ([]string, error) {
	err := g.begin(ctx, "RestoreTree", path, source)
	defer g.state.mu.Unlock()
	if err != nil {
		return nil, err
	}
	paths, err := g.treeChanges(path, source)
	if err != nil || len(paths) == 0 {
		return paths, err
	}
	if err := fakeWriteTree(path, g.state.commits[source].files); err != nil {
		return nil, err
	}
	g.state.setHead(path, source)
	return paths, nil
}
