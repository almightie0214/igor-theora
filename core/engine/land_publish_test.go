package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/release"
)

type mainIssueHosting struct {
	*testHosting
	failClose     bool
	failComment   bool
	closeComments []string
}

func (h *mainIssueHosting) CommentIssue(ctx context.Context, n int, path string) ([]gitops.CommandResult, error) {
	records, err := h.testHosting.CommentIssue(ctx, n, path)
	if h.failComment {
		records[0].ExitCode = 6
		records[0].Stderr = "private comment diagnostic"
		err = errors.New("private comment diagnostic")
	}
	return records, err
}

func (h *mainIssueHosting) CloseIssue(ctx context.Context, n int, comment string) ([]gitops.CommandResult, error) {
	goal, err := h.f.db.Goal(ctx, "g1")
	if err != nil || goal.LandedCommit == "" || comment != "Merged into main: "+goal.LandedCommit || n != goal.Issue {
		h.f.t.Errorf("close before landed record or wrong input: goal=%+v n=%d comment=%q err=%v", goal, n, comment, err)
	}
	h.mu.Lock()
	h.closeComments = append(h.closeComments, comment)
	h.mu.Unlock()
	records, err := h.testHosting.CloseIssue(ctx, n, comment)
	if h.failClose {
		records[0].ExitCode = 5
		records[0].Stderr = "private diagnostic"
		err = errors.New("private diagnostic")
	}
	return records, err
}

func mainIssueFixture(t *testing.T, fail bool) (*fixture, *mainIssueHosting) {
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	h := &mainIssueHosting{testHosting: &testHosting{f: f}, failClose: fail}
	f.e.deps.Hosting = h
	return f, h
}

func TestE2EMainMergeWithoutPR(t *testing.T) {
	t.Parallel()
	f, h := mainIssueFixture(t, false)
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil || goal.PR != 0 {
		t.Fatal(goal, err)
	}
	run := waitRelease(f, 1)
	value := releaseValue(t, run)
	goal, err = f.db.Goal(f.ctx, "g1")
	if err != nil || run.Status != "succeeded" || value.MergedCommit == "" || goal.LandedCommit != value.MergedCommit || goal.PR != 0 {
		t.Fatal(goal, run, value, err)
	}
	if got := f.gitCmd("--git-dir="+f.fixtureRemote, "rev-parse", "main"); got != goal.LandedCommit {
		t.Fatal(got, goal)
	}
	calls, _ := h.snapshot()
	if calls != "close,comment" {
		t.Fatal("unexpected hosting operations", calls)
	}
	events, err := f.db.Events(f.ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if strings.Contains(event.Payload, `"pr"`) {
			t.Fatal("PR invocation or field", event)
		}
	}
	if strings.Contains(run.Result, `"pr"`) {
		t.Fatal(run.Result)
	}
}

