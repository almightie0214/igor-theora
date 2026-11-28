package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestWebCache(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"merged tasks", checkWebCacheMerged},
		{"retry preserves cache", checkWebCacheRetry},
		{"goal review pass", func(t *testing.T) { checkWebCacheReview(t, true) }},
		{"goal review changes", func(t *testing.T) { checkWebCacheReview(t, false) }},
		{"reset", checkWebCacheReset},
		{"reset absent", checkWebCacheResetAbsent},
		{"remove goal", checkWebCacheRemoveGoal},
	} {
		t.Run(tc.name, parallelFixtureBubble(tc.check))
	}
}

func checkWebCacheMerged(t *testing.T) {
	f := newFixture(t, twoReviewTasks(), nil)
	first := seedWebCache(t, f, "G-1", "T-1")
	second := seedWebCache(t, f, "G-1", "T-2")
	release := make(chan struct{})
	f.provider.set("T-2/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		select {
		case <-release:
			return writeSubmit("t2.txt", "implemented\n"), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	f.until(func() bool { return f.task("T-1").Status == graph.Done })
	requireWebCacheAbsent(t, first)
	requireWebCacheFile(t, second)
	close(release)
	f.done()
	requireWebCacheAbsent(t, second)
	requireWebCacheAbsent(t, filepath.Dir(second))
}

func checkWebCacheRetry(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	dir := seedWebCache(t, f, "G-1", "T-1")
	entered, release := make(chan struct{}), make(chan struct{})
	f.provider.set("T-1/implementer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(laneTerminal("submit")), nil
		}
		close(entered)
		select {
		case <-release:
			return writeSubmit("t1.txt", "retry implementation\n"), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	f.until(func() bool { task := f.task("T-1"); return task.Attempt == 2 && task.Status == graph.Running })
	awaitSignal(t, f.waitCtx, entered)
	runs := runsAt(f.runs("T-1"), "capture")
	if len(runs) != 1 || runs[0].Failure != graph.EmptyCandidate {
		t.Fatal("first attempt did not fail at capture", runs)
	}
	requireWebCacheFile(t, dir)
	close(release)
	f.done()
}

func checkWebCacheReview(t *testing.T, pass bool) {
	f := newFixture(t, twoReviewTasks(), nil)
	dir := seedWebCache(t, f, "G-1", "T-3")
	if pass {
		f.done()
		if task := f.task("T-3"); task.Attempt != 0 || task.Status != graph.Done {
			t.Fatal("Goal review PASS did not complete directly", task)
		}
		requireWebCacheAbsent(t, dir)
		return
	}
	setGoalFindings(f)
	f.provider.set("T-3/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.until(func() bool { return f.task("T-3").Attempt == 1 })
	runs := runsAt(f.runs("T-3"), "goal_review")
	if len(runs) != 1 || runs[0].Status != "succeeded" || !strings.Contains(runs[0].Result, `"verdict":"changes_requested"`) {
		t.Fatal("Goal review did not request changes", runs)
	}
	requireWebCacheFile(t, dir)
}

func checkWebCacheReset(t *testing.T) {
	tasks := []graph.Task{{ID: "T-1", Touches: []string{"done.txt"}}, {ID: "T-2", Touches: []string{"ready.txt"}}, {ID: "T-3", Touches: []string{"paused.txt"}}, {ID: "T-4", Touches: []string{"closed.txt"}}}
	f := newFixture(t, tasks, nil)
	for _, id := range []string{"T-1", "T-2", "T-3"} {
		f.transition(id, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	}
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	f.transition("T-1", graph.Event{Kind: graph.AttemptMerged, Commit: f.base})
	f.transition("T-3", graph.Event{Kind: graph.AttemptStarted})
	f.transition("T-3", graph.Event{Kind: graph.UserStopped})
	f.transition("T-4", graph.Event{Kind: graph.Close, Reason: "not needed"})
	for _, id := range []string{"T-1", "T-2", "T-3", "T-4", "missing"} {
		seedWebCache(t, f, "G-1", id)
	}
	missingGoal := seedWebCache(t, f, "missing-goal", "missing")
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"T-1", "T-4", "missing"} {
		requireWebCacheAbsent(t, WebCacheDir(f.dir, "G-1", id))
	}
	requireWebCacheAbsent(t, filepath.Dir(missingGoal))
	for _, id := range []string{"T-2", "T-3"} {
		requireWebCacheFile(t, WebCacheDir(f.dir, "G-1", id))
	}
	// Reset is initialization, not a recurring cache walk.
	late := seedWebCache(t, f, "missing-goal", "later")
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	requireWebCacheFile(t, late)
}

func checkWebCacheResetAbsent(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	requireWebCacheAbsent(t, WebCacheDir(f.dir, "", ""))
}

func checkWebCacheRemoveGoal(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	dir := seedWebCache(t, f, "G-1", "T-1")
	other := seedWebCache(t, f, "other", "T-1")
	if err := RemoveGoalWebCache(f.dir, "G-1"); err != nil {
		t.Fatal(err)
	}
	requireWebCacheAbsent(t, filepath.Dir(dir))
	requireWebCacheFile(t, other)
	if err := RemoveGoalWebCache(f.dir, "G-1"); err != nil {
		t.Fatal("absent cache removal", err)
	}
}

func seedWebCache(t *testing.T, f *fixture, goal, task string) string {
	t.Helper()
	dir := WebCacheDir(f.dir, goal, task)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "page.json"), []byte("cached text"), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func requireWebCacheAbsent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("cache should be absent: %s: %v", path, err)
	}
}

func requireWebCacheFile(t *testing.T, dir string) {
	t.Helper()
	if data, err := os.ReadFile(filepath.Join(dir, "page.json")); err != nil || string(data) != "cached text" {
		t.Fatalf("cache should be preserved: %s: %q %v", dir, data, err)
	}
}
