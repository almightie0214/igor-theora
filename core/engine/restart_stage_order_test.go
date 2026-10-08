package engine

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestRestartStageMaterialMismatchResets(t *testing.T) {
	t.Parallel()
	for _, cause := range []string{"missing candidate", "nested gate without merge", "worktree", "base"} {
		t.Run(cause, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			a := seedSubmittedAttempt(t, f)
			if cause != "missing candidate" {
				if err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) }); err != nil {
					t.Fatal(err)
				}
			}
			switch cause {
			case "nested gate without merge":
				a.worktree = filepath.Join(f.dir, ".theora", "worktrees", "integration")
			case "worktree":
				a.worktree = filepath.Join(f.dir, "wrong")
			case "base":
				a.base = a.candidate
			}
			startStageRow(t, f, a, "gate")
			f.e = New(f.deps)
			if err := f.e.Reset(f.ctx); err != nil {
				t.Fatal(err)
			}
			if task := f.task("t1"); task.Status != graph.ReadyStatus || task.Attempt != 1 {
				t.Fatalf("invalid material continued: %+v", task)
			}
			if len(f.e.continued) != 0 || !strings.Contains(f.log.String(), `"level":"WARN"`) {
				t.Fatal("missing task-only reset warning")
			}
		})
	}
}