func TestE2EMainMergeClosesIssue(t *testing.T) {
	t.Parallel()
	f, h := mainIssueFixture(t, false)
	run := waitRelease(f, 1)
	value := releaseValue(t, run)
	h.mu.Lock()
	comments := append([]string(nil), h.closeComments...)
	h.mu.Unlock()
	if len(comments) != 1 || comments[0] != "Merged into main: "+value.MergedCommit {
		t.Fatal(comments, value)
	}
	events, err := f.db.Events(f.ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf(`"argv":["gh","issue","close","9","--comment","Merged into main: %s"]`, value.MergedCommit)
	calls := 0
	for _, event := range events {
		if event.Kind == "tool_call" && strings.Contains(event.Payload, want) {
			calls++
		}
	}
	if calls != 1 || value.IssueCloseFailed != 0 {
		t.Fatal(calls, value, events)
	}
}

func TestE2EIssueCloseFailureRecorded(t *testing.T) {
	t.Parallel()
	f, h := mainIssueFixture(t, true)
	run := waitRelease(f, 1)
	value := releaseValue(t, run)
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil || value.IssueCloseFailed != 9 || value.MergedCommit == "" || goal.LandedCommit != value.MergedCommit || run.Status != "succeeded" {
		t.Fatal(goal, value, run, err)
	}
	requireText(t, f.log.String(), "issue close failed", `"goal":"g1"`, `"event":"main merge"`, `"exit_code":5`, `"level":"WARN"`)
	if strings.Contains(f.log.String(), "private diagnostic") {
		t.Fatal(f.log.String())
	}
	checkIssueFailureEvents(t, f, run.ID, "close", 5, "private diagnostic")
	for i := 0; i < 5; i++ {
		f.tick()
		f.waitJobs()
	}
	h.mu.Lock()
	count := len(h.closeComments)
	h.mu.Unlock()
	if count != 1 || len(releaseRuns(f)) != 1 {
		t.Fatal("close retried", count, releaseRuns(f))
	}
	// A new engine lifetime does not retry the failed close either.
	f.deps.Hosting = h
	reopenLand(t, f)
	for i := 0; i < 3; i++ {
		f.tick()
		f.waitJobs()
	}
	h.mu.Lock()
	count = len(h.closeComments)
	h.mu.Unlock()
	if count != 1 {
		t.Fatal("close retried after reset", count)
	}
}

func TestE2EMainMergeCommentsOnIssue(t *testing.T) {
	t.Parallel()
	for _, reject := range []bool{false, true} {
		t.Run(fmt.Sprint(reject), func(t *testing.T) {
			t.Parallel()

			f, h := mainIssueFixture(t, false)
			if reject {
				f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return rejectReview(), nil })
			}
			rn := f.e.releaser()
			if err := rn.Release(f.ctx, release.Target{Task: f.task("t1"), Head: f.task("t1").MergedCommit}, func(int64) {}); err != nil {
				t.Fatal(err)
			}
			run := releaseRuns(f)[0]
			calls, text := h.snapshot()
			if reject {
				requireText(t, text, "## Verdict: CHANGES_REQUESTED", "Check behavior", "Task added: g1/fix-1 (fix)")
				if calls != "comment" || releaseValue(t, run).AddedTask != "fix-1" {
					t.Fatal(calls, run)
				}
			} else {
				requireText(t, text, "## Verdict: PASS", "head: "+releaseValue(t, run).MergedCommit)
				if calls != "close,comment" {
					t.Fatal(calls)
				}
			}
			events, err := f.db.Events(f.ctx, run.ID)
			if err != nil {
				t.Fatal(err)
			}
			count := 0
			for _, event := range events {
				if event.Kind == "tool_call" && strings.Contains(event.Payload, `"gh","issue","comment","9"`) {
					count++
				}
			}
			if count != 1 {
				t.Fatal("result not posted once to issue", events)
			}
		})
	}
}

func TestE2EMainMergeCommentFailureStillClosesIssue(t *testing.T) {
	t.Parallel()
	f, h := mainIssueFixture(t, false)
	h.failComment = true
	run := waitRelease(f, 1)
	if value := releaseValue(t, run); run.Status != "succeeded" || value.MergedCommit == "" || value.IssueCloseFailed != 0 {
		t.Fatal(run, value)
	}
	calls, _ := h.snapshot()
	if calls != "close,comment" {
		t.Fatal(calls)
	}
	requireText(t, f.log.String(), "issue comment failed", `"exit_code":6`)
	if strings.Contains(f.log.String(), "private comment diagnostic") {
		t.Fatal(f.log.String())
	}
	checkIssueFailureEvents(t, f, run.ID, "comment", 6, "private comment diagnostic")
	for i := 0; i < 3; i++ {
		f.tick()
		f.waitJobs()
	}
	after, _ := h.snapshot()
	if after != calls {
		t.Fatal("comment retried", calls, after)
	}
}

func checkIssueFailureEvents(t *testing.T, f *fixture, runID int64, operation string, code int, diagnostic string) {
	events, err := f.db.Events(f.ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	argv := fmt.Sprintf(`"argv":["gh","issue","%s","9",`, operation)
	calls, results := 0, 0
	for _, event := range events {
		if strings.Contains(event.Payload, diagnostic) {
			t.Fatal("private issue diagnostic stored in event", event)
		}
		if !strings.Contains(event.Payload, argv) {
			continue
		}
		switch event.Kind {
		case "tool_call":
			calls++
		case "tool_result":
			results++
			requireText(t, event.Payload, fmt.Sprintf(`"exit_code":%d`, code), `"stderr":""`)
		}
	}
	if calls != 1 || results != 1 {
		t.Fatal("issue invocation or result missing", calls, results, events)
	}
}

func TestE2ENoPublicationPolling(t *testing.T) {
	t.Parallel()
	f := newIssueFixture(t, oneTask(), nil, 0)
	f.gitCmd("branch", "goal/g1", "main")
	h := enableRelease(f)
	for i := 0; i < 8; i++ {
		f.tick()
		f.waitJobs()
	}
	calls, _ := h.snapshot()
	if calls != "" || len(releaseRuns(f)) != 0 || f.task("t1").Status == graph.Done {
		t.Fatal("idle Goal made hosting calls", calls, releaseRuns(f))
	}
	if got := f.gitCmd("rev-parse", "goal/g1"); got != f.gitCmd("rev-parse", "main") {
		t.Fatal("fixture branches differ")
	}
}
