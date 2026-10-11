package engine

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestSettingsReloadSharedPaths(t *testing.T) {
	// Sequential: Later admissions must use the shared-path settings changed while the first Task is running.
	t.Parallel()
	f := newFixture(t, []graph.Task{
		{ID: "t1", Touches: []string{"t1.txt", "docs/core/DESIGN.md"}},
		{ID: "t2", Touches: []string{"t2.txt", "docs/core/DESIGN.md"}},
	}, nil)
	f.e.deps.Limits.MaxParallelTasks = 2
	f.e.deps.Limits.SharedPaths = []string{"theora.budget.json"}
	first, second, release := make(chan struct{}, 1), make(chan struct{}, 1), make(chan struct{})
	for _, entry := range []struct {
		id      string
		entered chan struct{}
	}{{"t1", first}, {"t2", second}} {
		f.provider.set(entry.id+"/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
			entry.entered <- struct{}{}
			select {
			case <-release:
				return writeSubmit(entry.id+".txt", "done\n"), nil
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
		})
	}
	f.tick()
	awaitSignal(t, first)
	if f.task("t2").Status != graph.ReadyStatus {
		t.Fatal("overlapping docs did not block", f.task("t2"))
	}
	s := f.e.settings()
	s.Limits.SharedPaths = slices.Clone(s.Limits.SharedPaths)
	useSettings(f, s)
	f.tick()
	if strings.Contains(f.log.String(), `"msg":"settings reloaded"`) || f.task("t2").Status != graph.ReadyStatus {
		t.Fatal("equal list changed settings", f.log.String())
	}
	s.Limits.SharedPaths = []string{"docs/", "theora.budget.json"}
	useSettings(f, s)
	f.tick()
	awaitSignal(t, second)
	if f.task("t1").Status != graph.Running || f.task("t2").Status != graph.Running {
		t.Fatal("next admission did not use shared paths")
	}
	requireText(t, f.log.String(), `"changed":["limits"]`)
	f.tick()
	if strings.Count(f.log.String(), `"msg":"settings reloaded"`) != 1 {
		t.Fatal(f.log.String())
	}
	close(release)
	f.done()
}
