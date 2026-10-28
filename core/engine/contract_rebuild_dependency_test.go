package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
)

func caseRebuildDependencyRevision(t *testing.T) {
	t.Run("git read", caseBuildDependencyRead)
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

type dependencyReadGit struct {
	Git
	commit, binary string
	err            error
	calls          int
}

func (g *dependencyReadGit) IsAncestor(ctx context.Context, from, to string) (bool, error) {
	if from == g.commit && to == g.binary {
		g.calls++
		if g.err != nil {
			return false, g.err
		}
	}
	return g.Git.IsAncestor(ctx, from, to)
}

func caseBuildDependencyRead(t *testing.T) {
	for _, phase := range []string{"building", "pending"} {
		t.Run(phase, func(t *testing.T) {
			t.Parallel()
			tasks := append(twoReviewTasks(), graph.Task{ID: "independent", Touches: []string{"independent.txt"}})
			tasks[0].SwitchOnMerge, tasks[0].Touches = true, []string{"core/first.go"}
			f := newFixture(t, tasks, []graph.Edge{{From: "t1", To: "t2"}})
			f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
				return writeSubmit("core/first.go", "engine change\n"), nil
			})
			addExecutionGoal(t, f, "other", controlTasks("after"), []graph.Edge{{GoalID: "other", FromGoal: "g1", From: "t1", To: "after"}})
			independent := make(chan context.Context, 1)
			f.provider.set("independent/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
				independent <- ctx
				<-ctx.Done()
				return codex.Response{}, ctx.Err()
			})
			enableBuild(f)
			s := &testSwitch{enabled: true}
			f.deps.Switch, f.e.deps.Switch = s, s
			entered, release := make(chan context.Context, 1), make(chan struct{})
			defer close(release)
			build := f.deps.BuildCommand
			f.e.deps.BuildCommand = func(ctx context.Context, path string, argv []string, opts gate.Options) (gate.CommandResult, error) {
				if argv[0] == "go" {
					entered <- ctx
					select {
					case <-release:
					case <-ctx.Done():
						return gate.CommandResult{}, ctx.Err()
					}
				}
				return build(ctx, path, argv, opts)
			}
			f.until(func() bool { return f.e.building != nil })
			workCtx := awaitSignal(t, f.waitCtx, independent)
			buildCtx := awaitSignal(t, f.waitCtx, entered)
			if phase == "pending" {
				release <- struct{}{}
				awaitBuild(f, f.e.building)
				f.tick()
			}
			checkDependencyReadRetry(f, workCtx, buildCtx, phase)
		})
	}
}

func checkDependencyReadRetry(f *fixture, workCtx, buildCtx context.Context, phase string) {
	t := f.t
	g := &dependencyReadGit{Git: f.git, commit: f.task("t1").MergedCommit, binary: f.base, err: errors.New("binary ancestry unreadable")}
	f.e.deps.Git = g
	f.tick()
	requireText(t, f.log.String(), `"level":"WARN","msg":"automatic rebuild failed"`, `"error":"binary ancestry unreadable"`)
	if g.calls != 1 {
		t.Fatal("Git read error repeated its lookup", g.calls, f.log.String())
	}
	assertDependencyReadWork(f, workCtx, buildCtx, phase)
	warnings := strings.Count(f.log.String(), `"msg":"automatic rebuild failed"`)
	g.err = nil
	f.clock.advance(time.Minute - time.Nanosecond)
	f.e.Wake()
	f.tick()
	if g.calls != 1 || strings.Count(f.log.String(), `"msg":"automatic rebuild failed"`) != warnings {
		t.Fatal("wake ignored dependency retry deadline", g.calls, f.log.String())
	}
	f.clock.advance(time.Nanosecond)
	f.tick()
	if g.calls <= 1 || strings.Count(f.log.String(), `"msg":"automatic rebuild failed"`) != warnings {
		t.Fatal("dependency lookup did not retry without stopping independent work", g.calls, f.log.String())
	}
	assertDependencyReadWork(f, workCtx, buildCtx, phase)
}

func assertDependencyReadWork(f *fixture, workCtx, buildCtx context.Context, phase string) {
	if workCtx.Err() != nil || f.e.stopping || phase == "building" && (buildCtx.Err() != nil || f.e.building == nil) {
		f.t.Fatal("Git read error stopped independent work", workCtx.Err(), f.log.String())
	}
	assertBuildDependencyWaiting(f, phase)
	after := reviewTask(f, "other", "after")
	if after.Status != graph.Pending || after.Attempt != 0 || f.provider.count("after/implementer") != 0 {
		f.t.Fatal("cross-Goal dependency bypassed missing binary", after)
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
