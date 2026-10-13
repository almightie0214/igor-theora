package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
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

func TestE2ERestartContinuesImplement(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	blocked, continued := make(chan struct{}), make(chan codex.Request, 1)
	f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			f.clock.advance(time.Minute)
			return response(toolCall("write_file", map[string]string{"path": "t1.txt", "content": "before restart\n"})), nil
		case 1:
			close(blocked)
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		default:
			continued <- req
			return response(toolCall("submit", map[string]any{"summary": "Continue task", "tests_run": []string{"fixture gate"}})), nil
		}
	})
	stopped := make(chan error, 1)
	go func() { stopped <- f.e.Run(f.ctx) }()
	awaitSignal(t, blocked)
	first := runsAt(f.runs("t1"), "implement")[0]
	f.cancel()
	checkStopped(t, stopped)
	f.ctx, f.cancel = context.WithCancel(context.Background())
	t.Cleanup(f.cancel)
	events, err := f.db.Events(f.ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	prior, found, err := conversationFromEvents(events)
	if err != nil || !found {
		t.Fatalf("conversation: %v %v", found, err)
	}
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	checkContinuedSpec(t, f, first, prior)
	go func() { stopped <- f.e.Run(f.ctx) }()
	f.done()
	req := <-continued
	want := append(append([]codex.Item(nil), prior.Items...), codex.Item{Kind: "message", Role: "user", Text: restartMessage})
	if !reflect.DeepEqual(req.Items, want) {
		t.Fatalf("restart request differs: %+v", req.Items)
	}
	checkContinuedRuns(t, f, first)
	f.cancel()
	checkStopped(t, stopped)
}

func checkContinuedRuns(t *testing.T, f *fixture, first store.Run) {
	runs := runsAt(f.runs("t1"), "implement")
	if len(runs) != 2 || runs[1].Attempt != 1 || runs[1].Round != 1 || runs[0].Worktree != runs[1].Worktree {
		t.Fatalf("runs: %+v", runs)
	}
	var value attemptRunResult
	if err := json.Unmarshal([]byte(runs[1].Result), &value); err != nil || value.ContinuedFrom != first.ID {
		t.Fatalf("missing continued_from: %s %v", runs[1].Result, err)
	}
	events, err := f.db.Events(f.ctx, runs[1].ID)
	if err != nil || continuedNote(events) != first.ID {
		t.Fatalf("missing continuation provenance note: %v %v", events, err)
	}
	if len(runsAt(f.runs("t1"), "prepare")) != 1 || f.task("t1").Status != graph.Done {
		t.Fatal("attempt prepared again or did not finish")
	}
}

func checkContinuedSpec(t *testing.T, f *fixture, first store.Run, prior *agent.Conversation) {
	a := f.e.continued[taskKey{"g1", "t1"}]
	if a == nil {
		t.Fatalf("not selected for continuation: %s", f.log.String())
	}
	spec := f.e.agentSpec(f.ctx, a, "implementer")
	if !spec.Continued || spec.RoundMessage != restartMessage || !reflect.DeepEqual(spec.Prior, prior) {
		t.Fatalf("wrong continued spec: %+v", spec)
	}
	if spec.Limits.MaxTotalTokens != f.deps.Limits.MaxTotalTokens-6 || spec.Limits.MaxRunDuration != f.deps.Limits.MaxRunDuration-time.Minute {
		t.Fatalf("limits not carried: %+v", spec.Limits)
	}
	if task := f.task("t1"); task.Status != graph.Running || task.Attempt != 1 {
		t.Fatalf("startup changed task: %+v", task)
	}
	data, err := os.ReadFile(filepath.Join(first.Worktree, "t1.txt"))
	if err != nil || string(data) != "before restart\n" {
		t.Fatalf("worktree lost: %q %v", data, err)
	}
}

func checkStopped(t *testing.T, stopped <-chan error) {
	select {
	case err := <-stopped:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Run returned %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Run did not stop")
	}
}

