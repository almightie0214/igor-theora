package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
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
		t.Run(tc.name, parallelFixtureBubble(func(t *testing.T) {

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
		}))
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
		t.Run(tc.name, parallelFixtureBubble(func(t *testing.T) {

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
			err = f.db.FinishRun(writeCtx, run, "succeeded", "", "{}", f.clock.Now())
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
			runs, readErr := f.db.ScreenRuns(f.waitCtx, []int64{run}, 1<<63-1)
			if readErr != nil || len(runs) != 1 || runs[0].Status != "running" {
				t.Fatal("timed-out recording unexpectedly completed", runs, readErr)
			}
		}))
	}
}

func checkRestartWaitError(t *testing.T) { t.Parallel(); synctest.Test(t, bubblecheckRestartWaitError) }

func bubblecheckRestartWaitError(t *testing.T) {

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

// resumeEntry is the only restart rule: it reads the attempt's runs and the pending failure source.
func TestResumeEntry(t *testing.T) {
	t.Parallel()
	prepare := store.Run{ID: 1, Stage: "prepare", Status: "succeeded", Round: 1, BaseCommit: "b0"}
	implement := store.Run{ID: 2, Stage: "implement", Status: "interrupted", Round: 1, BaseCommit: "b0"}
	capture := store.Run{ID: 3, Stage: "capture", Status: "interrupted", Round: 1, BaseCommit: "b0"}
	round2 := store.Run{ID: 4, Stage: "implement", Status: "interrupted", Round: 2, BaseCommit: "b0"}
	heldRound1 := store.Run{ID: 10, Stage: "implement", Status: "interrupted", Round: 1, BaseCommit: "b0", Result: `{"summary":"done","tests_run":[]}`}
	doneRound1 := store.Run{ID: 11, Stage: "implement", Status: "succeeded", Round: 1, BaseCommit: "b0", Result: `{"summary":"done","tests_run":[]}`}
	heldRound2 := store.Run{ID: 12, Stage: "implement", Status: "interrupted", Round: 2, BaseCommit: "b0", Result: `{"summary":"done","tests_run":[]}`}
	failedSubmit := store.Run{ID: 13, Stage: "implement", Status: "failed", Failure: graph.ProviderUnavailable, Round: 2, BaseCommit: "b0", Result: `{"summary":"ignored","tests_run":[]}`}
	failedRound1Submit := store.Run{ID: 14, Stage: "implement", Status: "failed", Failure: graph.InternalError, Round: 1, BaseCommit: "b0", Result: `{"summary":"ignored","tests_run":[]}`}
	badSubmit := store.Run{ID: 15, Stage: "implement", Status: "interrupted", Round: 2, BaseCommit: "b0", Result: `{bad`}
	providerRejected := store.Run{ID: 16, Stage: "implement", Status: "failed", Failure: graph.ProviderRejected, Round: 2, BaseCommit: "b0"}
	merge := store.Run{ID: 5, Stage: "merge", Status: "interrupted", Round: 2, BaseCommit: "b0"}
	interruptedPrepare := store.Run{ID: 6, Stage: "prepare", Status: "interrupted", Round: 1, BaseCommit: "b0"}
	chosen := store.Run{ID: 7, Stage: "capture", Status: "failed", Failure: graph.EmptyCandidate, Round: 1, BaseCommit: "b0"}
	// A split keeps the attempt number; its last root is the failure the split replaced.
	splitSource := store.Run{ID: 9, Stage: "capture", Status: "failed", Failure: graph.ReviewRejected, Round: 2, BaseCommit: "b0", CandidateCommit: "c0"}
	for _, row := range []struct {
		name    string
		task    graph.Task
		runs    []store.Run
		pending int64
		want    string
	}{
		{name: "attempt zero prepares", task: graph.Task{Attempt: 0}},
		{name: "no successful prepare prepares", task: graph.Task{Status: graph.Running, Attempt: 1}, runs: []store.Run{interruptedPrepare}},
		{name: "pending choice wins", task: graph.Task{Status: graph.Running, Attempt: 1}, runs: []store.Run{prepare, chosen}, pending: chosen.ID, want: "attempt_choice"},
		{name: "merge root confirms publication", task: graph.Task{Status: graph.Running, Attempt: 1}, runs: []store.Run{prepare, implement, capture, round2, merge}, want: "merge_confirm"},
		{name: "answered wait implements", task: graph.Task{Status: graph.Paused, PauseReason: graph.AnswerWait, Attempt: 1}, runs: []store.Run{prepare, implement, capture}, want: "implement"},
		{name: "round one without capture implements", task: graph.Task{Status: graph.Running, Attempt: 1}, runs: []store.Run{prepare, implement}, want: "implement"},
		{name: "round one interrupted implement with stored submit captures", task: graph.Task{Status: graph.Running, Attempt: 1}, runs: []store.Run{prepare, heldRound1}, want: "capture"},
		{name: "round one succeeded implement with stored submit captures", task: graph.Task{Status: graph.Running, Attempt: 1}, runs: []store.Run{prepare, doneRound1}, want: "capture"},
		{name: "later round interrupted implement with stored submit captures", task: graph.Task{Status: graph.Running, Attempt: 1}, runs: []store.Run{prepare, implement, capture, heldRound2}, want: "capture"},
		{name: "captured round recaptures", task: graph.Task{Status: graph.Running, Attempt: 1}, runs: []store.Run{prepare, implement, capture}, want: "capture"},
		{name: "later round implement resumes", task: graph.Task{Status: graph.Running, Attempt: 1}, runs: []store.Run{prepare, implement, capture, round2}, want: "implement"},
		{name: "later round provider rejected implement resumes", task: graph.Task{Status: graph.Running, Attempt: 1}, runs: []store.Run{prepare, implement, capture, providerRejected}, want: "implement"},
		{name: "failed implement submit is ignored on later round", task: graph.Task{Status: graph.Running, Attempt: 1}, runs: []store.Run{prepare, implement, capture, failedSubmit}, want: "implement"},
		{name: "failed implement submit is ignored on round one", task: graph.Task{Status: graph.Running, Attempt: 1}, runs: []store.Run{prepare, failedRound1Submit}, want: "implement"},
		{name: "malformed implement submit resumes implement", task: graph.Task{Status: graph.Running, Attempt: 1}, runs: []store.Run{prepare, implement, capture, badSubmit}, want: "implement"},
		{name: "auxiliary roots are not the attempt", task: graph.Task{Status: graph.Running, Attempt: 1}, runs: []store.Run{prepare, implement, {ID: 8, Stage: "gate", Status: "failed", Round: 1, Worktree: "/p/.theora/worktrees/integration"}}, want: "implement"},
		{name: "split pending prepares again", task: graph.Task{Status: graph.Pending, Attempt: 2}, runs: []store.Run{prepare, implement, splitSource}, want: ""},
		{name: "split prerequisite done prepares again", task: graph.Task{Status: graph.ReadyStatus, Attempt: 2}, runs: []store.Run{prepare, implement, splitSource}, want: ""},
		{name: "running exhausted failure keeps its stage", task: graph.Task{Status: graph.Running, Attempt: 2}, runs: []store.Run{prepare, implement, splitSource}, want: "capture"},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			if got := resumeEntry(row.task, row.runs, row.pending); got != row.want {
				t.Fatalf("resumeEntry = %q, want %q", got, row.want)
			}
		})
	}
}

