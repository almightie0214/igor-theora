package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func twoReviewTasks() []graph.Task {
	return []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}
}

func TestMaestroAddGoalAppendsGoalReview(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	action := maestroActions{ctx: f.ctx, engine: f.e, task: ref(f.task("t1"))}
	data := []byte(`{"id":"added","title":"Added","spec":"Purpose","tasks":[{"id":"a","title":"A","spec":"A","touches":["a.txt"]},{"id":"b","title":"B","spec":"B","touches":["b.txt"]}]}`)
	if err := action.AddGoal(data); err != nil {
		t.Fatal(err)
	}
	tasks, err := f.db.Tasks(f.ctx, "added")
	if err != nil || len(tasks) != 3 || tasks[2].ID != "goal-review" {
		t.Fatalf("registered: %+v %v", tasks, err)
	}
}

func TestMaestroGoalJSONRoundTripWithGoalReview(t *testing.T) {
	t.Parallel()
	f := newFixture(t, twoReviewTasks(), nil)
	checkMaestroGoalJSONRoundTrip(t, f, "g1")
}

func checkMaestroGoalJSONRoundTrip(t *testing.T, f *fixture, id string) {
	before, err := f.db.Tasks(f.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	edges, err := f.db.Edges(f.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	goal, err := f.e.maestroGoal(f.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	_, parsed, links, err := graph.ParseGoalSpec([]byte(goal.JSON))
	if err != nil || len(parsed) != len(before) || !reflect.DeepEqual(edges, links) {
		t.Fatalf("parse stored JSON: %v %v", links, err)
	}
	if n, err := f.db.UpdateGoal(f.ctx, []byte(goal.JSON), "maestro"); err != nil || n != 0 {
		t.Fatalf("round trip: %d %v", n, err)
	}
	after, err := f.db.Tasks(f.ctx, id)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("tasks changed: %v %v", after, err)
	}
	links, err = f.db.Edges(f.ctx, id)
	if err != nil || !reflect.DeepEqual(edges, links) {
		t.Fatalf("edges changed: %v %v", links, err)
	}
}

func normalizedReviewGoal(t *testing.T, pattern string, alternate bool) []byte {
	defs := []map[string]any{}
	for _, id := range []string{"a", "b"} {
		var touches, allowed []string
		for n := 0; n < 26; n++ {
			file := fmt.Sprintf("src/%s/f%d.txt", id, n)
			variant := fmt.Sprintf(pattern, id, n)
			if alternate {
				file, variant = variant, file
			}
			touches, allowed = append(touches, variant), append(allowed, file)
		}
		defs = append(defs, map[string]any{"id": id, "title": id, "spec": "Task spec", "touches": touches, "allowed": allowed})
	}
	data, err := json.Marshal(map[string]any{"id": "normalized", "title": "Goal", "spec": "Goal spec", "tasks": defs})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestMaestroGoalReviewNormalizesPathDepth(t *testing.T) {
	t.Parallel()
	for i, pattern := range []string{"./src/%s/f%d.txt", "src//%s///f%d.txt", "src/./%s/./f%d.txt", `./src\\%s\./f%d.txt`} {
		for _, alternate := range []bool{false, true} {
			t.Run(fmt.Sprintf("form-%d/alternate-%t", i, alternate), func(t *testing.T) {
				f := newFixture(t, oneTask(), nil)
				data := normalizedReviewGoal(t, pattern, alternate)
				_, original, _, err := graph.ParseGoalSpec(data)
				if err != nil {
					t.Fatalf("original paths invalid: %v", err)
				}
				action := maestroActions{ctx: f.ctx, engine: f.e, task: ref(f.task("t1"))}
				if err := action.AddGoal(data); err != nil {
					t.Fatal(err)
				}
				before, err := f.db.Tasks(f.ctx, "normalized")
				if err != nil || len(before) != 3 {
					t.Fatalf("stored: %v %v", before, err)
				}
				if !reflect.DeepEqual(before[0].Touches, original[0].Touches) || !reflect.DeepEqual(before[1].Allowed, original[1].Allowed) {
					t.Fatal("original paths changed")
				}
				checkMaestroGoalJSONRoundTrip(t, f, "normalized")
				want := []string{"src/a/", "src/b/"}
				if !reflect.DeepEqual(before[2].Touches, want) || !reflect.DeepEqual(before[2].Allowed, want) {
					t.Fatalf("generated paths: %v", before[2])
				}
			})
		}
	}
}

func TestE2EGoalReviewPassCompletesTask(t *testing.T) {
	t.Parallel()
	f := newFixture(t, twoReviewTasks(), nil)
	h := &testHosting{f: f}
	f.e.deps.Hosting = h
	f.until(func() bool { runs := f.runs("goal-review"); return len(runs) > 0 && runs[0].Status != "running" })
	if runs := f.runs("goal-review"); runs[0].Status != "succeeded" {
		t.Fatalf("first review failed: %+v logs=%s", runs[0], f.log.String())
	}
	f.done()
	task := f.task("goal-review")
	runs := f.runs(task.ID)
	if task.Status != graph.Done || task.Attempt != 0 || len(runs) != 1 || runs[0].Stage != "goal_review" || runs[0].Status != "succeeded" || task.MergedCommit != f.remoteHead() {
		t.Fatalf("pass: %+v %+v", task, runs)
	}
	path, _ := f.e.taskTree(task, 1)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("attempt tree exists: %v", err)
	}
	calls, body := h.snapshot()
	requireText(t, calls, "comment")
	requireText(t, body, "Task merged: g1/goal-review")
	goal, err := f.e.maestroGoal(f.ctx, "g1")
	if err != nil {
		t.Fatal(err)
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(goal.JSON), &data); err != nil {
		t.Fatal(err)
	}
	data["design"] = "changed after review"
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.UpdateGoal(f.ctx, raw, "human"); err == nil || !strings.Contains(err.Error(), "goal_completed") {
		t.Fatal(err)
	}
}

func TestE2EGoalReviewRunRetriedWhenInterrupted(t *testing.T) {
	t.Parallel()
	f := newFixture(t, twoReviewTasks(), nil)
	entered, release := make(chan struct{}), make(chan struct{})
	f.provider.set("goal-review/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
			}
			return codex.Response{}, &agent.RunError{Failure: string(graph.Interrupted), Cause: context.Canceled}
		}
		return passReview(), nil
	})
	f.until(func() bool {
		select {
		case <-entered:
			return true
		default:
			return false
		}
	})
	// Hold new admission so a fast retry cannot hide the first finished run.
	setControl(t, f, store.ControlStopped, "")
	close(release)
	f.until(func() bool { runs := f.runs("goal-review"); return len(runs) == 1 && runs[0].Status != "running" })
	task := f.task("goal-review")
	if task.Attempt != 0 || task.Status != graph.ReadyStatus || len(f.e.active) != 0 {
		t.Fatalf("admitted before verdict: %+v", task)
	}
	if f.runs(task.ID)[0].Result != "" {
		t.Fatal("interrupted review has result")
	}
	setControl(t, f, store.ControlRunning, "")
	f.done()
	runs := f.runs(task.ID)
	if len(runs) != 2 || runs[1].Status != "succeeded" || f.task(task.ID).Attempt != 0 {
		t.Fatal(runs)
	}
}

