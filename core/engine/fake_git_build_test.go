package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
)

func (g *fakeGitBound) CommitExists(ctx context.Context, id string) (bool, error) {
	err := g.begin(ctx, "CommitExists", id)
	defer g.state.mu.Unlock()
	_, ok := g.state.commits[id]
	return ok, err
}

func (g *fakeGitBound) CommitsBetween(ctx context.Context, revision, head string) ([]string, error) {
	err := g.begin(ctx, "CommitsBetween", revision, head)
	defer g.state.mu.Unlock()
	if err != nil {
		return nil, err
	}
	for _, id := range []string{revision, head} {
		if _, ok := g.state.commits[id]; !ok {
			return nil, errors.New("unknown range commit")
		}
	}
	before := g.state.ancestors(revision)
	var commits []string
	for id := range g.state.ancestors(head) {
		if !before[id] {
			commits = append(commits, id)
		}
	}
	slices.Sort(commits)
	return commits, nil
}

func (g *fakeGitBound) BuildChanged(ctx context.Context, base, head string) (bool, error) {
	err := g.begin(ctx, "BuildChanged", base, head)
	defer g.state.mu.Unlock()
	for _, name := range fakeChanges(g.state.commits[base].files, g.state.commits[head].files) {
		if strings.HasSuffix(name, ".go") || strings.HasPrefix(name, "web/") || name == "go.mod" || name == "go.sum" {
			return true, err
		}
	}
	return false, err
}
