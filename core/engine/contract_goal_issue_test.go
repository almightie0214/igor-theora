package engine

import (
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func caseIssueReviewFields(t *testing.T) { t.Parallel(); synctest.Test(t, bubblecaseIssueReviewFields) }

func bubblecaseIssueReviewFields(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	h := setIssueHost(f)
	f.provider.set("T-1/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return response(toolCall("submit_review", agent.Review{
			Verdict: "pass", Summary: "Reviewed", Prior: []agent.PriorFinding{}, Findings: []agent.Finding{
				{Severity: "minor", File: "follow-up.txt", Line: 1, Summary: "All fields", Reason: "First evidence", Trigger: "First situation", Fix: "First proposal"},
				{Severity: "minor", File: "follow-up.txt", Line: 2, Summary: "Trigger only", Reason: "Second evidence", Trigger: "Second situation"},
				{Severity: "minor", File: "follow-up.txt", Line: 3, Summary: "Fix only", Reason: "Third evidence", Fix: "Third proposal"},
				{Severity: "minor", File: "follow-up.txt", Line: 4, Summary: "No optional fields", Reason: "Fourth evidence"},
			},
		})), nil
	})
	f.done()
	waitIssueCopy(f)
	if task := f.task("T-1"); task.Status != graph.Done || task.MergedCommit == "" || task.MergedCommit != f.remoteHead() {
		t.Fatal("reviewed Task was not merged", task)
	}
	if len(h.comments) != 1 {
		t.Fatal("expected one merge comment", h.comments)
	}
	comment := h.comments[0]
	requireText(t, comment, "## Task review: G-1/T-1", "Verdict: pass", "1. [minor] follow-up.txt:1 — All fields\n   First evidence\n   Trigger: First situation\n   Fix: First proposal\n"+
		"2. [minor] follow-up.txt:2 — Trigger only\n   Second evidence\n   Trigger: Second situation\n"+
		"3. [minor] follow-up.txt:3 — Fix only\n   Third evidence\n   Fix: Third proposal\n"+
		"4. [minor] follow-up.txt:4 — No optional fields\n   Fourth evidence\n")
	if strings.Count(comment, "   Trigger:") != 2 || strings.Count(comment, "   Fix:") != 2 {
		t.Fatal("empty optional fields received labels", comment)
	}
}

func caseIssueClosedWhenLastTaskDone(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"single", "review", "updated-review"} {
		for _, failed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/failure=%t", mode, failed), fixtureBubble(func(t *testing.T) {
				f := issueCloseFixture(t, mode)
				h := setIssueHost(f)
				if failed {
					h.fail = "close"
				}
				f.done()
				waitIssueCopy(f)
				last := "T-1"
				if mode != "single" {
					last = "T-3"
				}
				if mode == "updated-review" {
					review, added := f.task(last), f.task("T-4")
					if review.Seq >= added.Seq || review.MergedCommit == added.MergedCommit || len(runsAt(f.runs(last), "merge")) != 1 {
						t.Fatal("expected final review fix after later-registered Task", review, added)
					}
				}
				if len(h.closes) != 1 || h.closes[0] != "Merged into main: "+f.task(last).MergedCommit {
					t.Fatal(h.closes)
				}
				if f.task(last).Status != graph.Done {
					t.Fatal(f.task(last))
				}
				for i := 0; i < 3; i++ {
					f.tick()
				}
				if len(h.closes) != 1 {
					t.Fatal("retried close", h.closes)
				}
				assertIssueCloseState(t, f, failed)
				if failed {
					requireText(t, f.log.String(), `"event":"close"`, `"exit":5`)
				}
			}))
		}
	}
}

func issueCloseFixture(t *testing.T, mode string) *fixture {
	tasks := oneTask()
	if mode != "single" {
		tasks = twoReviewTasks()
	}
	f := newFixture(t, tasks, nil)
	if mode == "updated-review" {
		patch := []byte(`{"id":"G-1","add":[{"title":"Added Task","spec":"Implement T-4","touches":["t3.txt"],"allowed":["t3.txt"]}]}`)
		if _, err := f.db.UpdateGoal(f.ctx, patch, "human"); err != nil {
			t.Fatal(err)
		}
		setGoalFindings(f)
		f.provider.set("T-3/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
			return goalFixedSubmit("final review fix\n", currentRoundHasFindings(req)), nil
		})
	}
	return f
}

