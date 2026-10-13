package engine

import (
	"context"
	"crypto/sha256"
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

func fakeDesignGoal(goal string) error {
	if goal == "" || strings.ContainsAny(goal, "/\\ \t\r\n") || strings.HasPrefix(goal, "-") || goal == "." || goal == ".." {
		return errors.New("goal id")
	}
	return nil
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
func (g *fakeGitBound) CommitGoalDesign(ctx context.Context, path, goal, body string) (string, error) {
	err := g.begin(ctx, "CommitGoalDesign", path, goal, body)
	defer g.state.mu.Unlock()
	if err != nil {
		return "", err
	}
	if err := fakeDesignGoal(goal); err != nil {
		return "", err
	}
	w, err := g.state.tree(path)
	if err != nil {
		return "", err
	}
	integration := filepath.Join(g.state.dir, ".theora", "worktrees", "integration")
	if path != integration || w.branch != "" {
		return "", errors.New("design commit requires the detached integration worktree")
	}
	rel := "docs/design/" + goal + ".md"
	normalized := strings.ReplaceAll(body, "\r\n", "\n")
	if err := fakeWriteDesign(path, rel, normalized); err != nil {
		return "", err
	}
	files := fakeClone(g.state.commits[w.head].files)
	files[rel] = []byte(normalized)
	message := fmt.Sprintf("Design %s\n\nDesign-Hash: %x", goal, sha256.Sum256([]byte(body)))
	id := g.state.commit([]string{w.head}, files, message)
	g.state.setHead(path, id)
	return id, nil
}
func fakeWriteDesign(path, rel, body string) error {
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, dir := range []string{"docs", "docs/design"} {
		info, err := root.Lstat(dir)
		if os.IsNotExist(err) {
			err = root.Mkdir(dir, 0700)
		} else if err == nil && !info.IsDir() {
			return errors.New("design parent must be a directory without links")
		}
		if err != nil {
			return err
		}
	}
	info, err := root.Lstat(rel)
	if err == nil && !info.Mode().IsRegular() {
		return errors.New("design file must be regular without links")
	}
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	const draft = "docs/design/.goal-design-new"
	file, err := root.OpenFile(draft, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(draft)
	_, writeErr := file.WriteString(body)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return root.Rename(draft, rel)
}
func (g *fakeGitBound) LatestDesignHash(ctx context.Context, goal, head string) (string, error) {
	err := g.begin(ctx, "LatestDesignHash", goal, head)
	defer g.state.mu.Unlock()
	if err != nil {
		return "", err
	}
	if err := fakeDesignGoal(goal); err != nil {
		return "", err
	}
	if _, ok := g.state.commits[head]; !ok {
		return "", errors.New("unknown design head")
	}
	for _, id := range g.state.history("", head) {
		lines := strings.Split(g.state.commits[id].message, "\n")
		if lines[0] != "Design "+goal {
			continue
		}
		for _, line := range lines[1:] {
			if hash, ok := strings.CutPrefix(line, "Design-Hash: "); ok {
				return hash, nil
			}
		}
		return "", nil
	}
	return "", nil
}
