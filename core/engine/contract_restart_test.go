package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

type tickDBError int

func (e tickDBError) Error() string { return "database statement error" }
func (e tickDBError) Code() int     { return int(e) }

type restartTickCase struct {
	name                string
	cause, want, finish error
	cancel              bool
}

func caseRestartTickErrors(t *testing.T) {
	t.Parallel()
	failure, cleanup := errors.New("tick failure"), errors.New("final collection failed")
	for _, tc := range []restartTickCase{
		{"cancelled transaction", nil, context.Canceled, nil, true},
		{"cancelled driver interrupt", tickDBError(9), context.Canceled, nil, true},
		{"driver interrupt without cancellation", tickDBError(9), tickDBError(9), nil, false},
		{"tick failure", failure, failure, nil, false},
		{"tick failure during cancellation", failure, failure, nil, true},
		{"non-interrupt database failure during cancellation", tickDBError(11), tickDBError(11), nil, true},
		{"mixed database and tick failure", errors.Join(tickDBError(9), failure), failure, nil, true},
		{"mixed cancellation and tick failure", fmt.Errorf("collect designers: %w", errors.Join(context.Canceled, failure)), failure, nil, true},
		{"mixed worker cancellation and tick failure", errors.Join(context.Canceled, failure), failure, nil, false},
		{"cancelled transaction with final collection failure", nil, cleanup, cleanup, true},
		{"cancellation with final collection failure", context.Canceled, cleanup, cleanup, true},
		{"tick and final collection failures", failure, cleanup, cleanup, false},
		{"tick failure and final worker cancellation", failure, failure, context.Canceled, true},
		{"tick failure and final worker deadline", failure, failure, context.DeadlineExceeded, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, nil, nil)
			if err := f.e.Reset(f.ctx); err != nil {
				t.Fatal(err)
			}
			db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := db.Close(); err != nil {
					t.Error(err)
				}
			}()
			entered, release := make(chan struct{}), make(chan struct{})
			calls := 0
			j := &backgroundJob{cancel: func() {}, done: make(chan error, 1)}
			j.done <- nil
			j.poll = func() error {
				calls++
				if calls > 1 {
					return tc.finish
				}
				tx, err := db.BeginTx(f.ctx, nil)
				if err != nil {
					return err
				}
				var count int
				if err := tx.QueryRowContext(f.ctx, "SELECT count(*) FROM tasks").Scan(&count); err != nil {
					return errors.Join(err, tx.Rollback())
				}
				close(entered)
				<-release
				// Join database/sql's cancellation rollback before observing its terminal transaction result.
				if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
					return err
				}
				if tc.cause == nil {
					return tx.Commit()
				}
				return tc.cause
			}
			f.e.cardSync = j
			done := make(chan error, 1)
			go func() { done <- f.e.Run(f.ctx) }()
			awaitSignal(t, f.waitCtx, entered)
			if tc.cancel {
				f.cancel()
			}
			close(release)
			err = awaitSignal(t, f.waitCtx, done)
			checkRestartTickResult(t, f, err, tc)
		})
	}
}

func checkRestartTickResult(t *testing.T, f *fixture, err error, tc restartTickCase) {
	if !errors.Is(err, tc.want) || tc.want != context.Canceled && errors.Is(err, context.Canceled) {
		t.Fatalf("Run error = %v, want %v without masking a real failure", err, tc.want)
	}
	if tc.finish != nil && tc.cause != nil && tc.cause != context.Canceled && !errors.Is(err, tc.cause) {
		t.Fatal("cleanup masked the original Tick failure", err)
	}
	if tc.finish == context.Canceled {
		if err := f.e.Leave(context.Background()); err != nil {
			t.Fatal("Leave retained normal worker cancellation", err)
		}
	}
	if tc.finish == context.DeadlineExceeded && !errors.Is(err, tc.finish) {
		t.Fatal("worker deadline was hidden as normal cancellation", err)
	}
	if !f.e.stopped {
		t.Fatal("Run returned before joining workers")
	}
}