func assertIssueCloseState(t *testing.T, f *fixture, failed bool) {
	if strings.Contains(f.log.String(), "secret diagnostic") {
		t.Fatal(f.log.String())
	}
	copies, err := f.db.IssueCopies(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if failed {
		if len(copies) != 1 || copies[0].Closed != -1 {
			t.Fatal(copies)
		}
	} else if len(copies) != 0 {
		t.Fatal(copies)
	}
}

func waitIssueCopy(f *fixture) {
	for {
		f.tick()
		f.waitJobs()
		f.tick()
		if f.e.issue == nil {
			return
		}
	}
}

func caseIssueFailureDoesNotBlockMerge(t *testing.T) {
	t.Parallel()
	for _, op := range []string{"edit", "comment"} {
		t.Run(op, fixtureBubble(func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			h := setIssueHost(f)
			h.fail = op
			f.done()
			waitIssueCopy(f)
			task := f.task("T-1")
			if task.MergedCommit == "" || task.Status != graph.Done || f.remoteHead() != task.MergedCommit {
				t.Fatal(task)
			}
			requireText(t, f.log.String(), `"level":"WARN"`, `"goal":"G-1"`, `"event":"merge_`+op+`"`, `"exit":5`)
			if strings.Contains(f.log.String(), "secret diagnostic") {
				t.Fatal(f.log.String())
			}
			for i := 0; i < 3; i++ {
				f.tick()
			}
			wantComments := 1
			if op == "edit" {
				wantComments = 0
			}
			if len(h.edits) != 1 || len(h.comments) != wantComments {
				t.Fatal(h.edits, h.comments)
			}
		}))
	}
}

func (h *issueHost) EditIssue(_ context.Context, n int, path string) ([]gitops.CommandResult, error) {
	if n != 9 {
		return nil, errors.New("wrong issue")
	}
	return h.sendIssue("edit", path)
}

func (h *issueHost) CommentIssue(_ context.Context, n int, path string) ([]gitops.CommandResult, error) {
	if n != 9 {
		return nil, errors.New("wrong issue")
	}
	return h.sendIssue("comment", path)
}

func (h *issueHost) CloseIssue(ctx context.Context, number int, text string) ([]gitops.CommandResult, error) {
	h.muIssue.Lock()
	defer h.muIssue.Unlock()
	tasks, err := h.f.db.Tasks(ctx, "G-1")
	if err != nil {
		return nil, err
	}
	if number != 9 || graph.GoalStatus(tasks) != "done" {
		h.f.t.Error("closed before all Tasks done", number, tasks)
	}
	h.closes = append(h.closes, text)
	if h.fail == "close" {
		return []gitops.CommandResult{{Argv: []string{"gh", "issue", "close", "9"}, ExitCode: 5, Stderr: "secret diagnostic"}}, errors.New("secret diagnostic")
	}
	return []gitops.CommandResult{{ExitCode: 0}}, nil
}

func setIssueHost(f *fixture) *issueHost {
	h := &issueHost{testHosting: &testHosting{f: f}}
	f.e.deps.Hosting = h
	goal, err := f.db.Goal(f.ctx, "G-1")
	if err != nil {
		f.t.Fatal(err)
	}
	tasks, err := f.db.Tasks(f.ctx, "G-1")
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.db.SetIssueCard(f.ctx, "G-1", issueHash(issueCard(goal, tasks))); err != nil {
		f.t.Fatal(err)
	}
	return h
}

type issueHost struct {
	*testHosting
	muIssue                 sync.Mutex
	edits, comments, closes []string
	fail                    string
}

func (h *issueHost) sendIssue(name, path string) ([]gitops.CommandResult, error) {
	h.muIssue.Lock()
	defer h.muIssue.Unlock()
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if name == "edit" {
		h.edits = append(h.edits, string(data))
	} else {
		h.comments = append(h.comments, string(data))
	}
	if h.fail == name {
		return []gitops.CommandResult{{ExitCode: 5, Stderr: "secret diagnostic"}}, errors.New("secret diagnostic")
	}
	return []gitops.CommandResult{{ExitCode: 0}}, nil
}

// Calls are recorded before blocking so tests observe the real transport boundary.
type issueJobHost struct {
	mu     sync.Mutex
	calls  []string
	bodies []string
	hook   func(context.Context, string, int, string) error
}

func (h *issueJobHost) call(ctx context.Context, step string, number int, text string) ([]gitops.CommandResult, error) {
	h.mu.Lock()
	h.calls = append(h.calls, fmt.Sprintf("%s:%d", step, number))
	h.bodies = append(h.bodies, text)
	hook := h.hook
	h.mu.Unlock()
	var err error
	if hook != nil {
		err = hook(ctx, step, number, text)
	}
	exit := 0
	if err != nil {
		exit = 5
	}
	return []gitops.CommandResult{{ExitCode: exit}}, err
}