type goalFixGate struct {
	mu       sync.Mutex
	calls    int
	failures int
}

func (g *goalFixGate) Run(ctx context.Context, dir string, commands [][]string, opts gate.Options) (gate.Report, error) {
	if strings.Contains(dir, "goal-review") {
		g.mu.Lock()
		g.calls++
		fail := g.calls <= g.failures
		g.mu.Unlock()
		if fail {
			return gate.Report{Passed: false}, nil
		}
	}
	return CommandGate{}.Run(ctx, dir, commands, opts)
}

func setGoalFindings(f *fixture) {
	f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if strings.Contains(req.Items[0].Text, "# Goal review") {
			return rejectReview(), nil
		}
		requireText(f.t, req.Items[0].Text, "# Prior findings", "Check behavior")
		return passReview(1), nil
	})
}

func currentRoundHasFindings(req codex.Request) bool {
	for i := len(req.Items) - 1; i >= 0; i-- {
		item := req.Items[i]
		if item.Kind == "message" && item.Role == "user" {
			return strings.Contains("\n"+item.Text, "\n# Findings\n")
		}
	}
	return false
}

func goalFixedSubmit(body string, roundOne bool) codex.Response {
	dispositions := []agent.Disposition{}
	if roundOne {
		dispositions = append(dispositions, agent.Disposition{Finding: 1, Action: "fixed", Reason: "Corrected Goal interaction"})
	}
	return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": body}), toolCall("submit", map[string]any{"summary": "Correct Goal interaction", "tests_run": []string{"fixture gate"}, "dispositions": dispositions}))
}

