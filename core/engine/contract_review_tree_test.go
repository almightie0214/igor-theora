package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type reviewGuardGit struct {
	Git
	guard func(context.Context, string, string, bool) ([]string, error)
}

func (g reviewGuardGit) Bind(ctx context.Context, branch string) (Git, error) {
	bound, err := g.Git.Bind(ctx, branch)
	g.Git = bound
	return g, err
}
func (g reviewGuardGit) RestoreTree(ctx context.Context, path, source string) ([]string, error) {
	return g.guard(ctx, path, source, true)
}
func (g reviewGuardGit) TreeChanges(ctx context.Context, path, source string) ([]string, error) {
	return g.guard(ctx, path, source, false)
}

type reviewGuardCall struct {
	path, source string
	restore      bool
}

type reviewGuardFixture struct {
	f                *fixture
	id, stage        string
	entered, release chan struct{}
	cleanup, finish  chan struct{}
	stopped          chan struct{}
	calls            chan reviewGuardCall
}

func newReviewGuardFixture(t *testing.T, goal, serve bool, mode string, paths []string, guardErr error) *reviewGuardFixture {
	t.Helper()
	tasks := oneTask()
	if goal {
		tasks = twoReviewTasks()
	}
	f := newFixture(t, tasks, nil)
	q := &reviewGuardFixture{f: f, id: "T-1", stage: "review", entered: make(chan struct{}), release: make(chan struct{}),
		cleanup: make(chan struct{}), finish: make(chan struct{}), stopped: make(chan struct{}), calls: make(chan reviewGuardCall, 4)}
	if goal {
		q.id, q.stage = "T-3", "goal_review"
	}
	f.e.deps.startBrowserServe = q.start
	f.e.deps.Git = reviewGuardGit{Git: f.git, guard: func(ctx context.Context, path, source string, restore bool) ([]string, error) {
		select {
		case <-q.stopped:
		default:
			t.Error("tree inspected before command Stop completed")
		}
		if ctx.Err() != nil {
			t.Error("guard inherited cancellation", ctx.Err())
		}
		if remaining, ok := f.clock.remaining(ctx); !ok || remaining != 30*time.Second {
			t.Error("guard lacks bounded cleanup context", remaining, ok)
		}
		q.calls <- reviewGuardCall{path, source, restore}
		close(q.cleanup)
		if mode == "cleanup-stop" {
			<-q.finish
			if ctx.Err() != nil {
				t.Error("cleanup canceled during RestoreTree", ctx.Err())
			}
		}
		return paths, guardErr
	}}
	f.provider.set(q.id+"/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			if serve {
				return response(toolCall("browser", map[string]any{"action": "serve", "argv": []string{"fixture", "{port}"}})), nil
			}
			return response(codex.Item{Kind: "message", Role: "assistant", Text: "Inspecting candidate"}), nil
		}
		if serve {
			out := producerOutput(req, "browser")
			if !strings.Contains(out, `"origin":"http://127.0.0.1:`) || strings.Contains(out, "tool_error") {
				t.Error("serve did not pass readiness", out)
			}
		}
		close(q.entered)
		select {
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		case <-q.release:
		}
		if mode == "denied" {
			return codex.Response{}, &agent.RunError{Failure: string(graph.ToolDenied), Cause: errors.New("other denial")}
		}
		return passReview(), nil
	})
	return q
}

