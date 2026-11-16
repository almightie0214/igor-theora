package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestReadURLRoles(t *testing.T) {
	t.Parallel()
	t.Run("shared-access", parallelFixtureBubble(checkReadURLSharedAccess))
	t.Run("lane-request", parallelFixtureBubble(checkReadURLLaneRequest))
	t.Run("goal-review-close", parallelFixtureBubble(checkReadURLGoalReviewClose))
	for _, tc := range []struct {
		name, role, stage        string
		done, noTask, blockedDir bool
	}{
		{name: "design-review", role: "reviewer", stage: "design_review"},
		{name: "checker", role: "checker", stage: "check"},
		{name: "retro", role: "retro", stage: "retro"},
		{name: "librarian", role: "librarian", stage: "wiki"},
		{name: "curator", role: "curator", stage: "curate"},
		{name: "designer", role: "designer", stage: "design"},
		{name: "done-grade", role: "reviewer", stage: "grade", done: true},
		{name: "no-task", role: "implementer", stage: "implement", noTask: true},
		{name: "mkdir-failed", role: "implementer", stage: "implement", blockedDir: true},
	} {
		t.Run(tc.name, parallelFixtureBubble(func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			a := f.e.newAttempt(f.task("t1"), nil)
			a.stage = tc.stage
			if tc.done {
				a.task.Status = graph.Done
			}
			if tc.noTask {
				a.task.ID = ""
			}
			dir := WebCacheDir(f.dir, "g1", "t1")
			if tc.blockedDir {
				f.write(filepath.Join(".theora", "web", "g1", "t1"), "not a directory")
			}
			spec := f.e.roleSpec(f.ctx, a, tc.role, f.e.settings())
			if spec.Web != nil {
				t.Fatalf("excluded spec has web access: %+v", spec.Web)
			}
			requireReadURLDeny(t, spec)
			if tc.blockedDir {
				info, err := os.Stat(dir)
				if err != nil || !info.Mode().IsRegular() {
					t.Fatalf("failed mkdir replaced the file: %v %v", info, err)
				}
				requireText(t, f.log.String(), `"level":"WARN"`, `"msg":"web cache unavailable"`)
				return
			}
			if _, err := os.Stat(filepath.Join(f.dir, ".theora", "web")); !os.IsNotExist(err) {
				t.Fatalf("excluded spec created web directories: %v", err)
			}
		}))
	}
}

func requireReadURLDeny(t *testing.T, spec agent.Spec) {
	t.Helper()
	want, err := config.SecretDirs()
	if err != nil {
		t.Fatal(err)
	}
	if spec.OutsideReadOff || !reflect.DeepEqual(spec.ReadDeny, want) {
		t.Fatalf("web binding changed read denial: deny=%v off=%t want=%v", spec.ReadDeny, spec.OutsideReadOff, want)
	}
}

func requireReadURLAccess(t *testing.T, f *fixture, spec agent.Spec, task string) {
	t.Helper()
	want := WebCacheDir(f.dir, "g1", task)
	if spec.Web == nil {
		t.Fatal("missing web access")
	}
	if spec.Web.Cache != want || spec.Web.Flight != &f.e.web {
		t.Fatalf("web binding: cache=%s flight=%p; want %s %p", spec.Web.Cache, spec.Web.Flight, want, &f.e.web)
	}
	if spec.Web.Resolve != nil || spec.Web.Dial != nil {
		t.Error("production access must use default resolver and dialer")
	}
	info, err := os.Stat(want)
	if err != nil || !info.IsDir() {
		t.Fatalf("cache directory missing: %v %v", info, err)
	}
	requireReadURLDeny(t, spec)
}

func checkReadURLSharedAccess(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := laneAttempt(t, f)
	for _, tc := range []struct{ role, stage string }{
		{"implementer", "implement"}, {"reviewer", "review"},
		{"reviewer", "goal_review"}, {"advisor", "advisor"}, {"cause", "cause"},
	} {
		a.stage = tc.stage
		if err := os.RemoveAll(WebCacheDir(f.dir, "g1", "t1")); err != nil {
			t.Fatal(err)
		}
		spec := f.e.roleSpec(f.ctx, a, tc.role, f.e.settings())
		requireReadURLAccess(t, f, spec, "t1")
	}
	a.stage = "implement"
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.LanesGoal, TaskID: store.LanesTask, ParentRun: a.runID, Stage: "implement", Attempt: 1, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	lane := &laneState{index: 1, runID: id, paths: []string{"t1.txt"}}
	if err := os.RemoveAll(WebCacheDir(f.dir, "g1", "t1")); err != nil {
		t.Fatal(err)
	}
	spec := f.e.laneSpec(f.ctx, a, lane, []agent.Lane{{Paths: lane.paths, Brief: "Implement task"}}, f.e.settings())
	if !spec.Lane {
		t.Fatal("lane spec lost lane identity")
	}
	requireReadURLAccess(t, f, spec, "t1")
	// A later attempt and another Task still use this Engine's flight owner.
	a.task.Attempt++
	requireReadURLAccess(t, f, f.e.roleSpec(f.ctx, a, "reviewer", f.e.settings()), "t1")
	a.task.ID = "another-task"
	requireReadURLAccess(t, f, f.e.roleSpec(f.ctx, a, "implementer", f.e.settings()), "another-task")
}

