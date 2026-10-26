package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestCuratorDigest(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"CuratorCorrectsRejectedDigest", caseCuratorCorrectsRejectedDigest},
		{"CuratorPublicationFailureKeepsDigest", caseCuratorPublicationFailureKeepsDigest},
		{"CuratorWaitsForRebuild", caseCuratorWaitsForRebuild},
		{"CuratorStartsAfterRestart", caseCuratorStartsAfterRestart},
		{"CuratorSkipsFailedBatch", caseCuratorSkipsFailedBatch},
		{"SharedPairsCopy", caseSharedPairsCopy},
		{"SharedPairsMerge", caseSharedPairsMerge},
		{"SharedPairsStartRace", caseSharedPairsStartRace},
		{"SharedPairsFailures", caseSharedPairsFailures},
	})
}

func newSharedPairs(t *testing.T, dir, key string) *fixture {
	f := newFixture(t, oneTask(), nil)
	f.deps.SharedLessonsDir, f.deps.ProjectKey = dir, key
	f.e = New(f.deps)
	return f
}

func seedSharedPairs(f *fixture) {
	f.write(".theora/lessons/one.pairs.md", "## L9.0\n- task: g1/t1 attempt 1\n- why: first  cause\n\n\n## L5.0\n- task: g1/t1 attempt 1\n- fix: exact body\n\n")
	f.write(".theora/lessons/two.pairs.md", "## L2.0\n- task: g1/t1 attempt 1\n- file: t1.txt:2\n\n")
	f.write(".theora/lessons/log", "L2.0\nL9.0\nL5.0\n")
	f.write(".theora/lessons/reviewer/pairs.md", "## R7.0\n- task: g1/t1\n- summary: missed  boundary\n\n")
	f.write(".theora/lessons/reviewer/log", "R7.0\n")
}

func sharedPairFile(t *testing.T, dir, name string) string {
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func resetSharedPairs(t *testing.T, f *fixture) {
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
}

func caseSharedPairsCopy(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "lessons")
	f := newSharedPairs(t, dir, "project:a")
	seedSharedPairs(f)
	resetSharedPairs(t, f)
	want := "## project:a/L2.0\n- task: g1/t1 attempt 1\n- file: t1.txt:2\n\n## project:a/L9.0\n- task: g1/t1 attempt 1\n- why: first  cause\n\n\n## project:a/L5.0\n- task: g1/t1 attempt 1\n- fix: exact body\n\n"
	if got := sharedPairFile(t, dir, "pairs.md"); got != want {
		t.Fatalf("shared body changed: %q; want %q", got, want)
	}
	wantReview := "## project:a/R7.0\n- task: g1/t1\n- summary: missed  boundary\n\n"
	for range 2 {
		f.e = New(f.deps)
		resetSharedPairs(t, f)
		if got := sharedPairFile(t, dir, "log"); got != "project:a/L2.0\nproject:a/L9.0\nproject:a/L5.0\n" {
			t.Fatalf("shared log order or duplicates: %q", got)
		}
		if got := sharedPairFile(t, dir, "reviewer/log"); got != "project:a/R7.0\n" {
			t.Fatalf("reviewer log: %q", got)
		}
		if sharedPairFile(t, dir, "pairs.md") != want || sharedPairFile(t, dir, "reviewer/pairs.md") != wantReview {
			t.Fatal("reset changed shared bodies")
		}
	}
	t.Run("SharedPairsDisabled", caseSharedPairsDisabled)
}

