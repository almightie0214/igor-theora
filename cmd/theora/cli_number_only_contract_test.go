package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestCLINumberOnly(t *testing.T) {
	testHome(t)
	t.Run("RejectsReservedPrefixes", checkCLINumberRejectsReservedPrefixes)
	t.Run("StartStopNormalization", checkCLINumberStartStopNormalization)
	t.Run("RejectsEnglishSlugs", checkCLINumberRejectsSlugs)
	t.Run("BlocksDuplicateGoalRevert", checkCLINumberDuplicateRevert)
	t.Run("ConcurrentGoalRevert", checkCLINumberConcurrentRevert)
	t.Run("RejectsEmptyTasksGoalAdd", checkCLINumberRejectsEmptyTasksGoalAdd)
}

func checkCLINumberRejectsReservedPrefixes(t *testing.T) {
	home := projectHome(t)
	dir, _ := projectStore(t)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Name: "sample", Path: dir, Prefix: "SM"}})
	for _, prefix := range []string{"G", "T", "g", "t"} {
		code, out, stderr := invoke(t, dir, "project", "prefix", "sample", prefix)
		if code != 2 || out != "" || stderr == "" {
			t.Fatalf("project prefix %q: code=%d out=%q stderr=%q, want exit 2", prefix, code, out, stderr)
		}
	}
}

func checkCLINumberStartStopNormalization(t *testing.T) {
	home := projectHome(t)
	dir, s := executionTestProject(t)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Name: "alpha", Path: dir, Prefix: "AB"}})
	seedTask(t, s)
	wake := readyConsoleExecution(t, dir)

	cases := []struct {
		args      []string
		wantScope string
		selected  []string
	}{
		{[]string{"start", "T-1"}, "task G-1/T-1", []string{"G-1/T-1"}},
		{[]string{"stop", "T-1"}, "task G-1/T-1", nil},
		{[]string{"start", "AB-1"}, "goal G-1", []string{"G-1/T-1"}},
		{[]string{"stop", "AB-1"}, "goal G-1", nil},
		{[]string{"start", "AB-1/T-1"}, "task G-1/T-1", []string{"G-1/T-1"}},
		{[]string{"stop", "AB-1/T-1"}, "task G-1/T-1", nil},
	}
	for _, tc := range cases {
		code, out, stderr := invoke(t, dir, tc.args...)
		if code != 0 || stderr != "" || !strings.Contains(out, tc.wantScope) {
			t.Fatalf("CLI %v: code=%d out=%q stderr=%q, want scope %q", tc.args, code, out, stderr, tc.wantScope)
		}
		selectedConsoleExecution(t, s, tc.selected...)
		awaitSignal(t, wake)
	}
}

func checkCLINumberRejectsSlugs(t *testing.T) {
	home := projectHome(t)
	dir, s := executionTestProject(t)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Name: "alpha", Path: dir, Prefix: "AB"}})
	seedTask(t, s)

	commands := [][]string{
		{"start", "sample-goal"},
		{"stop", "sample-goal"},
		{"status", "sample-goal"},
		{"goal", "show", "sample-goal"},
		{"goal", "close", "sample-goal", "reason"},
		{"goal", "stop", "sample-goal"},
		{"goal", "start", "sample-goal"},
		{"task", "tell", "sample-goal/sample-task", "hello"},
		{"task", "reopen", "sample-goal/sample-task"},
		{"log", "sample-goal/sample-task"},
	}
	for _, args := range commands {
		code, out, stderr := invoke(t, dir, args...)
		if code != 2 || out != "" || stderr == "" {
			t.Fatalf("CLI %v with slug: code=%d out=%q stderr=%q, want exit 2", args, code, out, stderr)
		}
	}
}

func checkCLINumberDuplicateRevert(t *testing.T) {
	home := projectHome(t)
	dir, s := projectStore(t)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Name: "rev", Path: dir, Prefix: "RV"}})
	ctx := context.Background()
	goal, tasks, err := s.RegisterGoal(ctx, graph.Goal{Title: "Original", Spec: "spec"}, []graph.Task{
		{Title: "Work", Spec: "work", Touches: []string{"core/a.go"}, Status: graph.ReadyStatus},
	}, nil)
	designOK(t, err)
	baseHash, mergeHash := revertHash(1), revertHash(2)
	ref := graph.TaskRef{GoalID: goal.ID, ID: tasks[0].ID}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: mergeHash})
	runID := seedRun(t, s, "merge", 1)
	designOK(t, s.FinishRun(ctx, runID, "succeeded", "", fmt.Sprintf(`{"expected_old":%q,"new":%q}`, baseHash, mergeHash), compareAt(5)))

	repo := &revertRequestRepo{
		from:  map[string]string{mergeHash: baseHash},
		files: map[string][]string{mergeHash: {"core/a.go"}},
		rank:  map[string]int{baseHash: 1, mergeHash: 2},
	}
	actions := goalRevertActions{
		open:  func(context.Context, string) (revertRepository, error) { return repo, nil },
		start: func(string) error { return nil },
	}
	var out bytes.Buffer
	code, err := goalRevert(ctx, s, dir, "RV-1", &out, actions)
	if code != 0 || err != nil || strings.TrimSpace(out.String()) != "RV-2" {
		t.Fatalf("first goalRevert: code=%d err=%v out=%q", code, err, out.String())
	}
	reverted, found, err := s.RevertGoal(ctx, goal.ID)
	designOK(t, err)
	if !found || reverted != "G-2" {
		t.Fatalf("RevertGoal(%s) = (%q, %t), want (G-2, true)", goal.ID, reverted, found)
	}

	out.Reset()
	code, err = goalRevert(ctx, s, dir, "RV-1", &out, actions)
	var exists *goalExistsError
	if code != 2 || !errors.As(err, &exists) || exists.id != "G-2" {
		t.Fatalf("duplicate goalRevert: code=%d err=%v (exists=%+v), want exit 2 + goalExistsError(G-2)", code, err, exists)
	}
}

