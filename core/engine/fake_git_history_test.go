package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
)

func fakeCaptureMessage(m gitops.Message) (string, error) {
	summary, _, _ := strings.Cut(m.Summary, "\n")
	summary = strings.TrimSpace(summary)
	if summary == "" || m.Task == "" || strings.ContainsAny(m.Task, "\r\n") || m.Attempt < 1 || m.Round < 1 {
		return "", errors.New("candidate message needs a summary, task, positive attempt and round")
	}
	runes := []rune(summary)
	if len(runes) > 72 {
		summary = string(runes[:71]) + "…"
	}
	return fmt.Sprintf("%s\n\nTask: %s\nAttempt: %d\nRound: %d\n", summary, m.Task, m.Attempt, m.Round), nil
}

func (g *fakeGitBound) Salvage(ctx context.Context, path, base, patch string) (int, error) {
	err := g.begin(ctx, "Salvage", path, base, patch)
	defer g.state.mu.Unlock()
	if err != nil {
		return 0, err
	}
	if _, err := g.state.tree(path); err != nil {
		return 0, err
	}
	commit, ok := g.state.commits[base]
	if !ok {
		return 0, errors.New("unknown salvage base")
	}
	files, err := fakeReadTree(path)
	if err != nil {
		return 0, err
	}
	var data strings.Builder
	for _, name := range fakeChanges(commit.files, files) {
		fmt.Fprintf(&data, "file %q\n- %q\n+ %q\n", name, commit.files[name], files[name])
	}
	if err := os.MkdirAll(filepath.Dir(patch), 0700); err != nil {
		return 0, err
	}
	if err := os.WriteFile(patch, []byte(data.String()), 0600); err != nil {
		return 0, err
	}
	return data.Len(), nil
}

func (s *fakeGitState) history(from, to string) []string {
	left, right := s.ancestors(from), s.ancestors(to)
	var ids []string
	for id := range right {
		if !left[id] {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, func(a, b string) int { return s.commits[b].order - s.commits[a].order })
	return ids
}
func (g *fakeGitBound) UpstreamLog(ctx context.Context, from, to string) ([]string, error) {
	err := g.begin(ctx, "UpstreamLog", from, to)
	defer g.state.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if _, ok := g.state.commits[from]; !ok {
		return nil, errors.New("unknown log start")
	}
	if _, ok := g.state.commits[to]; !ok {
		return nil, errors.New("unknown log end")
	}
	var lines []string
	for _, id := range g.state.history(from, to) {
		message, _, _ := strings.Cut(g.state.commits[id].message, "\n")
		lines = append(lines, id[:12]+" "+message)
		if len(lines) == 50 {
			break
		}
	}
	return lines, nil
}

func (g *fakeGitBound) PrepareGoalDesign(ctx context.Context, start string) (string, error) {
	err := g.begin(ctx, "PrepareGoalDesign", start)
	defer g.state.mu.Unlock()
	if err != nil {
		return "", err
	}
	commit, ok := g.state.commits[start]
	if !ok {
		return "", errors.New("unknown design start")
	}
	path := filepath.Join(g.state.dir, ".theora", "worktrees", "integration")
	if err := os.RemoveAll(path); err != nil {
		return "", err
	}
	if err := fakeWriteTree(path, commit.files); err != nil {
		return "", err
	}
	if err := os.WriteFile(path+".owner", nil, 0600); err != nil {
		return "", err
	}
	g.state.worktrees[path] = fakeWorktree{head: start, dir: path}
	return path, nil
}