// A recorded merge publication finishes the Task without another push.
func caseRestartConfirmsPublication(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseRestartConfirmsPublication)
}

func bubblecaseRestartConfirmsPublication(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	pushes, next, offline := 0, "", false
	g := publicationGit{Git: f.git}
	g.push = func(ctx context.Context, remote, commit, branch string) error {
		pushes++
		if err := f.git.PushCommit(ctx, remote, commit, branch); err != nil {
			return err
		}
		next, offline = commit, true
		return errors.New("publication response lost")
	}
	g.fetch = func(ctx context.Context, remote, branch string) (gitops.CommandResult, error) {
		if offline {
			return gitops.CommandResult{}, errors.New("publication confirmation offline")
		}
		return f.git.Fetch(ctx, remote, branch)
	}
	f.e.deps.Git = g
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	if err := f.e.start(f.ctx, ref(f.task("T-1"))); err != nil {
		t.Fatal(err)
	}
	awaitAttempt(f, f.e.active[taskKey{"G-1", "T-1"}])
	if err := f.e.collect(f.ctx); err != nil {
		t.Fatal(err)
	}
	merges := runsAt(f.runs("T-1"), "merge")
	if len(merges) != 1 || !strings.Contains(merges[0].Result, `"publication_unknown":true`) {
		t.Fatalf("fixture did not reach uncertain publication: %+v", merges)
	}
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	prior, err := f.e.resume(f.ctx, f.task("T-1"))
	if err != nil || prior == nil || prior.entry != "merge_confirm" {
		runs, _ := f.deps.Store.Runs(f.ctx, ref(f.task("T-1")), new(int(1)))
		t.Fatalf("publication confirmation entry missing: %+v %v entry=%q task=%+v runs=%+v", prior, err, resumeEntry(f.task("T-1"), runs, 0), f.task("T-1"), runs)
	}
	offline = false
	out := f.e.runAttempt(f.ctx, prior, false)
	if out.err != nil || out.event.Kind != graph.AttemptMerged || out.event.Commit != next {
		t.Fatalf("recorded publication did not finish the Task: %+v %s", out, f.log.String())
	}
	if pushes != 1 {
		t.Fatalf("restart published again: %d", pushes)
	}
}