func TestE2EGoalReviewFindingsFixedInRounds(t *testing.T) {
	t.Parallel()
	for _, variant := range gitVariantRows("TestE2EGoalReviewFindingsFixedInRounds") {
		t.Run(variant.name, func(t *testing.T) {
			retry := variant.name == "true"
			f := variant.maker()(t, twoReviewTasks(), nil)
			g := &goalFixGate{failures: 1}
			f.deps.Gate = g
			// One allowed round exhausts attempt 1 on its first failed gate.
			if retry {
				f.deps.Limits.MaxFixRounds = 1
			}
			f.e = New(f.deps)
			setGoalFindings(f)
			f.provider.set("goal-review/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				text := requestText(req)
				// Retained history still contains earlier findings. Only the current round message creates a disposition obligation.
				first := currentRoundHasFindings(req)
				if n == 0 || (retry && n == 2) {
					requireText(t, text, "# Findings", "Check behavior")
				}
				if n == 0 {
					// Missing dispositions must be rejected by the actual submit tool.
					return writeSubmit("t1.txt", "fixed first\n"), nil
				}
				if n == 1 {
					requireText(t, text, "dispositions")
				}
				return goalFixedSubmit(fmt.Sprintf("fixed %d\n", n), first), nil
			})
			f.done()
			task := f.task("goal-review")
			if task.Attempt < 1 || (retry && task.Attempt != 2) {
				t.Fatal(task)
			}
			runs := f.runs(task.ID)
			if len(runsAt(runs, "goal_review")) != 1 || len(runsAt(runs, "gate")) < 2 || len(runsAt(runs, "review")) != 1 || len(runsAt(runs, "merge")) != 1 {
				t.Fatal(runs)
			}
			if f.remoteHead() != task.MergedCommit {
				t.Fatal("fix not in remote main")
			}
		})
	}
}

func TestE2EGoalReviewLessonPairs(t *testing.T) {
	t.Parallel()
	f := newFixture(t, twoReviewTasks(), nil)
	setGoalFindings(f)
	f.provider.set("goal-review/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, requestText(req), "# Findings", "Check behavior")
		return goalFixedSubmit("Goal fixed\n", true), nil
	})
	f.done()
	source := runsAt(f.runs("goal-review"), "goal_review")[0]
	data, err := os.ReadFile(filepath.Join(f.e.lessonsDir(), "g1.pairs.md"))
	if err != nil {
		t.Fatal(err)
	}
	requireText(t, string(data), fmt.Sprintf("## L%d.0", source.ID), "Check behavior", "Corrected Goal interaction", "task: g1/goal-review attempt 1")
}