func caseRestartScriptExit(t *testing.T) {
	t.Parallel()
	f := newFixture(t, twoReviewTasks(), nil)
	f.provider.set("goal-review/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		runtime.Goexit()
		return codex.Response{}, nil
	})
	f.until(func() bool { return f.e.goalReview != nil })
	f.waitJobs()
	runs := runsAt(f.runs("goal-review"), "goal_review")
	if len(runs) != 1 || runs[0].Status != "failed" || runs[0].Failure != graph.InternalError {
		t.Fatalf("script exit did not finish Goal review: %+v", runs)
	}
	var result map[string]any
	if err := json.Unmarshal([]byte(runs[0].Result), &result); err != nil {
		t.Fatal(err)
	}
	if result["error"] != "internal_error: script ended without result" {
		t.Fatalf("script exit error: %s", runs[0].Result)
	}
}

func caseRestartWorkerErrors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		cause error
		mixed bool
	}{
		{"record deadline", nil, false},
		{"cancel and record deadline", nil, true},
		{"record interrupt", tickDBError(9), false},
		{"record rolled back", sql.ErrTxDone, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, nil, nil)
			chat, turn, err := f.db.AddDesignTurn(f.ctx, 0, store.DesignTurnInput{Text: "work"}, f.clock.Now())
			if err != nil {
				t.Fatal(err)
			}
			if err := f.e.Reset(f.ctx); err != nil {
				t.Fatal(err)
			}
			run, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: f.clock.Now()})
			if err != nil {
				t.Fatal(err)
			}
			// A zero-duration independent write context expires deterministically before the store call.
			writeCtx, cancel := context.WithTimeout(context.WithoutCancel(f.ctx), 0)
			err = f.db.FinishRun(writeCtx, run, "succeeded", "", "{}", store.Usage{}, f.clock.Now())
			cancel()
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal("record did not time out", err)
			}
			cause := tc.cause
			if cause == nil {
				cause = err
			}
			result := cause
			if tc.mixed {
				result = errors.Join(context.Canceled, result)
			}
			j := &backgroundJob{cancel: func() {}, done: make(chan error, 1), chatID: chat, turnID: turn, runID: run}
			j.done <- result
			f.e.designers = map[int64]*backgroundJob{chat: j}
			f.e.deps.AfterTick = f.cancel
			err = f.e.Run(f.ctx)
			if !errors.Is(err, cause) || errors.Is(err, context.Canceled) || f.ctx.Err() == nil {
				t.Fatal("Run cancellation hid a worker recording failure", err, cause, f.ctx.Err())
			}
			if len(f.e.designers) != 0 || f.e.stopResult != nil {
				t.Fatal("the worker was not already collected before stop", f.e.designers, f.e.stopResult)
			}
			runs, readErr := f.db.ScreenRuns(f.waitCtx, []int64{run})
			if readErr != nil || len(runs) != 1 || runs[0].Status != "running" {
				t.Fatal("timed-out recording unexpectedly completed", runs, readErr)
			}
		})
	}
}

func checkRestartWaitError(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil, nil)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	failure := errors.New("final collection failed after wait")
	calls := 0
	j := &backgroundJob{done: make(chan error, 1)}
	j.cancel = func() { j.done <- nil }
	j.poll = func() error {
		calls++
		if calls > 1 {
			return errors.Join(context.Canceled, failure)
		}
		return nil
	}
	f.e.cardSync = j
	f.e.deps.AfterTick = f.cancel
	if err := f.e.Run(f.ctx); !errors.Is(err, failure) || errors.Is(err, context.Canceled) {
		t.Fatal("wait cancellation hid final collection failure", err)
	}
	if err := f.e.Leave(context.Background()); !errors.Is(err, failure) || errors.Is(err, context.Canceled) {
		t.Fatal("Leave hid the saved final collection failure", err)
	}
}

func caseRestartContinuesImplement(t *testing.T) {
	t.Parallel()
	t.Run("raw round2 answer after request", checkRestartRawImplementAnswer)
	f := newFixture(t, oneTask(), nil)
	f.e = New(f.deps)
	blocked, continued := make(chan struct{}), make(chan codex.Request, 1)
	f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			f.clock.advance(3 * time.Hour)
			r := response(toolCall("write_file", map[string]string{"path": "t1.txt", "content": "before restart\n"}))
			r.Usage = codex.Usage{Input: 2000000, CachedInput: 1000000, Output: 1500000}
			r.Provider, r.Model, r.Account = "codex", "implementer", "original-account"
			return r, nil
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
	awaitSignal(t, f.waitCtx, blocked)
	first := runsAt(f.runs("t1"), "implement")[0]
	f.cancel()
	checkStopped(f, stopped)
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
	req := awaitSignal(t, f.waitCtx, continued)
	want := append(append([]codex.Item(nil), prior.Items...), codex.Item{Kind: "message", Role: "user", Text: restartMessage})
	if !reflect.DeepEqual(req.Items, want) {
		t.Fatalf("restart request differs: %+v", req.Items)
	}
	checkContinuedRuns(t, f, first)
	f.cancel()
	checkStopped(f, stopped)
}

