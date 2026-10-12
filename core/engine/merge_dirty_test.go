package engine

import (
	"context"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"testing"
)

func newDirtyMerge(t *testing.T, tracked, moved bool) *fixture {
	f := newGitFixture(t, oneTask(), nil)
	if tracked {
		f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
			return writeSubmit("base.txt", "candidate\n"), nil
		})
		f.write("base.txt", "operator changes\n")
	} else {
		f.write("t1.txt", "operator changes\n")
	}
	if moved {
		f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
			f.write("external.txt", "external\n")
			f.gitCmd("add", "external.txt")
			f.gitCmd("commit", "-qm", "Independent change")
			return passReview(), nil
		})
	}
	// A dirty user checkout does not undo main publication.
	f.until(func() bool { return f.task("t1").Status == graph.Done })
	return f
}
