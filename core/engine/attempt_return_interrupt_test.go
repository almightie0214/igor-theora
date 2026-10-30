package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func checkAttemptReturnImplementStop(t *testing.T) {
	for _, entry := range []string{"request writer", "wait_answer"} {
		t.Run(entry, func(t *testing.T) { checkImplementStopRow(t, entry) })
	}
}

func checkImplementStopRow(t *testing.T, entry string) {
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"one"}}, {ID: "t2", Touches: []string{"two"}}}, nil)
	designOK(t, f.e.Reset(f.ctx))
	scopeSQL(t, f, "UPDATE run_control SET attempt_choices_active=1 WHERE id=1")
	stopped := make(chan error, 1)
	stop := func() {
		control, err := f.db.ExecutionControl(f.ctx)
		if err == nil {
			_, err = f.db.SelectExecution(f.ctx, store.ExecutionRequest{Action: "stop", Scope: "task", Target: "g1/t1", ExpectedGeneration: control.Generation})
		}
		stopped <- err
	}
	if entry == "request writer" {
		f.e.beforeAttempt = stop
	} else {
		f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
			stop()
			if ctx.Err() != nil {
				t.Error("management canceled before implementation observed stop", ctx.Err())
			}
			return response(toolCall("wait_answer", map[string]any{})), nil
		})
	}
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	designOK(t, f.e.start(f.ctx, ref(f.task("t1"))))
	job := f.e.active[taskKey{"g1", "t1"}]
	designOK(t, awaitSignal(t, f.waitCtx, stopped))
	awaitAttempt(f, job)
	out := <-job.done
	job.done <- out
	if job.userStop || out.err != nil || out.choice || out.event.Failure != graph.Interrupted {
		t.Fatal("implementation stop became a failure judgment", out, job.userStop)
	}
	f.e.beforeAttempt = nil
	f.tick()
	if task := f.task("t1"); task.Status != graph.Paused || task.PauseReason != graph.UserStop || task.Attempt != 1 {
		t.Fatal("implementation stop was not collected as paused", task)
	}
	f.until(func() bool { return f.task("t2").Status == graph.Done })
	runs := runsAt(f.runs("t1"), "implement")
	if len(runs) != 1 || runs[0].Status != "interrupted" || runs[0].Failure != graph.Interrupted {
		t.Fatal("stop did not terminate the actual implement run", runs)
	}
	want := 0
	if entry == "wait_answer" {
		want = 1
	}
	if f.provider.count("t1/implementer") != want || f.provider.count("t1/reviewer") != 0 {
		t.Fatal("stop dispatched another implementation or judgment")
	}
	checkAttemptReturnNoChoice(t, f)
}

func checkAttemptReturnPublication(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	designOK(t, f.e.Reset(f.ctx))
	scopeSQL(t, f, "UPDATE run_control SET attempt_choices_active=1 WHERE id=1")
	pushes, next, unavailable := 0, "", false
	g := publicationGit{Git: f.git}
	g.push = func(ctx context.Context, remote, commit, branch string) error {
		pushes++
		if err := f.git.PushCommit(ctx, remote, commit, branch); err != nil {
			return err
		}
		next, unavailable = commit, true
		return errors.New("publication response lost")
	}
	g.fetch = func(ctx context.Context, remote, branch string) (gitops.CommandResult, error) {
		if unavailable {
			return gitops.CommandResult{}, errors.New("publication confirmation offline")
		}
		return f.git.Fetch(ctx, remote, branch)
	}
	f.e.deps.Git = g
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	designOK(t, f.e.start(f.ctx, ref(f.task("t1"))))
	job := f.e.active[taskKey{"g1", "t1"}]
	awaitAttempt(f, job)
	out := <-job.done
	job.done <- out
	merges := runsAt(f.runs("t1"), "merge")
	if len(merges) != 1 || merges[0].Status != "interrupted" || !strings.Contains(merges[0].Result, `"publication_unknown":true`) {
		t.Fatal("fixture did not reach actual uncertain publication", merges)
	}
	if out.err != nil || out.choice || out.event.Failure != graph.Interrupted {
		t.Fatal("publication uncertainty became a failure judgment", out)
	}
	designOK(t, f.e.collect(f.ctx))
	if f.task("t1").Status != graph.ReadyStatus || f.e.continued[taskKey{"g1", "t1"}] != nil {
		t.Fatal("uncertain publication blocked pendingMerge admission", f.task("t1"))
	}
	checkAttemptReturnNoChoice(t, f)
	unavailable = false
	f.done()
	assertPublishedRange(t, f, f.base, next)
	if pushes != 1 || f.provider.count("t1/implementer") != 1 || f.provider.count("t1/reviewer") != 1 {
		t.Fatal("publication was reimplemented, rejudged or republished", pushes)
	}
	checkAttemptReturnNoChoice(t, f)
}

func checkAttemptReturnNoChoice(t *testing.T, f *fixture) {
	for _, run := range f.runs("t1") {
		if run.Attempt != 1 {
			t.Fatal("nonconsuming result created another attempt", run)
		}
		events, err := f.db.Events(f.ctx, run.ID)
		designOK(t, err)
		for _, key := range []string{"attempt_advice", "attempt_applied", "model_turn"} {
			if countAttemptNotes(events, key) != 0 {
				t.Fatal("nonconsuming result produced failure choice or rotation", key, events)
			}
		}
		children, err := f.db.LaneRuns(f.ctx, run.ID)
		designOK(t, err)
		if len(children) != 0 {
			t.Fatal("nonconsuming result started judgment children", children)
		}
	}
	cycles, err := f.db.ModelCycles(f.ctx)
	designOK(t, err)
	decisions, err := f.db.Decisions(f.ctx, ref(f.task("t1")))
	designOK(t, err)
	if len(cycles) != 0 || len(decisions) != 0 {
		t.Fatal("nonconsuming result recorded rotation or decisions", cycles, decisions)
	}
}