// A recorded ownership mismatch replaces the tree, while a failed ownership read only defers to the next start.
func caseRestartOwnership(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"mismatch", "read"} {
		t.Run(kind, parallelFixtureBubble(func(t *testing.T) {

			f := newFixture(t, oneTask(), nil)
			crashedCapture(t, f)
			g := &registrationGit{Git: f.git}
			f.deps.Git = g
			f.e = New(f.deps)
			prior, err := f.e.resume(f.ctx, f.task("T-1"))
			if err != nil || prior == nil || prior.entry != "capture" {
				t.Fatalf("capture restart entry missing: %+v %v", prior, err)
			}
			before := len(f.calls("RemoveWorktree"))
			g.armed.Store(true)
			g.fail.Store(kind == "read")
			out := f.e.runAttempt(f.ctx, prior, false)
			if kind == "read" {
				if out.err == nil || len(f.calls("RemoveWorktree")) != before {
					t.Fatalf("failed read removed the tree: %+v %s", out, f.log.String())
				}
				return
			}
			if out.err != nil || out.event.Kind != graph.AttemptMerged {
				t.Fatalf("ownership mismatch did not replace the tree: %+v %s", out, f.log.String())
			}
			checkReplacedTree(t, f, before)
		}))
	}
}

// registrationGit hides or corrupts the recorded ownership once armed.
type registrationGit struct {
	Git
	armed, fail atomic.Bool
}

func (g *registrationGit) Registration(ctx context.Context, path string) (string, string, error) {
	if g.armed.Load() && g.fail.Load() {
		return "", "", errors.New("ownership read failed")
	}
	branch, owner, err := g.Git.Registration(ctx, path)
	if g.armed.Load() {
		owner = "theora/other/task/a1"
	}
	return branch, owner, err
}

// An owned worktree in another in-progress operation is replaced: salvage patch, new worktree, same attempt.
func caseRestartReplacesTree(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseRestartReplacesTree)
}

func bubblecaseRestartReplacesTree(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	crashedCapture(t, f)
	// A stopped cherry-pick leaves an operation the resumed capture cannot use; replacing the tree removes it.
	g := &taskSequencerGit{Git: f.git, first: true}
	g.active.Store(true)
	f.deps.Git = g
	f.e = New(f.deps)
	prior, err := f.e.resume(f.ctx, f.task("T-1"))
	if err != nil || prior == nil || prior.entry != "capture" {
		t.Fatalf("capture restart entry missing: %+v %v", prior, err)
	}
	before := len(f.calls("RemoveWorktree"))
	out := f.e.runAttempt(f.ctx, prior, false)
	if out.err != nil || out.event.Kind != graph.AttemptMerged {
		t.Fatalf("replaced tree did not finish the attempt: %+v %s", out, f.log.String())
	}
	checkReplacedTree(t, f, before)
}

// crashedCapture leaves the attempt with a succeeded implement and an interrupted capture.
func crashedCapture(t *testing.T, f *fixture) {
	t.Helper()
	_, a := seedTaskImplementRun(t, f, "T-1")
	f.provider.set("T-1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return writeSubmit("t1.txt", "first\n"), nil
	})
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.e.openStage(f.ctx, a, "capture"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
}