func checkRestartRawImplementAnswer(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	requests := make(chan codex.Request, 3)
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		return passPacketReview(req), nil
	})
	f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return writeSubmit("t1.txt", "before answer\n"), nil
		case 1:
			return response(toolCall("ask_user", map[string]string{"question": "Round two choice?"})), nil
		case 2, 3:
			requests <- req
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		default:
			requests <- req
			return response(toolCall("write_file", map[string]string{"path": "t1.txt", "content": "answered\n"}), toolCall("submit", map[string]any{"summary": "Apply answer", "tests_run": []string{"fixture"}, "dispositions": []map[string]any{{"finding": 1, "action": "rejected", "reason": "Checked the requested behavior"}}})), nil
		}
	})
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	f.waitJobs()
	source := runsAt(f.runs("t1"), "implement")[1]
	if source.Round != 2 || source.Failure != graph.NeedsInput {
		t.Fatal("fixture did not produce the raw round-two question", source)
	}
	if err := f.db.Answer(f.ctx, ref(f.task("t1")), "Keep the second-round behavior", "human"); err != nil {
		t.Fatal(err)
	}
	if task := f.task("t1"); task.Status != graph.ReadyStatus || task.Attempt != source.Attempt {
		t.Fatal("answer did not commit Ready", task)
	}
	before, err := f.db.Events(f.ctx, source.ID)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		f.tick()
		req := awaitSignal(t, f.waitCtx, requests)
		checkRawAnswerRequest(t, req, "Round two choice?", "Keep the second-round behavior")
		checkRawAnswerSavedRequest(t, f, source, req)
		reopenRawAnswerFixture(t, f, source.Worktree)
	}
	f.done()
	checkRawAnswerRequest(t, awaitSignal(t, f.waitCtx, requests), "Round two choice?", "Keep the second-round behavior")
	checkRawAnswerSource(t, f, source.ID, "Round two choice?", "Keep the second-round behavior")
	checkRawAnswerRestartDone(t, f, source, before)
}

func reopenRawAnswerFixture(t *testing.T, f *fixture, worktree string) {
	f.cancel()
	f.waitJobs()
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	var err error
	f.db, err = store.Open(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	f.deps.Store = f.db
	f.ctx, f.cancel = context.WithCancel(f.waitCtx)
	t.Cleanup(f.cancel)
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(worktree, "t1.txt"))
	if err != nil || string(data) != "before answer\n" {
		t.Fatal("restart lost the original worktree", string(data), err)
	}
}

func checkRawAnswerRestartDone(t *testing.T, f *fixture, source store.Run, before []store.Event) {
	after, err := f.db.Events(f.ctx, source.ID)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("restart rewrote the original question/answer events", err)
	}
	implement := runsAt(f.runs("t1"), "implement")
	if len(implement) != 5 || len(runsAt(f.runs("t1"), "prepare")) != 1 {
		t.Fatal("answer restart prepared again or changed execution count", implement)
	}
	for i := 2; i < len(implement); i++ {
		var result attemptRunResult
		run := implement[i]
		if err := json.Unmarshal([]byte(run.Result), &result); err != nil || result.ContinuedFrom != implement[i-1].ID || run.Attempt != source.Attempt || run.Round != source.Round || run.Worktree != source.Worktree {
			t.Fatal("restart lost same-round implement ancestry", run, result, err)
		}
	}
	if err := checkImplementOrder(taskAttemptRuns(f.runs("t1"))); err != nil {
		t.Fatal(err)
	}
}

