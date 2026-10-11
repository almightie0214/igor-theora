package engine

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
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
	sent              map[string]string
	issueBranches     map[string]string
	invalid           func(error)
	opened            map[string]bool
}

// Send a fixed commit, not a branch that may advance during the push.
// Only completed successful pushes supply mutation expectations.
type publicationGit struct {
	Git
	mu     sync.Mutex
	h      *publishHosting
	before func()
}

func (g *publicationGit) Push(ctx context.Context, remote, branch string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	head, exists, err := g.Git.BranchHead(ctx, branch)
	if err == nil && !exists {
		err = errors.New("publication branch is absent")
	}
	if err == nil {
		if g.before != nil {
			g.before()
		}
		err = g.Git.PushCommit(ctx, remote, head, branch)
	}
	g.h.mu.Lock()
	if err == nil {
		g.h.sent[branch] = head
	} else {
		delete(g.h.sent, branch)
	}
	g.h.mu.Unlock()
	return err
}

func (h *publishHosting) checkPublication(ctx context.Context, branch string) error {
	h.mu.Lock()
	head := h.sent[branch]
	h.mu.Unlock()
	if head == "" {
		return errors.New("mutation before successful publication push")
	}
	actual := h.f.gitCmd("--git-dir="+h.f.fixtureRemote, "rev-parse", branch)
	ok, err := h.f.git.IsAncestor(ctx, head, actual)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("remote does not contain publication commit %s", head)
	}
	return nil
}

func (h *publishHosting) CreateIssue(ctx context.Context, title, path string) (int, string, []gitops.CommandResult, error) {
	if err := h.checkPublication(ctx, h.issueBranches[title]); err != nil {
		h.invalid(err)
		return 0, "", nil, err
	}
	n, link, rec, err := h.testHosting.CreateIssue(ctx, title, path)
	if h.fail == "issue" && (h.failTitle == "" || h.failTitle == title) {
		err = errors.New("issue fixture failure")
	}
	return n, link, rec, err
}
func (h *publishHosting) OpenPR(ctx context.Context, base, head string) (int, string, bool, bool, []gitops.CommandResult, error) {
	n, link, draft, _, rec, err := h.testHosting.OpenPR(ctx, base, head)
	h.mu.Lock()
	found := h.opened[base+":"+head]
	h.mu.Unlock()
	return n, link, draft, found, rec, err
}