func checkReplacedTree(t *testing.T, f *fixture, before int) {
	t.Helper()
	if len(runsAt(f.runs("T-1"), "prepare")) != 2 || len(f.calls("RemoveWorktree")) <= before {
		t.Fatalf("replaced tree was not prepared again: %+v", f.runs("T-1"))
	}
	if len(f.calls("Salvage")) == 0 {
		t.Fatal("replaced tree kept no salvage patch")
	}
	var salvaged string
	for _, run := range f.runs("T-1") {
		events, err := f.db.Events(f.ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			var note struct {
				Patch string `json:"salvage_patch"`
			}
			if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && note.Patch != "" {
				salvaged = note.Patch
			}
		}
	}
	if !strings.HasSuffix(salvaged, fmt.Sprintf("-r%d.patch", runsAt(f.runs("T-1"), "capture")[0].ID)) {
		t.Fatalf("salvage patch is not named after the run that owned the tree: %q", salvaged)
	}
}

// A split returns the original Task to pending; after its prerequisite finishes it implements the appended obligation.
func caseRestartAfterSplit(t *testing.T) { t.Parallel(); synctest.Test(t, bubblecaseRestartAfterSplit) }

func bubblecaseRestartAfterSplit(t *testing.T) {
	f := flowFixture(t)
	f.deps.Roles.Implementer = turnTestRole([]string{"a", "b"})
	f.e = New(f.deps)
	designOK(t, f.e.Reset(f.ctx))
	integration := "元の完了条件を保持して統合する"
	f.provider.set("T-1/a", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n < 6 {
			resp := loopSubmit(fmt.Sprintf("a%d\n", n), min(n%3, 1))
			resp.Provider, resp.Model = req.Provider, req.Model
			return resp, nil
		}
		requireText(t, requestText(req), integration)
		return codex.Response{}, codex.ErrContextOverflow
	})
	f.provider.set("T-1/b", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n < 3 {
			resp := loopSubmit(fmt.Sprintf("b%d\n", n), min(n, 1))
			resp.Provider, resp.Model = req.Provider, req.Model
			return resp, nil
		}
		requireText(t, requestText(req), integration)
		resp := writeSubmit("t1.txt", "integrated\n")
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	rejections, splits := 0, 0
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if id := flowRequestID(req); id != 0 {
			splits++
			return response(attemptAdviceReply(id, "split")), nil
		}
		rejections++
		switch rejections {
		case 1, 4, 7:
			return rejectReview(), nil
		case 2, 3, 5, 6, 8, 9:
			return rejectReview(1), nil
		default:
			return passPacketReview(req), nil
		}
	})
	f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	for i := range 3 {
		f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
		if out := f.e.attempt(f.ctx, f.task("T-1"), nil); out.err != nil {
			t.Fatalf("exhausted attempt %d: %+v %s", i+1, out, f.log.String())
		}
	}
	designOK(t, f.e.collect(f.ctx))
	if task := f.task("T-1"); task.Status != graph.Pending || task.Attempt != 3 {
		t.Fatalf("exhausted retries did not split: %+v %s", task, f.log.String())
	}
	next := f.commit(map[string]string{"small.go": "landed split prerequisite\n"})
	f.moveMain(next)
	completeSplitPrerequisite(t, f, "T-2", next)
	checkSplitPrepareGap(t, f)
	f.until(func() bool { return f.task("T-1").Status == graph.Done })
	assertRestartAfterSplit(t, f, next, splits)
}

func assertRestartAfterSplit(t *testing.T, f *fixture, next string, splits int) {
	t.Helper()
	implements := runsAt(f.runs("T-1"), "implement")
	if len(implements) != 12 || implements[9].Attempt != 3 || implements[9].Round != 1 || implements[10].Attempt != 4 || implements[11].Attempt != 5 {
		t.Fatalf("split Task did not reset and retry from first model: %+v %s", implements, f.log.String())
	}
	if start := runModelStart(t, f, implements[9].ID); start != "a" {
		t.Fatalf("post-split implement model_start = %q; want first chain model a", start)
	}
	if prepares := runsAt(f.runs("T-1"), "prepare"); len(prepares) != 6 || resumeBase(prepares[3]) != next {
		t.Fatalf("split Task reused the failed attempt's worktree or base: %+v", prepares)
	}
	if splits != 1 || f.task("T-1").Attempt != 5 || f.fileAt(f.head(), "t1.txt") != "integrated\n" {
		t.Fatalf("post-split exhaustion did not retry and integrate: splits=%d task=%+v", splits, f.task("T-1"))
	}
}