func caseSharedPairsMerge(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "lessons")
	for _, key := range []string{"project:a", "project:b"} {
		f := newSharedPairs(t, dir, key)
		f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
		f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
		for _, stage := range []string{"prepare", "implement", "capture", "gate"} {
			writeMissedRun(f, "t1", 1, stage, "succeeded", "", `{}`)
		}
		run := writeMissedRun(f, "t1", 1, "review", "failed", graph.ReviewRejected, `{"verdict":"changes_requested","findings":[{"file":"t1.txt","line":1,"summary":"Missing behavior","rule":"DESIGN §12.7"}]}`)
		if run != 5 {
			t.Fatalf("fixture review id: %d", run)
		}
		writeMissedRun(f, "t1", 1, "implement", "succeeded", "", `{"dispositions":[{"finding":1,"action":"fixed","cause":"Wrong assumption at source","reason":"Corrected source"}]}`)
		candidate := f.commit(map[string]string{"t1.txt": "fixed\n"})
		a := &attemptState{task: f.task("t1"), base: f.base, candidate: candidate}
		if err := f.e.stage(f.ctx, a, "merge", func() error { return f.e.merge(f.ctx, a) }); err != nil || a.merged != candidate {
			t.Fatalf("merge failed: %v merged=%q", err, a.merged)
		}
		if got := lessonFile(t, f, "log"); got != "L5.0\n" {
			t.Fatalf("project merge did not record pair: %q", got)
		}
		if !strings.Contains(sharedPairFile(t, dir, "log"), key+"/L5.0\n") {
			t.Fatal("same merge did not share the pair")
		}
	}
	if got := sharedPairFile(t, dir, "log"); got != "project:a/L5.0\nproject:b/L5.0\n" {
		t.Fatalf("project keys collided: %q", got)
	}
	t.Run("SharedPairsReview", caseSharedPairsReview)
}

func caseSharedPairsStartRace(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "lessons")
	a, b := newSharedPairs(t, dir, "project:a"), newSharedPairs(t, dir, "project:b")
	seedSharedPairs(a)
	seedSharedPairs(b)
	release, err := codex.LockFile(a.ctx, filepath.Join(dir, "sync.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if release != nil {
			if err := release(); err != nil {
				t.Error(err)
			}
		}
	}()
	arrived := make(chan struct{})
	b.e.lockLessons = func(ctx context.Context, path string) (func() error, error) {
		close(arrived)
		return codex.LockFile(ctx, path)
	}
	done := make(chan error, 1)
	go func() { done <- b.e.Reset(b.ctx) }()
	awaitSignal(t, a.waitCtx, arrived)
	if err := release(); err != nil {
		t.Fatal(err)
	}
	release = nil
	resetSharedPairs(t, a)
	if err := awaitSignal(t, a.waitCtx, done); err != nil {
		t.Fatal(err)
	}
	for _, material := range []string{"", "reviewer"} {
		log := sharedPairFile(t, filepath.Join(dir, material), "log")
		ids := []string{"L2.0", "L9.0", "L5.0"}
		if material == "reviewer" {
			ids = []string{"R7.0"}
		}
		if len(strings.Fields(log)) != 2*len(ids) {
			t.Fatalf("concurrent reset lost or duplicated %s pairs: %q", material, log)
		}
		for _, key := range []string{"project:a", "project:b"} {
			previous := -1
			for _, id := range ids {
				line := key + "/" + id + "\n"
				at := strings.Index(log, line)
				if strings.Count(log, line) != 1 || at <= previous {
					t.Fatalf("missing, repeated or reordered pair %s: %q", line, log)
				}
				previous = at
			}
		}
	}
}

func caseSharedPairsDisabled(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"no directory", "no key"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(t.TempDir(), "lessons")
			f := newSharedPairs(t, dir, "project:a")
			seedSharedPairs(f)
			if mode == "no directory" {
				f.deps.SharedLessonsDir = ""
			} else {
				f.deps.ProjectKey = ""
			}
			f.e = New(f.deps)
			f.e.lockLessons = func(context.Context, string) (func() error, error) {
				t.Error("disabled sharing requested a file lock")
				return nil, fmt.Errorf("disabled")
			}
			resetSharedPairs(t, f)
			mergeCurator(t, f)
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Fatalf("disabled sharing created files: %v", err)
			}
		})
	}
}