func checkRawAnswerSavedRequest(t *testing.T, f *fixture, source store.Run, req codex.Request) {
	implement := runsAt(f.runs("t1"), "implement")
	run := implement[len(implement)-1]
	if run.Attempt != source.Attempt || run.Round != source.Round || run.Worktree != source.Worktree {
		t.Fatal("Ready dispatch changed the answered execution", run)
	}
	events, err := f.db.Events(f.ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := RunRequests(events)
	if err != nil || len(saved) != 1 || !reflect.DeepEqual(saved[0].Items, req.Items) {
		t.Fatal("provider request was not durably stored", saved, err)
	}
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
	if spec.PriorTarget != (codex.TargetAccount{Provider: "codex", Model: "implementer", Account: "original-account"}) {
		t.Fatalf("long run lost its target: %+v", spec.PriorTarget)
	}
	if saved := runsAt(f.runs("t1"), "implement")[0]; saved.Usage != (store.Usage{Input: 2000000, CachedInput: 1000000, Output: 1500000}) || saved.FinishedAt.Sub(saved.StartedAt) != 3*time.Hour {
		t.Fatalf("long run lost usage or elapsed observation: %+v", saved)
	}
	if spec.RoundMessage != restartMessage || !reflect.DeepEqual(spec.Prior, prior) {
		t.Fatalf("wrong continued spec: %+v", spec)
	}
	if task := f.task("t1"); task.Status != graph.Running || task.Attempt != 1 {
		t.Fatalf("startup changed task: %+v", task)
	}
	data, err := os.ReadFile(filepath.Join(first.Worktree, "t1.txt"))
	if err != nil || string(data) != "before restart\n" {
		t.Fatalf("worktree lost: %q %v", data, err)
	}
}

func checkStopped(f *fixture, stopped <-chan error) {
	t := f.t
	select {
	case err := <-stopped:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Run returned %v", err)
		}
	case <-f.waitCtx.Done():
		t.Fatal("Run did not stop")
	}
}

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

func caseRestartLookSaved(t *testing.T) {
	t.Parallel()
	for _, boundary := range []string{"tool_result", "checkpoint", "refresh"} {
		t.Run(boundary, func(t *testing.T) {
			t.Parallel()
			checkRestartLook(t, boundary)
		})
	}
}

func caseRestartLookResponse(t *testing.T) {
	t.Parallel()
	for _, status := range []string{"completed", "incomplete", "failed"} {
		t.Run(status, func(t *testing.T) {
			t.Parallel()
			checkRestartLook(t, status)
		})
	}
}

func checkRestartLook(t *testing.T, boundary string) {
	f := newFixture(t, oneTask(), nil)
	_, a := seedTaskImplementRun(t, f, "t1")
	image := codex.Image{Mime: "image/png", Data: []byte("same stored look bytes")}
	spec := f.e.agentSpec(f.ctx, a, "implementer")
	spec.Packet = "ID: t1\nContinue looking."
	spec.Look = func(context.Context, agent.LookRequest) (string, codex.Image, error) {
		return "look-1.png", image, nil
	}
	ctx, cancel := context.WithCancel(f.waitCtx)
	defer cancel()
	responses := 0
	atResult := boundary == "tool_result" || boundary == "checkpoint" || boundary == "refresh"
	spec.Sink = func(kind string, payload json.RawMessage) error {
		if err := f.db.AppendEvent(f.ctx, a.runID, kind, string(payload), f.clock.Now()); err != nil {
			return err
		}
		if kind == agent.ModelResponse {
			responses++
		}
		if atResult && kind == agent.ToolResult || !atResult && kind == agent.ModelResponse && responses == 2 {
			cancel()
		}
		return nil
	}
	var sent codex.Request
	var sentJSON []byte
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("look", map[string]string{"path": "screen.png"})), nil
		}
		if atResult || n != 1 {
			t.Fatalf("request after interruption boundary: %d", n)
		}
		assertRestartLook(t, req, image, false)
		sent, sentJSON = req, restartLookJSON(t, req)
		resp := response(codex.Item{Kind: "message", Role: "assistant", Text: "saw the image"})
		resp.Status = boundary
		return resp, nil
	})
	if _, err := agent.Run(ctx, spec); !errors.Is(err, context.Canceled) {
		t.Fatalf("interrupted agent: %v", err)
	}
	events, err := f.db.Events(f.ctx, a.runID)
	if err != nil {
		t.Fatal(err)
	}
	if boundary == "checkpoint" || boundary == "refresh" {
		events = appendRestartLookSide(t, f, a.runID, events, boundary)
	}
	prior, found, err := conversationFromEvents(events)
	if err != nil || !found {
		t.Fatalf("look conversation: found=%v err=%v", found, err)
	}
	priorCopy := *prior
	priorCopy.Items = append([]codex.Item(nil), prior.Items...)
	before, err := RunRequests(events)
	if err != nil {
		t.Fatal(err)
	}
	beforeJSON := restartLookJSON(t, before)
	checkRestartLookRequest(t, f, spec, prior, image, boundary == "completed")
	if !reflect.DeepEqual(*prior, priorCopy) {
		t.Fatal("continuation rewrote its saved prior")
	}
	after, err := RunRequests(events)
	if err != nil || string(restartLookJSON(t, after)) != string(beforeJSON) {
		t.Fatalf("continuation rewrote saved requests: %v", err)
	}
	if sentJSON != nil && string(restartLookJSON(t, sent)) != string(sentJSON) {
		t.Fatal("delivery rewrote original image request")
	}
}

