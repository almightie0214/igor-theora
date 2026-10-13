package engine

import (
	"errors"
	"slices"
)

// Called with the fake repository lock held, matching Local's read-only diff.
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

func contractBudgetDiff(c *gitContract) []string {
	path := c.tree("budget-diff", c.base)
	diff := func(base string) (string, error) {
		return c.git.Local(c.ctx, path, "diff", "--name-only", "-z", base, "--", "theora.budget.json")
	}
	c.write(path, "theora.budget.json", "original\n")
	untracked, err := diff(c.base)
	c.must(err)
	if untracked != "" {
		c.t.Fatal("diff reported an untracked file", untracked)
	}
	base := c.capture(path)
	unchanged, err := diff(base)
	c.must(err)
	c.write(path, "theora.budget.json", "changed\n")
	changed, err := diff(base)
	c.must(err)
	_, err = diff("0000000000000000000000000000000000000000")
	if err == nil {
		c.t.Fatal("diff accepted an unknown commit")
	}
	return []string{unchanged, changed, "unknown commit rejected"}
}