func runModelStart(t *testing.T, f *fixture, runID int64) string {
	t.Helper()
	events, err := f.db.Events(f.ctx, runID)
	designOK(t, err)
	for _, event := range events {
		var note struct {
			ModelStart *codex.Target `json:"model_start"`
		}
		if event.Kind == agent.Note && json.Unmarshal([]byte(event.Payload), &note) == nil && note.ModelStart != nil {
			return note.ModelStart.Model
		}
	}
	return ""
}

// The applied split retires its base and model turn before the new prepare opens, even across reset.
func checkSplitPrepareGap(t *testing.T, f *fixture) {
	t.Helper()
	if prior, err := f.e.resume(f.ctx, f.task("T-1")); err != nil || prior != nil {
		t.Fatalf("split Task resumed an exhausted attempt instead of preparing again: %+v %v", prior, err)
	}
	f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	f.e = New(f.deps)
	if prior, err := f.e.resume(f.ctx, f.task("T-1")); err != nil || prior != nil {
		t.Fatalf("split gap resumed dead execution: %+v %v", prior, err)
	}
	before, err := f.db.ModelTurn(f.ctx, ref(f.task("T-1")), 3)
	designOK(t, err)
	if before != nil {
		t.Fatalf("split fixture kept retry model turn: %+v", before)
	}
	f.e = New(f.deps)
	entered, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	f.e.beforeAttempt = func() { close(entered); <-release }
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	j := f.e.active[taskKey{"G-1", "T-1"}]
	f.tick()
	after, err := f.db.ModelTurn(f.ctx, ref(f.task("T-1")), 3)
	designOK(t, err)
	if j == nil || j.restartStop || j.state.round != 1 || f.task("T-1").Attempt != 3 || len(runsAt(f.runs("T-1"), "prepare")) != 3 || after != nil {
		t.Fatal("split gap canceled the fresh execution or kept its old model turn", f.task("T-1"), after)
	}
	f.e.beforeAttempt = nil
}

// completeSplitPrerequisite finishes one child of a split so the original Task's dependencies are done.
func completeSplitPrerequisite(t *testing.T, f *fixture, id, commit string) {
	t.Helper()
	if task := f.task(id); task.Status == graph.Pending {
		f.transition(id, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	}
	f.transition(id, graph.Event{Kind: graph.AttemptStarted})
	f.transition(id, graph.Event{Kind: graph.AttemptMerged, Commit: commit})
	task := f.task(id)
	if task.Status != graph.Done {
		t.Fatalf("prerequisite %s not done: %+v", id, task)
	}
}

// An interrupted capture restarts from capture, so gate and review run again.
func caseRestartRecaptures(t *testing.T) { t.Parallel(); synctest.Test(t, bubblecaseRestartRecaptures) }

func bubblecaseRestartRecaptures(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	crashedCapture(t, f)
	reviewed := 0
	f.provider.set("T-1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		reviewed++
		return passReview(), nil
	})
	f.e = New(f.deps)
	prior, err := f.e.resume(f.ctx, f.task("T-1"))
	if err != nil || prior == nil || prior.entry != "capture" {
		t.Fatalf("capture entry missing: %+v %v", prior, err)
	}
	out := f.e.runAttempt(f.ctx, prior, false)
	if out.err != nil || out.event.Kind != graph.AttemptMerged {
		t.Fatalf("restart did not finish from capture: %+v %s", out, f.log.String())
	}
	if reviewed == 0 || len(runsAt(f.runs("T-1"), "capture")) != 2 || len(runsAt(f.runs("T-1"), "gate")) != 1 {
		t.Fatalf("restart reused the dead round: %d reviews %+v", reviewed, f.runs("T-1"))
	}
}