func checkReadURLLaneRequest(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := laneAttempt(t, f)
	seen := make(chan bool, 1)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		seen <- laneRequestIndex(req) == 1 && readURLToolPresent(req)
		return writeSubmit("t1.txt", "lane edit\n"), nil
	})
	out, err := f.e.delegate(f.ctx, a, []agent.Lane{{Paths: []string{"t1.txt"}, Brief: "Implement task"}}, f.e.settings())
	if err != nil || strings.HasPrefix(out, "tool_error:") {
		t.Fatalf("delegate: %s %v", out, err)
	}
	if !awaitSignal(t, f.waitCtx, seen) {
		t.Error("actual lane request lacks read_url")
	}
	if _, err := joinLanes(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	rows := laneRows(t, f, a.runID)
	if len(rows) != 1 || rows[0].Status != "succeeded" {
		t.Fatalf("lane did not finish: %+v", rows)
	}
}

func readURLToolPresent(req codex.Request) bool {
	for _, tool := range req.Tools {
		if tool.Name == "read_url" {
			return true
		}
	}
	return false
}

type readURLPreparationGit struct {
	Git
	entered chan struct{}
	release chan struct{}
}

func (g *readURLPreparationGit) AddWorktree(ctx context.Context, path, branch, base string) error {
	if filepath.Base(path) == "release" {
		close(g.entered)
		select {
		case <-g.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return g.Git.AddWorktree(ctx, path, branch, base)
}

func checkReadURLGoalReviewClose(t *testing.T) {
	f := newFixture(t, twoReviewTasks(), nil)
	git := &readURLPreparationGit{Git: f.git, entered: make(chan struct{}), release: make(chan struct{})}
	f.e.deps.Git = git
	seen := make(chan bool, 1)
	f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		seen <- readURLToolPresent(req)
		return rejectReview(), nil
	})
	f.until(func() bool { return f.e.goalReview != nil })
	awaitSignal(t, f.waitCtx, git.entered)
	for _, id := range []string{"t1", "t2"} {
		if f.task(id).Status != graph.Done {
			t.Fatalf("review started before prerequisite %s finished", id)
		}
	}
	cache := WebCacheDir(f.dir, "g1", "goal-review")
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Fatalf("cache created before roleSpec: %v", err)
	}
	other, err := store.Open(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if _, err := other.CloseGoal(f.ctx, "g1", "close during preparation", "human"); !errors.Is(err, store.ErrGoalHasRunningTask) {
		t.Fatalf("close did not reject open goal-review run: %v", err)
	}
	if task := f.task("goal-review"); task.Status != graph.ReadyStatus {
		t.Fatalf("rejected close changed task: %+v", task)
	}
	close(git.release)
	if !awaitSignal(t, f.waitCtx, seen) {
		t.Error("goal-review request lacks read_url")
	}
	f.waitJobs()
	assertReadURLReviewClosed(t, f, other, cache)
}

func assertReadURLReviewClosed(t *testing.T, f *fixture, other *store.Store, cache string) {
	t.Helper()
	runs := f.runs("goal-review")
	if len(runs) != 1 || runs[0].Status != "succeeded" || !strings.Contains(runs[0].Result, `"verdict":"changes_requested"`) {
		t.Fatalf("review did not finish with findings: %+v; %s", runs, f.log.String())
	}
	if info, err := os.Stat(cache); err != nil || !info.IsDir() {
		t.Fatalf("review did not create cache: %v %v", info, err)
	}
	if task := f.task("goal-review"); task.Status != graph.ReadyStatus {
		t.Fatalf("review unexpectedly completed task: %+v", task)
	}
	if n, err := other.CloseGoal(f.ctx, "g1", "close after review", "human"); err != nil || n != 1 {
		t.Fatalf("close after run completion: count=%d err=%v", n, err)
	}
	if err := RemoveGoalWebCache(f.dir, "g1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Fatalf("close left cache: %v", err)
	}
	f.tick()
	synctest.Wait()
	f.tick()
	if task := f.task("goal-review"); task.Status != graph.Blocked || len(f.runs("goal-review")) != 1 || f.provider.count("goal-review/reviewer") != 1 {
		t.Fatalf("closed goal-review restarted: %+v %+v", task, f.runs("goal-review"))
	}
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Fatalf("tick recreated deleted cache: %v", err)
	}
}