func (q *reviewGuardFixture) start(_ context.Context, dir string, argv []string, out io.Writer) (agent.BrowserProcess, error) {
	if len(argv) != 2 || argv[1] == "{port}" {
		return nil, errors.New("serve did not expand port")
	}
	server, err := q.f.network.serve("127.0.0.1:"+argv[1], http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	if err != nil {
		return nil, err
	}
	history, err := q.f.db.Runs(context.Background(), graph.TaskRef{GoalID: "G-1", ID: q.id}, nil)
	if err != nil {
		_ = server.Close()
		return nil, err
	}
	runs := runsAt(history, q.stage)
	wantDir := ""
	if len(runs) == 1 {
		wantDir = runs[0].Worktree
	}
	if q.stage == "goal_review" {
		wantDir = filepath.Join(q.f.dir, ".theora", "worktrees", "release")
	}
	if len(runs) != 1 || wantDir != dir {
		_ = server.Close()
		return nil, errors.New("serve started outside review worktree")
	}
	_, _ = io.WriteString(out, "serve ready\n")
	return &reviewGuardProcess{browserTestProcess: browserTestProcess{done: make(chan struct{}), server: server}, stopped: q.stopped}, nil
}

type reviewGuardProcess struct {
	browserTestProcess
	stopped chan struct{}
}

func (p *reviewGuardProcess) Stop() error {
	err := p.browserTestProcess.Stop()
	close(p.stopped)
	return err
}

func (q *reviewGuardFixture) begin(t *testing.T) {
	t.Helper()
	q.f.until(func() bool {
		if q.stage == "goal_review" {
			return q.f.e.goalReview != nil
		}
		return q.f.e.active[taskKey{"G-1", q.id}] != nil
	})
	awaitSignal(t, q.f.waitCtx, q.entered)
}

func (q *reviewGuardFixture) join(t *testing.T) store.Run {
	t.Helper()
	f := q.f
	if q.stage == "goal_review" {
		if err := waitBackground(f.waitCtx, f.e.goalReview); err != nil {
			t.Fatal(err)
		}
	} else {
		awaitAttempt(f, f.e.active[taskKey{"G-1", q.id}])
	}
	runs := runsAt(f.runs(q.id), q.stage)
	if len(runs) != 1 {
		t.Fatal("wrong review count", runs)
	}
	return runs[0]
}

func (q *reviewGuardFixture) checkCall(t *testing.T, run store.Run, serve bool) {
	t.Helper()
	if !serve {
		select {
		case call := <-q.calls:
			t.Fatal("guard called without command serve", call)
		default:
		}
		return
	}
	call := awaitSignal(t, q.f.waitCtx, q.calls)
	wantPath, wantSource := run.Worktree, run.CandidateCommit
	if q.stage == "goal_review" {
		wantPath = filepath.Join(q.f.dir, ".theora", "worktrees", "release")
		wantSource = q.f.remoteHead()
	}
	if call.path != wantPath || call.source != wantSource || call.source == "" || call.restore != (q.stage == "review") {
		t.Fatal("guard used wrong target", call, run)
	}
}

func requireTreeChanged(t *testing.T, run store.Run) {
	t.Helper()
	var result map[string]json.RawMessage
	if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
		t.Fatal(err)
	}
	if run.Status != "failed" || run.Failure != graph.ToolDenied || string(result["tree_changed"]) != `["src/a.js"]` || result["verdict"] != nil || result["findings"] != nil {
		t.Fatal("changed tree published review or lost failure paths", run)
	}
}

func TestReviewTreeGuard(t *testing.T) {
	t.Parallel()
	t.Run("task-failure", parallelFixtureBubble(checkReviewGuardFailure))
	t.Run("goal-failure-and-restart", parallelFixtureBubble(checkGoalGuardFailure))
	for _, goal := range []bool{false, true} {
		name := "task"
		if goal {
			name = "goal"
		}
		for _, serve := range []bool{false, true} {
			label := name + "/no-serve"
			if serve {
				label = name + "/clean-serve"
			}
			t.Run(label, parallelFixtureBubble(func(t *testing.T) { checkReviewGuardPass(t, goal, serve) }))
		}
		t.Run(name+"/response-stop", parallelFixtureBubble(func(t *testing.T) { checkReviewGuardStop(t, goal, false) }))
		if !goal {
			t.Run(name+"/cleanup-stop", parallelFixtureBubble(func(t *testing.T) { checkReviewGuardStop(t, false, true) }))
		}
		t.Run(name+"/guard-error", parallelFixtureBubble(func(t *testing.T) { checkReviewGuardError(t, goal) }))
	}
}

func checkReviewGuardFailure(t *testing.T) {
	var baseline graph.Task
	for _, serve := range []bool{false, true} {
		mode := "denied"
		if serve {
			mode = "pass"
		}
		q := newReviewGuardFixture(t, false, serve, mode, []string{"src/a.js"}, nil)
		q.begin(t)
		close(q.release)
		run := q.join(t)
		q.checkCall(t, run, serve)
		if serve {
			requireTreeChanged(t, run)
		} else if run.Failure != graph.ToolDenied {
			t.Fatal("baseline did not deny", run)
		}
		f := q.f
		if len(runsAt(f.runs("T-1"), "gate")) != 0 || len(runsAt(f.runs("T-1"), "merge")) != 0 {
			t.Fatal("denied candidate reached gate or merge", f.runs("T-1"))
		}
		designOK(t, f.e.collect(f.ctx))
		if !serve {
			baseline = f.task("T-1")
		} else if got := f.task("T-1"); !reflect.DeepEqual(got, baseline) {
			t.Fatal("tree guard added a failure transition", got, baseline)
		}
	}
}