func caseRestartSyncedCandidate(t *testing.T) {
	t.Parallel()
	for _, boundary := range []string{"after-capture", "after-review-pass"} {
		t.Run(boundary, parallelFixtureBubble(func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			originalBase := f.base
			base, candidate := seedSyncedCandidate(t, f, boundary)
			f.e = New(f.deps)
			designOK(t, f.e.Reset(f.ctx))
			prior, err := f.e.resume(f.ctx, f.task("T-1"))
			if err != nil || prior == nil || prior.entry != "capture" || prior.round != 1 {
				t.Fatalf("round 1 capture entry missing: %+v %v", prior, err)
			}
			wantBase, wantCandidate := originalBase, ""
			wantReviews := 1
			if boundary == "after-review-pass" {
				wantBase, wantCandidate, wantReviews = base, candidate, 2
			}
			if prior.base != wantBase || prior.candidate != wantCandidate {
				t.Fatalf("restart preconditions changed: base=%s candidate=%s", prior.base, prior.candidate)
			}
			out := f.e.runAttempt(f.ctx, prior, false)
			if out.err != nil || out.event.Kind != graph.AttemptMerged || out.event.Commit != candidate {
				t.Fatalf("recapture rejected an accepted sync: %+v; %s", out, f.log.String())
			}
			runs := f.runs("T-1")
			captures := runsAt(runs, "capture")
			if len(captures) != 2 {
				t.Fatal("restart did not recapture the synchronized candidate", captures)
			}
			requireCapturedCandidate(t, captures[1], 1, candidate)
			counts := []int{len(runsAt(runs, "implement")), len(runsAt(runs, "review")), len(runsAt(runs, "gate")), f.task("T-1").Attempt}
			if !reflect.DeepEqual(counts, []int{1, wantReviews, 1, 1}) {
				t.Fatal("restart did not continue to review and gate in the same round", runs)
			}
		}))
	}
}

// Accept a real Task change which main independently includes before capture synchronizes it.
func seedSyncedCandidate(t *testing.T, f *fixture, boundary string) (string, string) {
	t.Helper()
	a := seedSubmittedAttempt(t, f)
	base := moveSyncHead(f, "t1.txt", "first\n")
	designOK(t, f.e.stage(f.ctx, a, "capture", func() error { return f.e.captureForRound(f.ctx, a) }))
	files, err := f.git.ChangedFiles(f.ctx, base, a.candidate)
	if err != nil || a.base != base || a.candidate == base || len(files) != 0 {
		t.Fatalf("not a content-identical synchronized candidate: base=%s candidate=%s files=%v err=%v", a.base, a.candidate, files, err)
	}
	if boundary == "after-review-pass" {
		designOK(t, f.e.stage(f.ctx, a, "review", func() error { return f.e.reviewRound(f.ctx, a) }))
	}
	return base, a.candidate
}

func seedRestartAttempt(t *testing.T, f *fixture) (graph.Task, *attemptState) {
	task, a := seedTaskImplementRun(t, f, "T-1")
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
		t.Run(boundary, parallelFixtureBubble(func(t *testing.T) {

			checkRestartLook(t, boundary)
		}))
	}
}

func caseRestartLookResponse(t *testing.T) {
	t.Parallel()
	for _, status := range []string{"completed", "incomplete", "failed"} {
		t.Run(status, parallelFixtureBubble(func(t *testing.T) {

			checkRestartLook(t, status)
		}))
	}
}

func checkRestartLook(t *testing.T, boundary string) {
	f := newFixture(t, oneTask(), nil)
	_, a := seedTaskImplementRun(t, f, "T-1")
	image := codex.Image{Mime: "image/png", Data: []byte("same stored look bytes")}
	spec := f.e.agentSpec(f.ctx, a, "implementer")
	spec.Packet = "ID: T-1\nContinue looking."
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
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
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
	var recorded any = resp
	if req.Refresh {
		recorded = agent.RefreshResponse(resp, f.clock.Now())
	}
	appendRestartEvent(t, f, id, agent.ModelResponse, recorded, f.clock.Now())
	events, err = f.db.Events(f.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return events
}

func checkRestartLookRequest(t *testing.T, f *fixture, spec agent.Spec, prior *agent.Conversation, image codex.Image, delivered bool) {
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		assertRestartLook(t, req, image, delivered)
		if strings.Contains(requestText(req), "side response") {
			t.Fatal("checkpoint or refresh entered continued conversation")
		}
		return response(toolCall("submit", map[string]any{"summary": "Look checked", "tests_run": []string{}})), nil
	})
	spec.Prior, spec.Sink = prior, nil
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

func caseRestartScriptExit(t *testing.T) { t.Parallel(); synctest.Test(t, bubblecaseRestartScriptExit) }

func bubblecaseRestartScriptExit(t *testing.T) {

	f := newFixture(t, twoReviewTasks(), nil)
	f.provider.set("T-3/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		runtime.Goexit()
		return codex.Response{}, nil
	})
	f.until(func() bool { return f.e.goalReview != nil })
	f.waitJobs()
	runs := runsAt(f.runs("T-3"), "goal_review")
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