func TestRestartCarriesBudget(t *testing.T) {
	t.Parallel()
	for _, dimension := range []string{"tokens", "duration"} {
		t.Run(dimension, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, oneTask(), nil)
			task, a := seedRestartAttempt(t, f)
			resp := response(codex.Item{Kind: "message", Role: "assistant", Text: "Working"})
			at := f.clock.Now().Add(time.Minute)
			if dimension == "tokens" {
				resp.Usage = codex.Usage{Input: f.deps.Limits.MaxTotalTokens}
			}
			if dimension == "duration" {
				at = f.clock.Now().Add(f.deps.Limits.MaxRunDuration)
			}
			appendRestartEvent(t, f, a.runID, agent.ModelResponse, resp, at)
			if err := f.e.Reset(f.ctx); err != nil {
				t.Fatal(err)
			}
			prior := f.e.continued[taskKey{"g1", "t1"}]
			if prior == nil {
				t.Fatalf("budget attempt not selected: %s", f.log.String())
			}
			out := f.e.attempt(f.ctx, task, prior)
			if out.event.Failure != graph.BudgetExhausted || out.err != nil {
				t.Fatalf("outcome: %+v", out)
			}
			runs := runsAt(f.runs("t1"), "implement")
			if len(runs) != 2 || runs[1].Failure != graph.BudgetExhausted || runs[1].Usage != (store.Usage{}) {
				t.Fatalf("budget run: %+v", runs)
			}
			if f.provider.count("t1/implementer") != 0 {
				t.Fatal("exhausted run called provider")
			}
			if err := f.e.transition(f.ctx, task, out.event); err != nil {
				t.Fatal(err)
			}
			if task := f.task("t1"); task.Attempt != 1 || task.Status != graph.Blocked || !strings.HasPrefix(task.BlockedReason, "budget_exhausted: ") {
				t.Fatalf("budget limit did not block same attempt: %+v", task)
			}
		})
	}
}

// Seed the rows prepare and an implement request leave on process death.
func seedRestartAttempt(t *testing.T, f *fixture) (graph.Task, *attemptState) {
	task, a := seedTaskImplementRun(t, f, "t1")
	spec := f.e.agentSpec(f.ctx, a, "implementer")
	appendRestartEvent(t, f, a.runID, agent.ModelRequest, codex.Request{Items: []codex.Item{{Kind: "message", Role: "user", Text: spec.Packet}}}, f.clock.Now())
	return task, a
}

func seedTaskImplementRun(t *testing.T, f *fixture, taskID string) (graph.Task, *attemptState) {
	f.transition(taskID, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition(taskID, graph.Event{Kind: graph.AttemptStarted})
	task := f.task(taskID)
	path, branch := f.e.taskTree(task, task.Attempt)
	a := &attemptState{task: task, worktree: path, branch: branch, round: 1}
	if err := f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: task.GoalID, TaskID: task.ID, Attempt: task.Attempt, Round: 1, Stage: "implement", Worktree: path, BaseCommit: a.base, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	a.runID = id
	return task, a
}

func appendRestartEvent(t *testing.T, f *fixture, id int64, kind string, value any, at time.Time) {
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.AppendEvent(f.ctx, id, kind, string(data), at); err != nil {
		t.Fatal(err)
	}
}

func TestRestartInvalidMaterialResets(t *testing.T) {
	t.Parallel()
	for _, cause := range []string{"owner", "branch", "events", "order"} {
		t.Run(cause, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			_, a := seedRestartAttempt(t, f)
			switch cause {
			case "owner":
				if err := os.Remove(a.worktree + ".owner"); err != nil {
					t.Fatal(err)
				}
			case "branch":
				if err := f.git.DeleteTaskBranch(f.ctx, a.branch); err != nil {
					t.Fatal(err)
				}
			case "events":
				// Notes are parsed by the usage trigger at INSERT. Use a request
				// so Reset, which validates every event, rejects the malformed JSON.
				if err := f.db.AppendEvent(f.ctx, a.runID, "model_request", "{", f.clock.Now()); err != nil {
					t.Fatal(err)
				}
			case "order":
				if err := f.db.FinishRun(f.ctx, a.runID, "interrupted", graph.Interrupted, "", store.Usage{}, f.clock.Now()); err != nil {
					t.Fatal(err)
				}
				_, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: 1, Round: 3, Stage: "implement", Worktree: a.worktree, BaseCommit: a.base, StartedAt: f.clock.Now()})
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := f.e.Reset(f.ctx); err != nil {
				t.Fatal(err)
			}
			if task := f.task("t1"); task.Status != graph.ReadyStatus || task.Attempt != 1 {
				t.Fatalf("fallback: %+v", task)
			}
			if !strings.Contains(f.log.String(), `"level":"WARN"`) || !strings.Contains(f.log.String(), `"attempt":1`) {
				t.Fatalf("no reason warning: %s", f.log.String())
			}
		})
	}
}
