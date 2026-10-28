package engine

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
)

func caseRebuildDependencyRevision(t *testing.T) {
	for _, outcome := range []string{"success", "failure"} {
		t.Run(outcome, func(t *testing.T) {
			t.Parallel()
			tasks := twoReviewTasks()
			tasks[0].SwitchOnMerge, tasks[0].Touches = true, []string{"core/first.go"}
			f := newFixture(t, tasks, []graph.Edge{{From: "t1", To: "t2"}})
			f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
				return writeSubmit("core/first.go", "engine change\n"), nil
			})
			enableBuild(f)
			s := &testSwitch{enabled: true}
			f.deps.Switch, f.e.deps.Switch = s, s
			entered, release := make(chan struct{}), make(chan struct{})
			build := f.deps.BuildCommand
			calls := 0
			f.e.deps.BuildCommand = func(ctx context.Context, path string, argv []string, opts gate.Options) (gate.CommandResult, error) {
				if argv[0] == "go" && calls == 0 {
					calls++
					close(entered)
					select {
					case <-release:
					case <-ctx.Done():
						return gate.CommandResult{}, ctx.Err()
					}
					if outcome == "failure" {
						return gate.CommandResult{ExitCode: 1}, nil
					}
				}
				return build(ctx, path, argv, opts)
			}
			f.until(func() bool { return f.e.building != nil })
			awaitSignal(t, f.waitCtx, entered)
			assertBuildDependencyWaiting(f, "building")
			close(release)
			awaitBuild(f, f.e.building)
			f.tick()
			assertBuildDependencyWaiting(f, outcome)
			if outcome == "failure" {
				if len(s.heads) != 0 || f.e.building != nil {
					t.Fatal("failed build published a candidate or retried")
				}
				commitBuildFile(f, "core/next.go", "next completed Goal\n")
				f.tick()
				awaitBuild(f, f.e.building)
				f.tick()
			}
			if len(s.heads) != 1 || !s.pending {
				t.Fatal("successful build did not enter replacement wait", s.heads)
			}
			assertBuildDependencyWaiting(f, "replacement wait")
			checkDependencyAfterSwitch(f, s)
		})
	}
}

func assertBuildDependencyWaiting(f *fixture, phase string) {
	if task := f.task("t2"); task.Attempt != 0 || task.Status != graph.Pending || len(f.runs("t2")) != 0 || f.provider.count("t2/implementer") != 0 {
		f.t.Fatal("dependent started before its source binary during "+phase, task, f.runs("t2"))
	}
}

func checkDependencyAfterSwitch(f *fixture, s *testSwitch) {
	head := s.heads[0]
	if err := f.e.Leave(f.ctx); err != nil {
		f.t.Fatal(err)
	}
	s.pending = false
	f.deps.Revision = func() string { return head }
	f.e = New(f.deps)
	f.done()
	if f.task("t2").Attempt != 1 || f.provider.count("t2/implementer") != 1 || len(runsAt(f.runs("t2"), "prepare")) != 1 {
		f.t.Fatal("new binary did not start dependent once", f.task("t2"), f.runs("t2"))
	}
}
