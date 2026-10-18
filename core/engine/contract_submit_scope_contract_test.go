package engine

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/graph"
	"slices"
	"strings"
	"testing"
)

func contractSubmitTree(c *gitContract) []any {
	path := c.tree("task", c.base)
	c.write(path, "base.txt", "changed\n")
	c.write(path, "new.txt", "new\n")
	tree, files, err := c.git.SubmitTree(c.ctx, path, c.base)
	c.must(err)
	c.checkID(tree)
	again, names, err := c.git.SubmitTree(c.ctx, path, c.base)
	c.must(err)
	mainSame, taskSame := c.head(c.git) == c.base, c.treeHead(path) == c.base
	ctx, cancel := context.WithCancel(c.ctx)
	cancel()
	_, _, err = c.git.SubmitTree(ctx, path, c.base)
	cancelled := errors.Is(err, context.Canceled)
	after, afterFiles, err := c.git.SubmitTree(c.ctx, path, c.base)
	c.must(err)
	afterSame := after == tree && slices.Equal(files, afterFiles) && c.treeHead(path) == c.base && c.head(c.git) == c.base
	c.write(path, "new.txt", "different\n")
	changed, _, err := c.git.SubmitTree(c.ctx, path, c.base)
	c.must(err)
	id := c.capture(path)
	return []any{tree == again, slices.Equal(files, names), strings.Join(files, ","), mainSame, taskSame,
		cancelled, afterSame, changed != tree, c.changes(c.base, id), c.treeHead(path) == id}
}

func (g scopeSnapshotGit) SubmitTree(ctx context.Context, path, base string) (string, []string, error) {
	tree, files, err := g.Git.SubmitTree(ctx, path, base)
	if err == nil {
		g.files <- slices.Clone(files)
	}
	return tree, files, err
}

func TestSubmitScope(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1", Allowed: []string{"src/main.go"}}}, nil)
	snapshots := make(chan []string, 4)
	f.deps.Git = scopeSnapshotGit{Git: f.git, files: snapshots}
	f.e = New(f.deps)
	installScopeFlow(t, f, "grounds")
	f.done()
	checkScopeFlow(t, f, "grounds")
	if len(snapshots) != 2 {
		t.Fatalf("submit did not stop for a notice and resubmit: %d snapshots", len(snapshots))
	}
	want := []string{"src/main.go", "src/setup_test.go"}
	for len(snapshots) > 0 {
		if got := awaitSignal(t, f.waitCtx, snapshots); !slices.Equal(got, want) {
			t.Fatalf("consumed submit files %v != candidate/review files %v", got, want)
		}
	}

	if f.provider.count("t1/implementer") != 2 || f.provider.count("t1/reviewer") != 1 {
		t.Fatal("real boundary skipped notice or review")
	}
}

type scopeSnapshotGit struct {
	Git
	files chan []string
}