func caseSharedPairsReview(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"R", "D"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(t.TempDir(), "lessons")
			f := newSharedPairs(t, dir, "project:a")
			commit := f.commit(map[string]string{"t1.txt": "done\n"})
			seedReviewerTask(f, "t1", f.base, commit)
			if kind == "R" {
				a := &attemptState{task: f.task("t1"), runID: 99}
				review := &agent.Review{Findings: []agent.Finding{{File: "t1.txt", Summary: "Missed defect"}}}
				f.e.recordReviewLessons(f.ctx, a, review, []goalReviewMiss{{Task: "t1", Finding: 1, ReviewRun: 1}})
			} else {
				addReviewerDefect(f, graph.Goal{ID: "defect", Title: "Defect", Spec: "Fix", DefectOf: "g1/t1"})
				goal, err := f.db.Goal(f.ctx, "defect")
				if err != nil {
					t.Fatal(err)
				}
				f.e.recordDefectLessons(f.ctx, []graph.Goal{goal})
			}
			local := lessonFile(t, f, "reviewer/log")
			if got := sharedPairFile(t, dir, "reviewer/log"); got != "project:a/"+local {
				t.Fatalf("review recording did not immediately share: %q, local %q", got, local)
			}
		})
	}
}

func caseSharedPairsFailures(t *testing.T) {
	t.Parallel()
	t.Run("cancelled", caseSharedPairsCancelled)
	for _, mode := range []string{"write error", "body without log"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(t.TempDir(), "lessons")
			f := newSharedPairs(t, dir, "project:a")
			seedImplementerLessons(f)
			switch mode {
			case "write error":
				if err := os.WriteFile(dir, []byte("not a directory"), 0600); err != nil {
					t.Fatal(err)
				}
			case "body without log":
				text := strings.Replace(lessonFile(t, f, "kept.pairs.md"), "## L42.0", "## project:a/L42.0", 1)
				if err := appendLessonFile(filepath.Join(dir, "pairs.md"), text); err != nil {
					t.Fatal(err)
				}
			}
			mergeCurator(t, f)
			checkImplementerLessons(t, f)
			if mode != "body without log" {
				requireText(t, f.log.String(), "WARN", "shared lesson sync failed")
				if mode == "write error" {
					if err := os.Remove(dir); err != nil {
						t.Fatal(err)
					}
				}
				f.e.lockLessons = codex.LockFile
				resetSharedPairs(t, f)
			}
			if got := sharedPairFile(t, dir, "log"); got != "project:a/L42.0\n" {
				t.Fatalf("missing log after retry: %q", got)
			}
			if got := sharedPairFile(t, dir, "pairs.md"); strings.Count(got, "## project:a/L42.0\n") != 1 {
				t.Fatalf("repeated shared body: %q", got)
			}
		})
	}
}

func caseSharedPairsCancelled(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"direct", "pull", "goal review"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			checkSharedPairsCancelled(t, mode)
		})
	}
}