func (h *issueJobHost) CreateIssue(ctx context.Context, _ string, path string) (int, string, []gitops.CommandResult, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, "", nil, err
	}
	records, err := h.call(ctx, "create", 42, string(data))
	return 42, "https://example.test/42", records, err
}
func (h *issueJobHost) EditIssue(ctx context.Context, n int, path string) ([]gitops.CommandResult, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return h.call(ctx, "edit", n, string(data))
}
func (h *issueJobHost) CommentIssue(ctx context.Context, n int, path string) ([]gitops.CommandResult, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return h.call(ctx, "comment", n, string(data))
}
func (h *issueJobHost) CloseIssue(ctx context.Context, n int, text string) ([]gitops.CommandResult, error) {
	return h.call(ctx, "close", n, text)
}
func (h *issueJobHost) snapshot() (string, string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return strings.Join(h.calls, ","), strings.Join(h.bodies, "\n")
}
func issueCopyState(t *testing.T, f *fixture) store.IssueCopy {
	t.Helper()
	copies, err := f.db.IssueCopies(f.ctx)
	if err != nil || len(copies) != 1 {
		t.Fatalf("copies=%+v err=%v", copies, err)
	}
	return copies[0]
}

func caseIssueJobCancellation(t *testing.T) {
	t.Parallel()
	for _, timeout := range []bool{false, true} {
		t.Run(fmt.Sprint(timeout), fixtureBubble(func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			goal, err := f.db.Goal(f.ctx, "G-1")
			if err != nil {
				t.Fatal(err)
			}
			tasks, err := f.db.Tasks(f.ctx, "G-1")
			if err != nil {
				t.Fatal(err)
			}
			if err := f.db.SetIssueCard(f.ctx, "G-1", issueHash(issueCard(goal, tasks))); err != nil {
				t.Fatal(err)
			}
			entered := make(chan struct{})
			h := &issueJobHost{hook: func(ctx context.Context, step string, _ int, _ string) error {
				if step != "edit" {
					return nil
				}
				if d, ok := f.clock.remaining(ctx); !ok || d != 2*time.Minute {
					t.Errorf("call deadline=%v %t", d, ok)
				}
				close(entered)
				<-ctx.Done()
				return ctx.Err()
			}}
			f.e.deps.Hosting = h
			f.done() // The collecting Tick must record done and return while EditIssue blocks.
			awaitSignal(t, f.waitCtx, entered)
			f.tick()
			if f.task("T-1").Status != graph.Done || len(f.e.background()) == 0 {
				t.Fatal("lost durable merge or background ownership")
			}
			if timeout {
				f.clock.advance(2 * time.Minute)
				waitIssueCopy(f)
				if f.e.retryReady("issue") {
					t.Fatal("timeout did not reserve retry")
				}
				if copy := issueCopyState(t, f); copy.Card != issueHash(issueCard(goal, tasks)) || copy.Noted["T-1"] {
					t.Fatal(copy)
				}
			} else if err := f.e.Leave(f.waitCtx); err != nil {
				t.Fatal(err)
			}
			calls, _ := h.snapshot()
			if calls != "edit:9" {
				t.Fatal("continued after failed edit", calls)
			}
		}))
	}
}

func caseIssueJobRestart(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, oneTask(), nil)
		h := &issueJobHost{}
		// Finish the Task without scheduling a copy, then publish after restarting.
		f.until(func() bool { return len(f.e.active) == 1 })
		f.waitJobs()
		f.e.deps.Hosting = h
		designOK(t, f.e.collectCompleted(f.ctx))
		if calls, _ := h.snapshot(); calls != "" || f.task("T-1").Status != graph.Done {
			t.Fatal(calls, f.task("T-1"))
		}
		deps := f.e.deps
		if err := f.e.Leave(f.waitCtx); err != nil {
			t.Fatal(err)
		}
		f.e = New(deps)
		waitIssueCopy(f)
		calls, body := h.snapshot()
		if calls != "edit:9,comment:9,close:9" {
			t.Fatal(calls)
		}
		requireText(t, body, "- [x] T-1", "Task merged: G-1/T-1", "Merged into main: "+f.task("T-1").MergedCommit)
		before := calls
		for range 3 {
			f.tick()
		}
		if calls, _ := h.snapshot(); calls != before {
			t.Fatal("repeated publication", calls)
		}
	})
}

func caseIssueJobState(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"open", "closed", "create-failed-then-done", "create-race", "close-restart"} {
		t.Run(state, fixtureBubble(func(t *testing.T) { checkIssueJobState(t, state) }))
	}
}

