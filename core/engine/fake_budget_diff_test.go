package engine

import (
	"errors"
	"slices"
)

// Called with the fake repository lock held, like Local's read-only diff.
func (g *fakeGitBound) localBudgetDiff(path, base string) (string, error) {
	w, err := g.state.tree(path)
	if err != nil {
		return "", err
	}
	c, ok := g.state.commits[base]
	if !ok {
		return "", errors.New("unknown diff commit")
	}
	_, inBase := c.files["theora.budget.json"]
	_, tracked := g.state.commits[w.head].files["theora.budget.json"]
	if !inBase && !tracked {
		return "", nil
	}
	files, err := fakeReadTree(path)
	if err != nil {
		return "", err
	}
	if slices.Contains(fakeChanges(c.files, files), "theora.budget.json") {
		return "theora.budget.json\x00", nil
	}
	return "", nil
}