func checkSharedPairsCancelled(t *testing.T, mode string) {
	dir := filepath.Join(t.TempDir(), "lessons")
	f, execute, material := sharedCancelWork(t, mode, dir)
	release, err := codex.LockFile(f.ctx, filepath.Join(dir, "sync.lock"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(f.ctx)
	arrived := make(chan context.Context, 1)
	f.e.lockLessons = func(ctx context.Context, path string) (func() error, error) {
		arrived <- ctx
		return codex.LockFile(ctx, path)
	}
	done := make(chan error, 1)
	joined := false
	defer func() {
		cancel()
		if release != nil {
			if err := release(); err != nil {
				t.Error(err)
			}
		}
		if !joined {
			awaitSignal(t, f.waitCtx, done)
		}
	}()
	go func() { done <- execute(ctx) }()
	var lockCtx context.Context
	select {
	case lockCtx = <-arrived:
	case err := <-done:
		joined = true
		t.Fatal("operation ended before shared lock wait", err)
	case <-f.waitCtx.Done():
		t.Fatal("operation did not reach shared lock wait")
	}
	local := lessonFile(t, f, filepath.Join(material, "log"))
	if local == "" {
		t.Fatal("no local pair before shared lock wait")
	}
	cancel()
	if lockCtx.Err() != context.Canceled {
		t.Fatal("shared lock context did not receive execution cancellation")
	}
	err = awaitSignal(t, f.waitCtx, done)
	joined = true
	if err != nil {
		t.Fatal("shared cancellation changed the saved outcome", err)
	}
	if !f.e.mergeMu.TryLock() {
		t.Fatal("shared cancellation retained the merge lock")
	}
	f.e.mergeMu.Unlock()
	if got := lessonFile(t, f, filepath.Join(material, "log")); got != local {
		t.Fatalf("cancellation changed local pairs: %q, want %q", got, local)
	}
	if _, err := os.Stat(filepath.Join(dir, material, "log")); !os.IsNotExist(err) {
		t.Fatalf("shared append ran while another writer held sync.lock: %v", err)
	}
	requireText(t, f.log.String(), "WARN", "shared lesson sync failed")
	if err := release(); err != nil {
		t.Fatal(err)
	}
	release = nil
	f.e = New(f.deps)
	resetSharedPairs(t, f)
	if got := sharedPairFile(t, filepath.Join(dir, material), "log"); got != "project:a/"+local {
		t.Fatalf("next start did not share cancelled pairs: %q, local %q", got, local)
	}
}

func sharedCancelWork(t *testing.T, mode, dir string) (*fixture, func(context.Context) error, string) {
	if mode == "goal review" {
		return sharedCancelReview(t, dir)
	}
	f := newSharedPairs(t, dir, "project:a")
	if mode == "pull" {
		f, _, _ = attachPullFixture(f)
	}
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	writeMissedRun(f, "t1", 1, "review", "failed", graph.ReviewRejected, `{"verdict":"changes_requested","findings":[{"file":"t1.txt","summary":"Missing behavior"}]}`)
	writeMissedRun(f, "t1", 1, "implement", "succeeded", "", `{"dispositions":[{"finding":1,"action":"fixed","cause":"Wrong assumption","reason":"Corrected source"}]}`)
	a := &attemptState{task: f.task("t1"), base: f.base, candidate: f.base}
	return f, func(ctx context.Context) error {
		if err := f.e.stage(ctx, a, "merge", func() error { return f.e.merge(ctx, a) }); err != nil {
			return err
		}
		if a.merged != f.base {
			return fmt.Errorf("merge did not finish: %q", a.merged)
		}
		return nil
	}, ""
}

func sharedCancelReview(t *testing.T, dir string) (*fixture, func(context.Context) error, string) {
	f := newFixture(t, twoReviewTasks(), nil)
	f.deps.SharedLessonsDir, f.deps.ProjectKey = dir, "project:a"
	f.e = New(f.deps)
	first := f.commit(map[string]string{"t1.txt": "first\n"})
	last := f.commit(map[string]string{"t2.txt": "last\n"})
	f.moveMain(last)
	seedReviewerTask(f, "t1", f.base, first)
	seedReviewerTask(f, "t2", first, last)
	f.transition("goal-review", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	if err := f.db.SetGoalDesignPublished(f.ctx, "g1", "", store.DesignHash("")); err != nil {
		t.Fatal(err)
	}
	a := &attemptState{task: f.task("goal-review"), stage: "goal_review"}
	var err error
	a.goalMerges, err = f.e.goalReviewMerges(f.ctx, "g1")
	if err != nil {
		t.Fatal(err)
	}
	a.runID, _, err = f.db.StartGoalReviewRun(f.ctx, "g1", "goal-review", store.DesignHash(""), f.clock.Now())
	if err != nil || a.runID == 0 {
		t.Fatalf("Goal review did not start: id=%d err=%v", a.runID, err)
	}
	run := a.runID
	result := agent.Result{Review: &agent.Review{Verdict: "changes_requested", Summary: "Missed defect", Findings: []agent.Finding{{Severity: "blocking", File: "t1.txt", Summary: "Broken behavior"}}}}
	return f, func(ctx context.Context) error {
		if err := f.e.finishGoalReview(ctx, a, result, nil); err != nil {
			return err
		}
		rows, err := f.db.Runs(f.waitCtx, ref(a.task), nil)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if row.ID == run && row.Status == "succeeded" {
				return nil
			}
		}
		return fmt.Errorf("Goal review outcome was not saved")
	}, "reviewer"
}
