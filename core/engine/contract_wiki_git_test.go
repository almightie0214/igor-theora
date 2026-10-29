package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
)

func wikiFakeFiles(files map[string][]byte) map[string]gitops.WikiFile {
	result := map[string]gitops.WikiFile{}
	for name, data := range files {
		if strings.HasPrefix(name, "docs/wiki/") {
			result[name] = gitops.WikiFile{Kind: "file", Data: append([]byte(nil), data...)}
		}
	}
	return result
}

func (g *fakeGitBound) WikiAt(ctx context.Context, head string) (map[string]gitops.WikiFile, error) {
	err := g.begin(ctx, "WikiAt", head)
	defer g.state.mu.Unlock()
	return wikiFakeFiles(g.state.commits[head].files), err
}

func (g *fakeGitBound) WikiWorktree(ctx context.Context, tree string) (map[string]gitops.WikiFile, error) {
	err := g.begin(ctx, "WikiWorktree", tree)
	defer g.state.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if _, err := g.state.tree(tree); err != nil {
		return nil, err
	}
	files, err := fakeReadTree(tree)
	return wikiFakeFiles(files), err
}

func (g *fakeGitBound) WikiHistory(ctx context.Context, head string) (map[string]bool, string, error) {
	err := g.begin(ctx, "WikiHistory", head)
	defer g.state.mu.Unlock()
	goals, base, order := map[string]bool{}, "", 0
	for id := range g.state.ancestors(head) {
		commit := g.state.commits[id]
		if !strings.HasPrefix(commit.message, "Wiki ") {
			continue
		}
		for _, line := range strings.Split(commit.message, "\n") {
			if value, ok := strings.CutPrefix(line, "Wiki-Goals: "); ok {
				for _, goal := range strings.Fields(value) {
					goals[goal] = true
				}
			}
			if value, ok := strings.CutPrefix(line, "Wiki-Base: "); ok && commit.order > order {
				base, order = value, commit.order
			}
		}
	}
	return goals, base, err
}

func (g *fakeGitBound) CommitWiki(ctx context.Context, tree, base string, run int64, goals []string) (string, error) {
	err := g.begin(ctx, "CommitWiki", tree, base, run, goals)
	defer g.state.mu.Unlock()
	if err != nil {
		return "", err
	}
	w, err := g.state.tree(tree)
	if err != nil {
		return "", err
	}
	ignore := filepath.Join(tree, "docs", "wiki", ".gitignore")
	if _, err := os.Lstat(ignore); os.IsNotExist(err) {
		if err := os.WriteFile(ignore, []byte(".obsidian/\n"), 0600); err != nil {
			return "", err
		}
	} else if err != nil {
		return "", err
	}
	files, err := fakeReadTree(tree)
	if err != nil {
		return "", err
	}
	staged := fakeClone(g.state.commits[w.head].files)
	for name := range staged {
		if strings.HasPrefix(name, "docs/wiki/") {
			delete(staged, name)
		}
	}
	for name, data := range files {
		if strings.HasPrefix(name, "docs/wiki/") {
			staged[name] = data
		}
	}
	message := fmt.Sprintf("Wiki %d\n\nWiki-Base: %s\nWiki-Goals: %s", run, base, strings.Join(goals, " "))
	id := g.state.commit([]string{w.head}, staged, message)
	g.state.setHead(tree, id)
	g.state.branches[fmt.Sprintf("refs/theora-wiki/%d", run)] = id
	return id, nil
}

func (g *fakeGitBound) ReleaseWiki(ctx context.Context, run int64) error {
	err := g.begin(ctx, "ReleaseWiki", run)
	defer g.state.mu.Unlock()
	if err != nil {
		return err
	}
	if run < 1 {
		return fmt.Errorf("wiki release requires a run")
	}
	delete(g.state.branches, fmt.Sprintf("refs/theora-wiki/%d", run))
	return nil
}
