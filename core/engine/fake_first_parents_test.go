package engine

import (
	"context"
	"fmt"
	"slices"
)

func (g *fakeGitBound) FirstParents(ctx context.Context, head string) ([]string, error) {
	defer g.state.mu.Unlock()
	if err := g.begin(ctx, "FirstParents", head); err != nil {
		return nil, err
	}
	var result []string
	for head != "" {
		c, ok := g.state.commits[head]
		if !ok {
			return nil, fmt.Errorf("unknown commit %s", head)
		}
		result = append(result, head)
		head = ""
		if len(c.parents) > 0 {
			head = c.parents[0]
		}
	}
	return result, nil
}

func contractFirstParents(c *gitContract) []any {
	leftPath := c.tree("left", c.base)
	c.write(leftPath, "left.txt", "left\n")
	left := c.capture(leftPath)
	rightPath := c.tree("right", c.base)
	c.write(rightPath, "right.txt", "right\n")
	right := c.capture(rightPath)
	path, err := c.git.PrepareIntegration(c.ctx)
	c.must(err)
	merged, err := c.git.Merge(c.ctx, path, left, right)
	c.must(err)
	history, err := c.git.FirstParents(c.ctx, merged)
	c.must(err)
	base, err := c.git.FirstParents(c.ctx, c.base)
	c.must(err)
	_, err = c.git.FirstParents(c.ctx, "--all")
	return []any{len(history) == len(base)+2, history[0] == merged, history[1] == left, slices.Equal(history[2:], base), !slices.Contains(history, right), err != nil}
}
