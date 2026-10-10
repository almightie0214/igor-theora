package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

type publishHosting struct {
	*testHosting
	fail              string
	failTitle         string
	state             string
	base, head, title string
}

func (h *publishHosting) CreateIssue(ctx context.Context, title, path string) (int, string, []gitops.CommandResult, error) {
	// The remote must already contain this Goal before any GitHub mutation.
	if got := h.f.gitCmd("--git-dir="+h.f.fixtureRemote, "rev-parse", h.head); got != h.f.gitCmd("rev-parse", h.head) {
		h.f.t.Error("issue created before push")
	}
	n, link, rec, err := h.testHosting.CreateIssue(ctx, title, path)
	if h.fail == "issue" && (h.failTitle == "" || h.failTitle == title) {
		err = errors.New("issue fixture failure")
	}
	return n, link, rec, err
}
func (h *publishHosting) CreatePR(ctx context.Context, base, head, title, path string) (int, string, []gitops.CommandResult, error) {
	h.mu.Lock()
	h.base, h.head, h.title = base, head, title
	h.mu.Unlock()
	n, link, rec, err := h.testHosting.CreatePR(ctx, base, head, title, path)
	if h.fail == "pr" {
		err = errors.New("PR fixture failure")
	}
	return n, link, rec, err
}
func (h *publishHosting) CommentPR(ctx context.Context, n int, path string) ([]gitops.CommandResult, error) {
	if n != 7 {
		h.f.t.Errorf("comment went to PR %d", n)
	}
	rec, err := h.testHosting.CommentPR(ctx, n, path)
	if h.fail == "comment" {
		err = errors.New("comment fixture failure")
	}
	return rec, err
}
func (h *publishHosting) PRState(ctx context.Context, n int) (string, []gitops.CommandResult, error) {
	if got := h.f.gitCmd("--git-dir="+h.f.fixtureRemote, "rev-parse", "main"); got != h.f.gitCmd("rev-parse", h.head) {
		h.f.t.Error("PR state checked before ff push")
	}
	state, rec, err := h.testHosting.PRState(ctx, n)
	if h.state != "" {
		state = h.state
	}
	if h.fail == "state" {
		err = errors.New("state fixture failure")
	}
	return state, rec, err
}
func newPublishHosting(f *fixture, goal string) *publishHosting {
	h := &publishHosting{testHosting: &testHosting{f: f, draft: true}, head: "goal/" + goal}
	f.e.deps.Hosting = h
	return h
}

func TestE2EPublishOpensIssueAndDraftPR(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	if _, err := f.db.UpdateGoal(f.ctx, []byte(`{"id":"g1","title":"Published Goal","summary":"Card summary","spec":"Card spec","design":"Design body","tasks":[{"id":"t1","title":"Task one","spec":"Implement t1","touches":["t1.txt"]}]}`), "human"); err != nil {
		t.Fatal(err)
	}
	entered, allow := make(chan struct{}), make(chan struct{})
	f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			close(entered)
			select {
			case <-allow:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
		}
		return writeSubmit("t1.txt", "implemented\n"), nil
	})
	h := newPublishHosting(f, "g1")
	f.tick()
	awaitSignal(t, entered)
	f.until(func() bool { goal, err := f.db.Goal(f.ctx, "g1"); return err == nil && goal.PR == 7 })
	calls, bodies := h.snapshot()
	requireText(t, calls, "issue", "create")
	requireText(t, bodies, "This is a backup copy;", "Card summary", "Card spec", "t1: Task one", "Design body", "Closes #9")
	h.mu.Lock()
	if h.base != "main" || h.head != "goal/g1" || h.title != "Published Goal" {
		t.Errorf("PR inputs: %s %s %s", h.base, h.head, h.title)
	}
	h.mu.Unlock()
	if f.task("t1").Status != graph.Running {
		t.Error("publication waited for Task completion")
	}
	close(allow)
	f.done()
	run := waitRelease(f, 1)
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil || goal.Issue != 9 || goal.PR != 7 || goal.LandedCommit == "" || releaseValue(t, run).PR != 7 {
		t.Fatalf("goal=%+v err=%v run=%s", goal, err, run.Result)
	}
	calls, _ = h.snapshot()
	if strings.Count(calls, "issue") != 1 || strings.Count(calls, "create") != 1 {
		t.Fatalf("repeated publication %s", calls)
	}
	requireText(t, calls, "ready", "state")
}

