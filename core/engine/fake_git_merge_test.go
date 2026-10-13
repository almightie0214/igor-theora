package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
)

func (s *fakeGitState) mergeFiles(head, candidate string) (map[string][]byte, []string) {
	base := s.commits[s.base(head, candidate)].files
	left, right := s.commits[head].files, s.commits[candidate].files
	out := fakeClone(left)
	var conflicts []string
	for _, name := range fakeChanges(base, right) {
		lv, lp := left[name]
		rv, rp := right[name]
		bv, bp := base[name]
		changed := lp != bp || !bytes.Equal(lv, bv)
		if changed && (lp != rp || !bytes.Equal(lv, rv)) {
			conflicts = append(conflicts, name)
			continue
		}
		if rp {
			out[name] = bytes.Clone(rv)
		} else {
			delete(out, name)
		}
	}
	return out, conflicts
}
func (g *fakeGitBound) Merge(ctx context.Context, path, head, candidate string) (string, error) {
	err := g.begin(ctx, "Merge", path, head, candidate)
	defer g.state.mu.Unlock()
	if err != nil {
		return "", err
	}
	if g.state.ancestors(candidate)[head] {
		return candidate, nil
	}
	if err := fakeWriteTree(path, g.state.commits[head].files); err != nil {
		return "", err
	}
	g.state.setHead(path, head)
	if g.state.ancestors(head)[candidate] {
		return "", errors.New("empty merge commit")
	}
	files, conflicts := g.state.mergeFiles(head, candidate)
	if len(conflicts) > 0 {
		return "", &gitops.ErrMergeConflict{Files: conflicts}
	}
	if err := fakeWriteTree(path, files); err != nil {
		return "", err
	}
	id := g.state.commit([]string{head, candidate}, files, "Merge task candidate")
	g.state.setHead(path, id)
	return id, nil
}
func (g *fakeGitBound) MergeHead(ctx context.Context, path, commit string) ([]string, error) {
	err := g.begin(ctx, "MergeHead", path, commit)
	defer g.state.mu.Unlock()
	if err != nil {
		return nil, err
	}
	w, err := g.state.tree(path)
	if err != nil {
		return nil, err
	}
	if w.pending {
		return slices.Clone(w.files), nil
	}
	files, err := fakeReadTree(path)
	if err != nil {
		return nil, err
	}
	if len(fakeChanges(g.state.commits[w.head].files, files)) > 0 {
		return nil, gitops.ErrMergeRefused
	}
	if g.state.ancestors(w.head)[commit] {
		return nil, nil
	}
	merged, conflicts := g.state.mergeFiles(w.head, commit)
	for _, name := range conflicts {
		ours := g.state.commits[w.head].files[name]
		theirs := g.state.commits[commit].files[name]
		merged[name] = []byte("<<<<<<< HEAD\n" + fakeMarkerBody(ours) + "=======\n" + fakeMarkerBody(theirs) + ">>>>>>> " + commit + "\n")
	}
	if err := fakeWriteTree(path, merged); err != nil {
		return nil, err
	}
	if len(conflicts) > 0 {
		w.pending, w.target, w.files = true, commit, slices.Clone(conflicts)
		g.state.worktrees[path] = w
		return conflicts, nil
	}
	id := g.state.commit([]string{w.head, commit}, merged, "Merge commit '"+commit+"' into "+w.branch)
	g.state.setHead(path, id)
	return nil, nil
}
func fakeMarkerBody(data []byte) string {
	if len(data) == 0 || data[len(data)-1] == '\n' {
		return string(data)
	}
	return string(data) + "\n"
}
func (g *fakeGitBound) PendingMerge(ctx context.Context, path string) bool {
	err := g.begin(ctx, "PendingMerge", path)
	defer g.state.mu.Unlock()
	return err == nil && g.state.worktrees[path].pending
}
func (g *fakeGitBound) ConflictFiles(ctx context.Context, path string) ([]string, error) {
	err := g.begin(ctx, "ConflictFiles", path)
	defer g.state.mu.Unlock()
	return slices.Clone(g.state.worktrees[path].files), err
}
func (g *fakeGitBound) AbortMerge(ctx context.Context, path string) error {
	err := g.begin(ctx, "AbortMerge", path)
	defer g.state.mu.Unlock()
	if err != nil {
		return err
	}
	w, err := g.state.tree(path)
	if err != nil {
		return err
	}
	if !w.pending {
		return errors.New("no merge to abort")
	}
	if err := fakeWriteTree(path, g.state.commits[w.head].files); err != nil {
		return err
	}
	g.state.setHead(path, w.head)
	return nil
}

func (g *fakeGitBound) ResolveBudgetConflict(ctx context.Context, path string) (bool, error) {
	err := g.begin(ctx, "ResolveBudgetConflict", path)
	defer g.state.mu.Unlock()
	if err != nil {
		return false, err
	}
	w, err := g.state.tree(path)
	if err != nil {
		return false, err
	}
	const name = "theora.budget.json"
	if !w.pending || !slices.Contains(w.files, name) {
		return false, nil
	}
	keys, left, err := fakeParseBudget(g.state.commits[w.head].files[name])
	if err != nil {
		return false, nil
	}
	_, right, err := fakeParseBudget(g.state.commits[w.target].files[name])
	if err != nil {
		return false, nil
	}
	var data strings.Builder
	data.WriteString("{\n")
	for i, key := range keys {
		fmt.Fprintf(&data, "  %q: %d", key, max(left[key], right[key]))
		if i+1 != len(keys) {
			data.WriteByte(',')
		}
		data.WriteByte('\n')
	}
	data.WriteString("}\n")
	if err := os.WriteFile(filepath.Join(path, name), []byte(data.String()), 0600); err != nil {
		return false, err
	}
	w.files = slices.DeleteFunc(w.files, func(file string) bool { return file == name })
	g.state.worktrees[path] = w
	return true, nil
}

// Keep the validation and key order identical to gitops.parseMergeBudget.
func fakeParseBudget(data []byte) ([]string, map[string]int, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	opening, err := decoder.Token()
	if err != nil || opening != json.Delim('{') {
		return nil, nil, errors.New("budget must be an object")
	}
	remaining := map[string]bool{"core_lines": true, "core_package_lines": true,
		"cmd_theora_lines": true, "core_packages": true, "sqlite_tables": true}
	values := make(map[string]int)
	var keys []string
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return nil, nil, err
		}
		name, _ := key.(string)
		if !remaining[name] {
			return nil, nil, errors.New("unknown or duplicate budget key")
		}
		var value int
		if err := decoder.Decode(&value); err != nil {
			return nil, nil, err
		}
		if value <= 0 {
			return nil, nil, errors.New("budget value must be a positive integer")
		}
		keys = append(keys, name)
		values[name] = value
		delete(remaining, name)
	}
	if _, err := decoder.Token(); err != nil {
		return nil, nil, err
	}
	if len(remaining) != 0 {
		return nil, nil, errors.New("missing budget keys")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, nil, errors.New("budget must contain one object")
	}
	return keys, values, nil
}