func checkCLINumberConcurrentRevert(t *testing.T) {
	home := projectHome(t)
	dir, s1 := projectStore(t)
	s2, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer s2.Close()
	writeConsoleSourceRegistry(t, home, []projectEntry{{Name: "rev", Path: dir, Prefix: "RV"}})
	ctx := context.Background()
	goal, tasks, err := s1.RegisterGoal(ctx, graph.Goal{Title: "Original", Spec: "spec"}, []graph.Task{
		{Title: "Work", Spec: "work", Touches: []string{"core/a.go"}, Status: graph.ReadyStatus},
	}, nil)
	designOK(t, err)
	baseHash, mergeHash := revertHash(1), revertHash(2)
	ref := graph.TaskRef{GoalID: goal.ID, ID: tasks[0].ID}
	transitionTask(t, s1, ref, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s1, ref, graph.Event{Kind: graph.AttemptMerged, Commit: mergeHash})
	runID := seedRun(t, s1, "merge", 1)
	designOK(t, s1.FinishRun(ctx, runID, "succeeded", "", fmt.Sprintf(`{"expected_old":%q,"new":%q}`, baseHash, mergeHash), compareAt(5)))

	repo := &revertRequestRepo{
		from:  map[string]string{mergeHash: baseHash},
		files: map[string][]string{mergeHash: {"core/a.go"}},
		rank:  map[string]int{baseHash: 1, mergeHash: 2},
	}
	var ready, done sync.WaitGroup
	ready.Add(2)
	release := make(chan struct{})
	actions := goalRevertActions{
		open: func(context.Context, string) (revertRepository, error) {
			ready.Done()
			<-release
			return repo, nil
		},
		start: func(string) error { return nil },
	}
	type result struct {
		code int
		out  string
		err  error
	}
	results := make([]result, 2)
	for i, conn := range []*store.Store{s1, s2} {
		done.Add(1)
		go func(idx int, st *store.Store) {
			defer done.Done()
			var buf bytes.Buffer
			code, runErr := goalRevert(ctx, st, dir, "RV-1", &buf, actions)
			results[idx] = result{code: code, out: strings.TrimSpace(buf.String()), err: runErr}
		}(i, conn)
	}
	ready.Wait()
	close(release)
	done.Wait()

	succeeded, duplicated := 0, 0
	for _, res := range results {
		if res.code == 0 && res.err == nil && res.out == "RV-2" {
			succeeded++
			continue
		}
		var exists *goalExistsError
		if res.code == 2 && errors.As(res.err, &exists) && exists.id == "G-2" && res.out == "" {
			duplicated++
			continue
		}
		t.Fatalf("unexpected concurrent goalRevert result: %+v", res)
	}
	if succeeded != 1 || duplicated != 1 {
		t.Fatalf("concurrent goalRevert counts: succeeded=%d duplicated=%d results=%+v", succeeded, duplicated, results)
	}
	goals, err := s1.Goals(ctx)
	designOK(t, err)
	if len(goals) != 2 {
		t.Fatalf("expected 2 goals after concurrent revert, got %+v", goals)
	}
}

func checkCLINumberRejectsEmptyTasksGoalAdd(t *testing.T) {
	dir, s := executionTestProject(t)
	h := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	for i, body := range []string{
		`{"title":"새 목표","spec":"구현할 결과","tasks":[]}`,
		`{"title":"새 목표","spec":"구현할 결과"}`,
	} {
		cardPath := filepath.Join(t.TempDir(), fmt.Sprintf("empty-%d.json", i))
		designOK(t, os.WriteFile(cardPath, []byte(body), 0600))
		code, out, stderr := invoke(t, dir, "goal", "add", cardPath)
		if code != 2 || out != "" || !strings.Contains(stderr, "tasks_required") {
			t.Fatalf("CLI goal add empty[%d]: code=%d out=%q stderr=%q", i, code, out, stderr)
		}
		resp := consolePost(h, "/goal/add", body)
		if resp.Code != 400 || !strings.Contains(resp.Body.String(), "tasks_required") {
			t.Fatalf("HTTP /goal/add empty[%d]: code=%d body=%q", i, resp.Code, resp.Body.String())
		}
		goals, err := s.Goals(context.Background())
		designOK(t, err)
		if len(goals) != 0 {
			t.Fatalf("empty-tasks goal add persisted goals: %+v", goals)
		}
	}
}