func TestRebuildWaitsForGoalReview(t *testing.T) {
	t.Parallel()
	f := newFixture(t, twoReviewTasks(), nil)
	entered := make(chan struct{})
	f.provider.set("goal-review/reviewer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.until(func() bool { return f.provider.count("goal-review/reviewer") == 1 })
	awaitSignal(t, entered)
	run := f.runs("goal-review")[0]
	if run.Status != "running" || f.task("goal-review").Attempt != 0 {
		t.Fatal(run)
	}
	visible, err := f.db.LatestTaskRuns(f.ctx)
	if err != nil || len(visible) != 1 || visible[0].ID != run.ID || visible[0].Stage != "goal_review" {
		t.Fatalf("hidden worker: %v %v", visible, err)
	}
	f.e.buildChecked = true
	f.e.switching = &buildReady{head: f.base, binary: "ready", since: f.clock.Now()}
	if err := f.e.checkRebuild(f.ctx); err != nil {
		t.Fatalf("switched with review active: %v", err)
	}
	if !reflect.DeepEqual(f.e.waitingRuns(), []int64{run.ID}) {
		t.Fatal(f.e.waitingRuns())
	}
	f.clock.advance(30 * time.Minute)
	if _, ok := f.e.checkRebuild(f.ctx).(*ErrRestartInto); !ok {
		t.Fatal("wait cap changed")
	}
	f.cancel()
	f.waitJobs()
}

func TestGoalReviewTaskStop(t *testing.T) {
	t.Parallel()
	for _, scope := range []string{"task", "goal", "project"} {
		t.Run(scope, func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, twoReviewTasks())
			activateExecution(t, f)
			selectExecution(t, f, "project", "start", "")
			entered, cancelled := make(chan struct{}), make(chan struct{})
			f.provider.set("goal-review/reviewer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
				close(entered)
				<-ctx.Done()
				close(cancelled)
				return codex.Response{}, ctx.Err()
			})
			f.until(func() bool { return f.provider.count("goal-review/reviewer") == 1 })
			awaitSignal(t, entered)
			r := ref(f.task("goal-review"))
			state, err := f.db.TaskExecution(f.ctx, r)
			if err != nil || state.GoalReviewRunID == 0 || f.task(r.ID).Status != graph.ReadyStatus || len(f.e.active) != 0 {
				t.Fatalf("not a slot-free ready review: %+v %v", state, err)
			}
			roleContexts := startReviewStopRoles(t, f)
			// A stop directed at another Goal review must not cancel this one.
			addExecutionGoal(t, f, "other", []graph.Task{{ID: "goal-review", Touches: []string{"other.txt"}}}, nil)
			selectExecution(t, f, "goal", "stop", "other")
			f.tick()
			select {
			case <-cancelled:
				t.Fatal("another Goal's stop cancelled this review")
			default:
			}
			target := map[string]string{"task": "g1/goal-review", "goal": "g1", "project": ""}[scope]
			selectExecution(t, f, scope, "stop", target)
			f.until(func() bool { return f.task(r.ID).Status == graph.Paused && f.e.goalReview == nil })
			awaitSignal(t, cancelled)
			for _, ctx := range roleContexts {
				if ctx.Err() != nil {
					t.Fatal("Task stop cancelled a non-Task role", ctx.Err())
				}
			}
			runs := runsAt(f.runs(r.ID), "goal_review")
			state, err = f.db.TaskExecution(f.ctx, r)
			if err != nil || state.Selected || state.GoalReviewRunID != 0 || len(runs) != 1 || runs[0].Failure != graph.Interrupted || f.task(r.ID).Attempt != 0 {
				t.Fatalf("stop: %+v %+v %v", state, runs, err)
			}
			if _, err := os.Stat(filepath.Join(f.dir, ".theora", "worktrees", "release")); !os.IsNotExist(err) {
				t.Fatalf("review snapshot not cleaned: %v", err)
			}
		})
	}
}

func startReviewStopRoles(t *testing.T, f *fixture) []context.Context {
	contexts := make(chan context.Context, 2)
	for _, role := range []string{"designer", "briefer"} {
		f.provider.set("/"+role, func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
			contexts <- ctx
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		})
	}
	queueDesign(t, f, 0, "Design while review stops")
	queueBrief(t, f)
	f.tick()
	var out []context.Context
	for range 2 {
		select {
		case ctx := <-contexts:
			out = append(out, ctx)
		case <-time.After(10 * time.Second):
			t.Fatal("non-Task role did not start")
		}
	}
	return out
}

func TestGoalReviewStopContractZero(t *testing.T) {
	t.Parallel()
	f := newFixture(t, twoReviewTasks(), nil)
	entered := make(chan context.Context, 1)
	f.provider.set("goal-review/reviewer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		entered <- ctx
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.until(func() bool { return f.provider.count("goal-review/reviewer") == 1 })
	ctx := <-entered
	setControl(t, f, store.ControlStopped, "")
	f.tick()
	if ctx.Err() != nil || f.task("goal-review").Status != graph.ReadyStatus || f.e.goalReview == nil {
		t.Fatal("contract 0 stop changed the existing review flow")
	}
}
