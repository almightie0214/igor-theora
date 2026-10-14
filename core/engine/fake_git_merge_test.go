package engine

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
)

func (g *fakeGitBound) RefHead(ctx context.Context, ref string) (string, error) {
	err := g.begin(ctx, "RefHead", ref)
	defer g.state.mu.Unlock()
	return g.state.branches[ref], err
}

func (g *fakeGitBound) CasRef(ctx context.Context, ref, next, old string) (gitops.CommandResult, error) {
	err := g.begin(ctx, "CasRef", ref, next, old)
	defer g.state.mu.Unlock()
	if err != nil {
		return gitops.CommandResult{}, err
	}
	if !strings.HasPrefix(ref, "refs/theora/") || strings.ContainsAny(ref, " .") {
		return gitops.CommandResult{}, errors.New("invalid engine ref")
	}
	if actual := g.state.branches[ref]; actual != old {
		return gitops.CommandResult{ExitCode: 1}, &gitops.ErrBranchMoved{Actual: actual}
	}
	g.state.branches[ref] = next
	return gitops.CommandResult{}, nil
}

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