func TestE2EPublishSkipsReservedGoals(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	id := "theora-lessons-9-1"
	if err := f.db.AddGoal(f.ctx, graph.Goal{ID: id, Title: "Reserved", Spec: "spec"}, []graph.Task{{GoalID: id, ID: "held", Title: "held", Spec: "held", Status: graph.Pending}}, nil); err != nil {
		t.Fatal(err)
	}
	f.gitCmd("branch", "goal/"+id, "main")
	// Keep scheduling out of this fixture; publication still runs in its worker.
	f.e.startAfter = f.clock.Now().Add(f.deps.Limits.MaxRunDuration)
	h := newPublishHosting(f, id)
	f.until(func() bool { goal, err := f.db.Goal(f.ctx, id); return err == nil && goal.PR == 7 })
	f.waitJobs()
	calls, bodies := h.snapshot()
	goal, err := f.db.Goal(f.ctx, id)
	if err != nil || goal.Issue != 0 || strings.Contains(calls, "issue") || strings.Contains(bodies, "Closes #0") {
		t.Fatalf("reserved Goal published issue: %+v %s %s %v", goal, calls, bodies, err)
	}
}

func TestE2EPublishFailureDoesNotBlockTasks(t *testing.T) {
	t.Parallel()
	for _, which := range []string{"push", "issue", "pr"} {
		t.Run(which, func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			h := newPublishHosting(f, "g1")
			h.fail = which
			g := &pushGit{Git: f.git, engine: f.e}
			if which == "push" {
				g.pushErr = errors.New("push fixture failure")
				f.e.deps.Git = g
			}
			f.done()
			f.until(func() bool { return strings.Contains(f.log.String(), "Goal publication failed") })
			f.waitJobs()
			goal, err := f.db.Goal(f.ctx, "g1")
			if err != nil || f.task("t1").Status != graph.Done || goal.PR != 0 {
				t.Fatalf("Task blocked: %+v %+v %v", f.task("t1"), goal, err)
			}
			if which == "pr" && goal.Issue != 9 {
				t.Fatal("issue number lost after PR failure")
			}
			if !strings.Contains(f.log.String(), `"level":"WARN"`) {
				t.Fatal(f.log.String())
			}
			// Change the fake only after the worker has returned.
			f.e.mu.Lock()
			if err := f.e.collectRelease(); err != nil {
				t.Fatal(err)
			}
			f.e.mu.Unlock()
			h.fail = ""
			g.mu.Lock()
			g.pushErr = nil
			g.mu.Unlock()
			waitRelease(f, 1)
			calls, _ := h.snapshot()
			if which == "pr" && strings.Count(calls, "issue") != 1 {
				t.Fatalf("recreated issue: %s", calls)
			}
		})
	}
}

func TestE2ETaskReviewCommentedOnGoalPR(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		return passReview(), nil
	})
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "implemented\n"), nil
		}
		return response(toolCall("submit", map[string]any{"summary": "Correct behavior", "tests_run": []string{"fixture gate"}, "dispositions": []agent.Disposition{{Finding: 1, Action: "fixed", Reason: "Tested correction"}}})), nil
	})
	prepareRelease(f) // reviews predate publication, so they must be collected later.
	h := newPublishHosting(f, "g1")
	h.fail = "comment"
	f.until(func() bool { return strings.Contains(f.log.String(), "Task review comment failed") })
	f.waitJobs()
	f.e.mu.Lock()
	if err := f.e.collectRelease(); err != nil {
		t.Fatal(err)
	}
	f.e.mu.Unlock()
	h.fail = ""
	// The Goal can already be landed; pending review comments still wake the worker.
	f.until(func() bool {
		_, b := h.snapshot()
		return strings.Contains(b, "Verdict: pass") && strings.Contains(b, "round 2")
	})
	f.waitJobs()
	_, bodies := h.snapshot()
	requireText(t, bodies, "Task review: g1/t1", "Verdict: changes_requested", "Check behavior", "Needs evidence", "Verdict: pass")
	before, _ := h.snapshot()
	f.e.mu.Lock()
	if err := f.e.collectRelease(); err != nil {
		t.Fatal(err)
	}
	f.e.mu.Unlock()
	f.tick()
	f.waitJobs()
	after, _ := h.snapshot()
	if before != after {
		t.Fatalf("successful review comments repeated: %s -> %s", before, after)
	}
}

func TestE2ELandedPRStateWarning(t *testing.T) {
	t.Parallel()
	for _, which := range []string{"OPEN", "failure"} {
		t.Run(which, func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			prepareRelease(f)
			h := newPublishHosting(f, "g1")
			if which == "failure" {
				h.fail = "state"
			} else {
				h.state = which
			}
			run := waitRelease(f, 1)
			goal, err := f.db.Goal(f.ctx, "g1")
			if err != nil || goal.LandedCommit == "" || run.Status != "succeeded" {
				t.Fatalf("state warning blocked landing: %+v %+v %v", goal, run, err)
			}
			requireText(t, f.log.String(), "landed PR is not marked merged", `"level":"WARN"`)
		})
	}
}