func appendRestartLookSide(t *testing.T, f *fixture, id int64, events []store.Event, boundary string) []store.Event {
	prior, found, err := conversationFromEvents(events)
	if err != nil || !found {
		t.Fatalf("look before side request: %v %v", found, err)
	}
	req := codex.Request{Items: prior.Items}
	resp := response(codex.Item{Kind: "message", Role: "assistant", Text: "side response must not enter the conversation"})
	if boundary == "checkpoint" {
		req.OutputSchema = json.RawMessage(`{}`)
	} else {
		req.Refresh, resp.Refresh = true, true
	}
	appendRestartEvent(t, f, id, agent.ModelRequest, req, f.clock.Now())
	appendRestartEvent(t, f, id, agent.ModelResponse, resp, f.clock.Now())
	events, err = f.db.Events(f.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return events
}

func checkRestartLookRequest(t *testing.T, f *fixture, spec agent.Spec, prior *agent.Conversation, image codex.Image, delivered bool) {
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		assertRestartLook(t, req, image, delivered)
		if strings.Contains(requestText(req), "side response") {
			t.Fatal("checkpoint or refresh entered continued conversation")
		}
		return response(toolCall("submit", map[string]any{"summary": "Look checked", "tests_run": []string{}})), nil
	})
	spec.Prior, spec.RoundMessage, spec.Sink = prior, restartMessage, nil
	spec.CheckSubmit, spec.SubmitNotice, spec.Join, spec.Close = nil, nil, nil, nil
	result, err := agent.Run(f.ctx, spec)
	if err != nil || result.Kind != "submit" {
		t.Fatalf("continued look: kind=%s err=%v", result.Kind, err)
	}
}

func assertRestartLook(t *testing.T, req codex.Request, image codex.Image, delivered bool) {
	_ = restartLookJSON(t, req)
	for _, item := range req.Items {
		if item.Text == "# Look delivered" {
			t.Fatal("delivery marker entered the provider request")
		}
	}
	if delivered {
		for _, item := range req.Items {
			if len(item.Images) != 0 {
				t.Fatal("completed image remains in the continued request")
			}
		}
	}
	message := restartLookMessage(t, req.Items)
	if delivered {
		if len(message.Images) != 0 || message.Text != "look-1.png을 보였다. 다시 보려면 look{evidence}를 부른다" {
			t.Fatalf("completed look was not replaced by its name: %+v", message)
		}
	} else if !reflect.DeepEqual(message.Images, []codex.Image{image}) {
		t.Fatalf("undelivered look lost its original image: %+v", message)
	}
}

func restartLookMessage(t *testing.T, items []codex.Item) codex.Item {
	for index, item := range items {
		if item.Kind != "function_call_output" || item.CallID != "look" {
			continue
		}
		if item.Output != "look-1.png" || index+1 >= len(items) {
			t.Fatalf("missing saved look result: %+v", item)
		}
		message := items[index+1]
		if message.Kind != "message" || message.Role != "user" {
			t.Fatalf("look is not followed by a user message: %+v", message)
		}
		return message
	}
	t.Fatal("saved look output absent from continued request")
	return codex.Item{}
}

func restartLookJSON(t *testing.T, value any) []byte {
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func caseRestartInvalidMaterialResets(t *testing.T) {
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