func (h *publishHosting) CreatePR(ctx context.Context, base, head, title, path string) (int, string, []gitops.CommandResult, error) {
	if err := h.checkPublication(ctx, head); err != nil {
		h.invalid(err)
		return 0, "", nil, err
	}
	h.mu.Lock()
	h.base, h.head, h.title = base, head, title
	h.mu.Unlock()
	n, link, rec, err := h.testHosting.CreatePR(ctx, base, head, title, path)
	if h.fail == "pr" {
		err = errors.New("PR fixture failure")
	}
	if err == nil {
		h.mu.Lock()
		h.opened[base+":"+head] = true
		h.mu.Unlock()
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
	h := &publishHosting{testHosting: &testHosting{f: f, draft: true}, head: "goal/" + goal, sent: make(map[string]string), invalid: func(err error) { f.t.Error(err) }}
	// CreateIssue has no branch argument. Bind the fixture's Goal titles to
	// their refs instead of checking whichever Goal happened to push last.
	h.issueBranches = make(map[string]string)
	h.opened = make(map[string]bool)
	goals, err := f.db.Goals(f.ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, item := range goals {
		if _, exists := h.issueBranches[item.Title]; exists {
			f.t.Fatal("publication fixture requires distinct Goal titles")
		}
		h.issueBranches[item.Title] = "goal/" + item.ID
	}
	f.e.deps.Git = &publicationGit{Git: f.e.deps.Git, h: h}
	f.e.deps.Hosting = h
	return h
}

// Model an existing attempt admitted before issue-based scheduling.
func seedIssueAttempt(f *fixture) {
	if err := f.e.Reset(f.ctx); err != nil {
		f.t.Fatal(err)
	}
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	if err := f.e.start(f.ctx, ref(f.task("t1"))); err != nil {
		f.t.Fatal(err)
	}
}

func advancePublicationHead(f *fixture) string {
	f.gitCmd("checkout", "goal/g1")
	f.write("later.txt", "Task advanced locally\n")
	f.gitCmd("add", "later.txt")
	f.gitCmd("commit", "-m", "Later Task")
	head := f.gitCmd("rev-parse", "goal/g1")
	f.gitCmd("checkout", "main")
	return head
}

func TestPublicationPushKeepsSentHead(t *testing.T) {
	t.Parallel()
	for _, advanceRemote := range []bool{false, true} {
		t.Run(fmt.Sprint(advanceRemote), func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			f.gitCmd("branch", "goal/g1", f.base)
			h := newPublishHosting(f, "g1")
			g := f.e.deps.Git.(*publicationGit)
			var next string
			g.before = func() { next = advancePublicationHead(f) }
			if err := g.Push(f.ctx, "fixture", "goal/g1"); err != nil {
				t.Fatal(err)
			}
			if next == f.base || h.sent["goal/g1"] != f.base {
				t.Fatal("push did not retain its input head")
			}
			if got := f.gitCmd("--git-dir="+f.fixtureRemote, "rev-parse", "goal/g1"); got != f.base {
				t.Fatalf("push sent moving head %s", got)
			}
			if advanceRemote {
				// A later push must not become the expected publication input.
				if err := f.git.PushCommit(f.ctx, "fixture", next, "goal/g1"); err != nil {
					t.Fatal(err)
				}
			}
			f.write("card.md", "Publication card")
			path := filepath.Join(f.dir, "card.md")
			if n, _, _, err := h.CreateIssue(f.ctx, "Fixture", path); err != nil || n != 9 {
				t.Fatalf("issue after valid push: %d %v", n, err)
			}
			if n, _, _, err := h.CreatePR(f.ctx, "main", "goal/g1", "Goal", path); err != nil || n != 7 {
				t.Fatalf("PR after valid push: %d %v", n, err)
			}
			if h.sent["goal/g1"] != f.base {
				t.Fatal("mutation replaced the expected head")
			}
		})
	}
}

func TestPublicationRejectsPushOrderViolations(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"missing", "failed", "early", "remote-loss"} {
		for _, mutation := range []string{"issue", "pr"} {
			t.Run(mode+"/"+mutation, func(t *testing.T) {
				f := newFixture(t, oneTask(), nil)
				f.gitCmd("branch", "goal/g1", f.base)
				// Even an already matching remote must not substitute for a push.
				if err := f.git.PushCommit(f.ctx, "fixture", f.base, "goal/g1"); err != nil {
					t.Fatal(err)
				}
				h := newPublishHosting(f, "g1")
				g := f.e.deps.Git.(*publicationGit)
				f.write("card.md", "Publication card")
				var invalid []error
				h.invalid = func(err error) { invalid = append(invalid, err) }
				attempt := func() {
					n, err := publicationMutation(f, h, mutation)
					if n != 0 || err == nil {
						t.Fatalf("%s allowed %s mutation: %d %v", mode, mutation, n, err)
					}
				}
				arrangePublicationViolation(t, f, g, mode, attempt)
				if mode != "early" {
					attempt()
				}
				calls, _ := h.snapshot()
				if len(invalid) != 1 || calls != "" {
					t.Fatalf("invalid mutation was not rejected before hosting: errors=%v calls=%s", invalid, calls)
				}
			})
		}
	}
}

func publicationMutation(f *fixture, h *publishHosting, mutation string) (int, error) {
	path := filepath.Join(f.dir, "card.md")
	if mutation == "issue" {
		n, _, _, err := h.CreateIssue(f.ctx, "Fixture", path)
		return n, err
	}
	n, _, _, err := h.CreatePR(f.ctx, "main", "goal/g1", "Goal", path)
	return n, err
}

func arrangePublicationViolation(t *testing.T, f *fixture, g *publicationGit, mode string, attempt func()) {
	switch mode {
	case "missing":
		// Another Goal's successful push cannot authorize this mutation.
		f.gitCmd("branch", "goal/other", f.base)
		if err := g.Push(f.ctx, "fixture", "goal/other"); err != nil {
			t.Fatal(err)
		}
		return
	case "failed":
		if err := g.Push(f.ctx, "fixture", "goal/g1"); err != nil {
			t.Fatal(err)
		}
		if err := g.Push(f.ctx, "absent-remote", "goal/g1"); err == nil {
			t.Fatal("push unexpectedly succeeded")
		}
	case "early":
		g.before = attempt
		if err := g.Push(f.ctx, "fixture", "goal/g1"); err != nil {
			t.Fatal(err)
		}
	case "remote-loss":
		advancePublicationHead(f)
		if err := g.Push(f.ctx, "fixture", "goal/g1"); err != nil {
			t.Fatal(err)
		}
		f.gitCmd("--git-dir="+f.fixtureRemote, "update-ref", "refs/heads/goal/g1", f.base)
	default:
		t.Fatal("unknown violation")
	}
}

func TestE2EPublishOpensIssueAndDraftPR(t *testing.T) {
	t.Parallel()
	f := newIssueFixture(t, oneTask(), nil, 0)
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
	seedIssueAttempt(f)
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
			f := newIssueFixture(t, oneTask(), nil, 0)
			h := newPublishHosting(f, "g1")
			h.fail = which
			g := &pushGit{Git: f.e.deps.Git, engine: f.e}
			if which == "push" {
				g.pushErr = errors.New("push fixture failure")
				f.e.deps.Git = g
			}
			seedIssueAttempt(f)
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