func checkIssueJobState(t *testing.T, state string) {
	f := newIssueFixture(t, oneTask(), nil, 0)
	clearSelection(t, f)
	entered, release := make(chan struct{}), make(chan struct{})
	failCreate := state == "create-failed-then-done"
	failClose := state == "close-restart"
	race := state == "create-race" || failClose
	h := &issueJobHost{hook: func(ctx context.Context, step string, _ int, _ string) error {
		if step == "create" && race {
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		if step == "create" && failCreate || step == "close" && failClose {
			return errors.New("fixture failure")
		}
		return nil
	}}
	f.e.deps.Hosting = h
	if state == "closed" {
		if _, err := f.db.CloseGoal(f.ctx, "G-1", "not needed", "human"); err != nil {
			t.Fatal(err)
		}
	}
	f.tick()
	if race {
		awaitSignal(t, f.waitCtx, entered)
		selectExecution(t, f, "project", "start", "")
		f.done()
		if goal, _ := f.db.Goal(f.ctx, "G-1"); goal.Issue != 0 {
			t.Fatal("number appeared before response", goal)
		}
		close(release)
	} else {
		waitIssueCopy(f)
	}
	if failCreate {
		before, _ := h.snapshot()
		for range 3 {
			f.tick()
		}
		if calls, _ := h.snapshot(); calls != before {
			t.Fatal("retried before deadline", calls)
		}
		selectExecution(t, f, "project", "start", "")
		f.done()
		failCreate = false // The failed worker has joined; no hosting job is running.
		f.clock.advance(time.Minute)
	}
	waitIssueCopy(f)
	checkIssueJobOutcome(t, f, h, state, &failClose)
}

func checkIssueJobOutcome(t *testing.T, f *fixture, h *issueJobHost, state string, failClose *bool) {
	goal, err := f.db.Goal(f.ctx, "G-1")
	if err != nil || goal.Issue != 42 {
		t.Fatal("created number lost", goal, err)
	}
	if *failClose {
		if copy := issueCopyState(t, f); copy.Closed != -1 || !copy.Noted["T-1"] {
			t.Fatal(copy)
		}
		deps := f.e.deps
		if err := f.e.Leave(f.waitCtx); err != nil {
			t.Fatal(err)
		}
		*failClose = false
		f.e = New(deps)
		waitIssueCopy(f)
	}
	calls, body := h.snapshot()
	requireText(t, calls, "create:42")
	if state == "open" {
		if calls != "create:42" {
			t.Fatal(calls)
		}
		if copy := issueCopyState(t, f); copy.Card == "" {
			t.Fatal(copy)
		}
	} else {
		copies, err := f.db.IssueCopies(f.ctx)
		if err != nil || len(copies) != 0 {
			t.Fatal(copies, err)
		}
		requireText(t, calls, "close:42")
		if state == "closed" {
			requireText(t, body, "Closed: not needed")
		} else {
			requireText(t, body, "- [x] T-1", "Task merged: G-1/T-1", "Merged into main: "+f.task("T-1").MergedCommit)
		}
	}
	for range 3 {
		f.tick()
	}
	if after, _ := h.snapshot(); after != calls {
		t.Fatal("same state sent again", calls, after)
	}
}

func caseIssueJobIsolation(t *testing.T) {
	t.Parallel()
	for _, failedStep := range []string{"create", "edit", "comment", "close"} {
		t.Run(failedStep, fixtureBubble(func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			f.done()
			tasks := []graph.Task{{ID: "T-2", GoalID: "G-2", Title: "B", Status: graph.ReadyStatus}}
			if err := f.db.AddGoal(f.ctx, graph.Goal{ID: "G-2", Title: "B", Issue: 10}, tasks, nil); err != nil {
				t.Fatal(err)
			}
			scopeSQL(t, f, "UPDATE tasks SET status='done',merged_commit=? WHERE goal_id='G-2'", f.task("T-1").MergedCommit)
			if failedStep == "create" {
				scopeSQL(t, f, "UPDATE goals SET issue=0 WHERE id='G-1'")
			}
			failedNumber := 9
			if failedStep == "create" {
				failedNumber = 42
			}
			h := &issueJobHost{hook: func(_ context.Context, step string, n int, _ string) error {
				if n == failedNumber && step == failedStep {
					return errors.New("Goal A failure")
				}
				return nil
			}}
			f.e.deps.Hosting = h
			waitIssueCopy(f)
			calls, _ := h.snapshot()
			requireText(t, calls, "edit:10,comment:10,close:10")
			if copy := issueCopyState(t, f); copy.Goal.ID != "G-1" {
				t.Fatal("failed Goal lost", copy)
			}
			for range 3 {
				f.tick()
			}
			if after, _ := h.snapshot(); after != calls {
				t.Fatal("retried early", after)
			}
			f.clock.advance(time.Minute)
			waitIssueCopy(f)
			after, _ := h.snapshot()
			if after == calls || strings.Count(after, "close:10") != 1 {
				t.Fatal("retry lost isolation", after)
			}
		}))
	}
}