func checkGoalGuardFailure(t *testing.T) {
	q := newReviewGuardFixture(t, true, true, "pass", []string{"src/a.js"}, nil)
	q.begin(t)
	close(q.release)
	run := q.join(t)
	q.checkCall(t, run, true)
	requireTreeChanged(t, run)
	f := q.f
	if task := f.task(q.id); task.Status != graph.ReadyStatus || task.Attempt != 0 {
		t.Fatal("failed goal review admitted completion or fix", task)
	}
	entered := make(chan struct{})
	f.provider.set(q.id+"/reviewer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.until(func() bool { return f.e.goalReview != nil && f.e.goalReview.runID != run.ID })
	awaitSignal(t, f.waitCtx, entered)
	if runs := f.runs(q.id); len(runs) != 2 || runs[0].Result != run.Result || runs[1].Stage != "goal_review" || runs[1].Attempt != 0 {
		t.Fatal("goal review did not use existing failed-run restart", runs)
	}
}

func checkReviewGuardPass(t *testing.T, goal, serve bool) {
	q := newReviewGuardFixture(t, goal, serve, "pass", nil, nil)
	q.begin(t)
	close(q.release)
	run := q.join(t)
	q.checkCall(t, run, serve)
	if run.Status != "succeeded" || !strings.Contains(run.Result, `"verdict":"pass"`) {
		t.Fatal("clean review failed", run)
	}
	q.f.done()
	if !goal && len(runsAt(q.f.runs(q.id), "gate")) != 1 {
		t.Fatal("clean pass did not reach project gate", q.f.runs(q.id))
	}
}

type reviewStopSnapshot struct {
	status            graph.Status
	attempt           int
	pause             string
	runStatus, result string
	failure           graph.Failure
}

func checkReviewGuardStop(t *testing.T, goal, cleanup bool) {
	var baseline reviewStopSnapshot
	for _, serve := range []bool{false, true} {
		mode := "response-stop"
		if cleanup && serve {
			mode = "cleanup-stop"
		}
		q := newReviewGuardFixture(t, goal, serve, mode, []string{"src/a.js"}, nil)
		q.begin(t)
		if cleanup && serve {
			close(q.release)
			awaitSignal(t, q.f.waitCtx, q.cleanup)
		}
		selectExecution(t, q.f, "task", "stop", "G-1/"+q.id)
		q.f.tick()
		if cleanup && serve {
			close(q.finish)
		}
		run := q.join(t)
		q.checkCall(t, run, serve)
		q.f.until(func() bool { return q.f.task(q.id).Status == graph.Paused })
		run = runsAt(q.f.runs(q.id), q.stage)[0]
		task := q.f.task(q.id)
		if run.Failure != graph.Interrupted || run.Status != "interrupted" || strings.Contains(run.Result, "tree_changed") {
			t.Fatal("stop retained guard failure", run)
		}
		snapshot := reviewStopSnapshot{task.Status, task.Attempt, task.PauseReason, run.Status, run.Result, run.Failure}
		if !serve {
			baseline = snapshot
		} else {
			// A submit already accepted before cleanup remains the ordinary interrupted result.
			if cleanup {
				if !strings.Contains(run.Result, `"verdict":"pass"`) {
					t.Fatal("cleanup stop changed the accepted result", run)
				}
				snapshot.result = baseline.result
			}
			if snapshot != baseline {
				t.Fatal("serve changed stop transition or result", snapshot, baseline)
			}
		}
	}
}

func checkReviewGuardError(t *testing.T, goal bool) {
	q := newReviewGuardFixture(t, goal, true, "pass", nil, errors.New("tree inspection failed"))
	q.begin(t)
	close(q.release)
	run := q.join(t)
	q.checkCall(t, run, true)
	if run.Status != "failed" || run.Failure != graph.InternalError || !strings.Contains(run.Result, "tree inspection failed") || strings.Contains(run.Result, "tree_changed") {
		t.Fatal("guard I/O error lost", run)
	}
}
