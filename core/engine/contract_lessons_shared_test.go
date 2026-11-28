package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestCuratorDigest(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"CuratorRunReads", caseCuratorRunReads},
		{"CuratorResetRunning", caseCuratorResetRunning},
		{"CuratorCorrectsRejectedDigest", caseCuratorCorrectsRejectedDigest},
		{"CuratorPublicationFailureKeepsDigest", caseCuratorPublicationFailureKeepsDigest},
		{"CuratorWaitsForRebuild", caseCuratorWaitsForRebuild},
		{"CuratorStartsAfterRestart", caseCuratorStartsAfterRestart},
		{"CuratorSkipsFailedBatch", caseCuratorSkipsFailedBatch},
		{"SharedPairsCopy", caseSharedPairsCopy},
		{"SharedPairsMerge", caseSharedPairsMerge},
		{"SharedPairsStartRace", caseSharedPairsStartRace},
		{"SharedPairsFailures", caseSharedPairsFailures},
		{"SharedDigestBatches", caseSharedDigestBatches},
		{"SharedCurateHandoff", caseSharedCurateHandoff},
		{"SharedCurateReleaseRace", caseSharedCurateReleaseRace},
		{"SharedCurateProjectFirst", caseSharedCurateProjectFirst},
		{"SharedCurateDeparted", caseSharedCurateDeparted},
		{"SharedCurateFailed", caseSharedCurateFailed},
		{"SharedCurateRotation", caseSharedCurateRotation},
		{"SharedDigestProjects", caseSharedDigestProjects},
		{"SharedCurateTaskSource", caseSharedCurateTaskSource},
	})
}

func newSharedPairs(t *testing.T, dir, key string) *fixture {
	f := newFixture(t, oneTask(), nil)
	f.deps.SharedLessonsDir, f.deps.ProjectKey = dir, key
	f.e = New(f.deps)
	return f
}

func seedSharedPairs(f *fixture) {
	f.write(".theora/lessons/one.pairs.md", "## L9.0\n- task: G-1/T-1 attempt 1\n- why: first  cause\n\n\n## L5.0\n- task: G-1/T-1 attempt 1\n- fix: exact body\n\n")
	f.write(".theora/lessons/two.pairs.md", "## L2.0\n- task: G-1/T-1 attempt 1\n- file: t1.txt:2\n\n")
	f.write(".theora/lessons/log", "L2.0\nL9.0\nL5.0\n")
	f.write(".theora/lessons/reviewer/pairs.md", "## R7.0\n- task: G-1/T-1\n- summary: missed  boundary\n\n")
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
	t.Run("copy", caseSharedPairsCopyLeaf)
	t.Run("SharedPairsDisabled", caseSharedPairsDisabled)
}

func caseSharedPairsCopyLeaf(t *testing.T) { synctest.Test(t, bubbleCaseSharedPairsCopyLeaf) }

func bubbleCaseSharedPairsCopyLeaf(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "lessons")
	f := newSharedPairs(t, dir, "project:a")
	seedSharedPairs(f)
	resetSharedPairs(t, f)
	want := "## project:a/L2.0\n- task: G-1/T-1 attempt 1\n- file: t1.txt:2\n\n## project:a/L9.0\n- task: G-1/T-1 attempt 1\n- why: first  cause\n\n\n## project:a/L5.0\n- task: G-1/T-1 attempt 1\n- fix: exact body\n\n"
	if got := sharedPairFile(t, dir, "pairs.md"); got != want {
		t.Fatalf("shared body changed: %q; want %q", got, want)
	}
	wantReview := "## project:a/R7.0\n- task: G-1/T-1\n- summary: missed  boundary\n\n"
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
}

func caseSharedPairsMerge(t *testing.T) {
	t.Parallel()
	t.Run("merge", caseSharedPairsMergeLeaf)
	t.Run("SharedPairsReview", caseSharedPairsReview)
}

func caseSharedPairsMergeLeaf(t *testing.T) { synctest.Test(t, bubbleCaseSharedPairsMergeLeaf) }

func bubbleCaseSharedPairsMergeLeaf(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "lessons")
	for _, key := range []string{"project:a", "project:b"} {
		f := newSharedPairs(t, dir, key)
		f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
		f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
		for _, stage := range []string{"prepare", "implement", "capture", "gate"} {
			writeMissedRun(f, "T-1", 1, stage, "succeeded", "", `{}`)
		}
		run := writeMissedRun(f, "T-1", 1, "review", "failed", graph.ReviewRejected, `{"verdict":"changes_requested","findings":[{"file":"t1.txt","line":1,"summary":"Missing behavior","rule":"DESIGN §12.7"}]}`)
		if run != 5 {
			t.Fatalf("fixture review id: %d", run)
		}
		writeMissedRun(f, "T-1", 1, "implement", "succeeded", "", `{"dispositions":[{"finding":1,"action":"fixed","cause":"Wrong assumption at source","reason":"Corrected source"}]}`)
		candidate := f.commit(map[string]string{"t1.txt": "fixed\n"})
		a := &attemptState{task: f.task("T-1"), base: f.base, candidate: candidate}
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
}

func caseSharedPairsStartRace(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubbleCaseSharedPairsStartRace)
}

func bubbleCaseSharedPairsStartRace(t *testing.T) {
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
		bubble := func(t *testing.T) {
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
		}
		t.Run(mode, func(t *testing.T) { t.Parallel(); synctest.Test(t, bubble) })
	}
}

func caseSharedPairsReview(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"R", "D"} {
		bubble := func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "lessons")
			f := newSharedPairs(t, dir, "project:a")
			commit := f.commit(map[string]string{"t1.txt": "done\n"})
			seedReviewerTask(f, "T-1", f.base, commit)
			if kind == "R" {
				a := &attemptState{task: f.task("T-1"), runID: 99}
				review := &agent.Review{Findings: []agent.Finding{{File: "t1.txt", Summary: "Missed defect"}}}
				f.e.recordReviewLessons(f.ctx, a, review, []goalReviewMiss{{Task: "T-1", Finding: 1, ReviewRun: 1}})
			} else {
				defectID := addReviewerDefect(f, graph.Goal{Title: "Defect", Spec: "Fix", DefectOf: "G-1/T-1"})
				goal, err := f.db.Goal(f.ctx, defectID)
				if err != nil {
					t.Fatal(err)
				}
				f.e.recordDefectLessons(f.ctx, []graph.Goal{goal})
			}
			local := lessonFile(t, f, "reviewer/log")
			if got := sharedPairFile(t, dir, "reviewer/log"); got != "project:a/"+local {
				t.Fatalf("review recording did not immediately share: %q, local %q", got, local)
			}
		}
		t.Run(kind, func(t *testing.T) { t.Parallel(); synctest.Test(t, bubble) })
	}
}

func caseSharedPairsFailures(t *testing.T) {
	t.Parallel()
	t.Run("cancelled", caseSharedPairsCancelled)
	for _, mode := range []string{"write error", "body without log"} {
		bubble := func(t *testing.T) {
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
		}
		t.Run(mode, func(t *testing.T) { t.Parallel(); synctest.Test(t, bubble) })
	}
}

func caseSharedPairsCancelled(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"direct", "goal review"} {
		bubble := func(t *testing.T) {
			checkSharedPairsCancelled(t, mode)
		}
		t.Run(mode, func(t *testing.T) { t.Parallel(); synctest.Test(t, bubble) })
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
	if !f.e.tryLockMerge(mergeLockOwner{Holder: "test"}) {
		t.Fatal("shared cancellation retained the merge lock")
	}
	f.e.unlockMerge()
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
	f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	writeMissedRun(f, "T-1", 1, "review", "failed", graph.ReviewRejected, `{"verdict":"changes_requested","findings":[{"file":"t1.txt","summary":"Missing behavior"}]}`)
	writeMissedRun(f, "T-1", 1, "implement", "succeeded", "", `{"dispositions":[{"finding":1,"action":"fixed","cause":"Wrong assumption","reason":"Corrected source"}]}`)
	a := &attemptState{task: f.task("T-1"), base: f.base, candidate: f.base}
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

func newSharedCurator(t *testing.T, dir, key string) *fixture {
	f := newCurator(t)
	f.deps.SharedLessonsDir, f.deps.ProjectKey = dir, key
	f.e = New(f.deps)
	f.e.reset = true
	f.provider.set("T-1/curator", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		var through int
		if _, err := fmt.Sscanf(packetValue(req.Items[0].Text, "New through: "), "%d", &through); err != nil {
			return codex.Response{}, err
		}
		ids := strings.Fields(sharedPairFile(t, dir, "log"))
		if through > len(ids) {
			return codex.Response{}, fmt.Errorf("through %d exceeds shared input %d", through, len(ids))
		}
		var keys []string
		for _, id := range ids[:through] {
			project, _, _ := strings.Cut(id, "/")
			keys = append(keys, project)
		}
		return digestReply(sharedCuratorDigest(through, sortedPaths(keys)...)), nil
	})
	return f
}

func sharedCuratorPair(key string, index int) string {
	return fmt.Sprintf("## %s/L%d.0\n- task: G-1/T-1 attempt 1\n- file: t1.txt:1\n- finding: finding %d\n- why: missed boundary %d\n- fix: accepted fix %d\n\n", key, index, index, index, index)
}

func seedSharedCurator(t *testing.T, dir, key string, from, to int) {
	var log, pairs strings.Builder
	for i := from; i <= to; i++ {
		fmt.Fprintf(&log, "%s/L%d.0\n", key, i)
		pairs.WriteString(sharedCuratorPair(key, i))
	}
	if err := appendLessonFile(filepath.Join(dir, "pairs.md"), pairs.String()); err != nil {
		t.Fatal(err)
	}
	if err := appendLessonFile(filepath.Join(dir, "log"), log.String()); err != nil {
		t.Fatal(err)
	}
}

func sharedCuratorDigest(through int, keys ...string) string {
	return digestText(fmt.Sprint(through), fmt.Sprintf("Apply recurring failure patterns across projects.\n\n## torn_update (%d)\n- When: Coordinating multi-step updates.\n- Don't: Apply effects using stale observations.\n- Fix: Recheck observations at the write boundary.\n- Projects: %s\n", through, strings.Join(keys, ", ")))
}

func assertSharedCuratorRun(t *testing.T, f *fixture, count int, status, material string, through int) {
	runs := curateRuns(t, f)
	if len(runs) != count || runs[len(runs)-1].Status != status {
		t.Fatalf("shared curate runs: %+v; want %d ending %s; %s", runs, count, status, f.log.String())
	}
	events, err := f.db.Events(f.ctx, runs[len(runs)-1].ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		var note map[string]any
		if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
			t.Fatal(err)
		}
		found = found || note["material"] == material && note["through"] == float64(through)
	}
	if !found {
		t.Fatalf("run %d missing material=%s through=%d: %+v", runs[len(runs)-1].ID, material, through, events)
	}
	if status == "succeeded" {
		dir := f.deps.SharedLessonsDir
		if material == "shared-reviewer" {
			dir = filepath.Join(dir, "reviewer")
		}
		text := sharedPairFile(t, dir, "digest.md")
		if got, err := digestThrough(text); err != nil || got != through {
			t.Fatalf("shared digest through: %d, %v; want %d", got, err, through)
		}
	}
}

func caseSharedDigestBatches(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubbleCaseSharedDigestBatches)
}

func bubbleCaseSharedDigestBatches(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "lessons")
	f := newSharedCurator(t, dir, "project:a")
	seedSharedCurator(t, dir, "project:a", 1, 350)
	before := digestText("0", "Keep project digest unchanged")
	f.write(".theora/lessons/digest.md", before)
	ends := []int{160, 320, 350}
	f.provider.set("T-1/curator", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n >= len(ends) {
			return codex.Response{}, fmt.Errorf("unexpected extra shared run %d", n)
		}
		through, start := ends[n], 1
		if n > 0 {
			start = ends[n-1] + 1
		}
		packet := req.Items[0].Text
		if packetValue(packet, "Material: ") != "shared-implementer" || packetValue(packet, "New through: ") != fmt.Sprintf("%d (last input log line).", through) {
			t.Errorf("incorrect batch material or through: %s", packet)
		}
		_, pairs, ok := strings.Cut(packet, "# New pairs (log order)\n\n")
		var want strings.Builder
		for i := start; i <= through; i++ {
			want.WriteString(sharedCuratorPair("project:a", i))
		}
		if !ok || strings.TrimSpace(pairs) != strings.TrimSpace(want.String()) {
			t.Errorf("packet %d did not contain exactly pairs %d through %d", n, start, through)
		}
		return digestReply(sharedCuratorDigest(through, "project:a")), nil
	})
	f.e.lessonsDue()
	for n, through := range ends {
		f.tick()
		waitCurator(t, f)
		assertSharedCuratorRun(t, f, n+1, "succeeded", "shared-implementer", through)
	}
	for _, through := range ends[:2] {
		if got := sharedPairFile(t, dir, fmt.Sprintf("digest-%d.md", through)); got != sharedCuratorDigest(through, "project:a") {
			t.Fatalf("shared archive %d changed: %s", through, got)
		}
	}
	if lessonFile(t, f, "digest.md") != before || len(f.e.curateDue) != 0 || f.provider.count("T-1/curator") != 3 {
		t.Fatal("shared batches changed the project digest, left a notification, or opened extra runs")
	}
}

func caseSharedCurateHandoff(t *testing.T) {
	t.Parallel()
	for _, row := range []struct{ name, role string }{
		{"CrossRoleImplementerToReviewer", "implementer"},
		{"CrossRoleReviewerToImplementer", "reviewer"},
	} {
		bubble := func(t *testing.T) {
			checkCrossRoleHandoff(t, row.role)
		}
		t.Run(row.name, func(t *testing.T) { t.Parallel(); synctest.Test(t, bubble) })
	}
	t.Run("handoff", caseSharedCurateHandoffLeaf)
}

func caseSharedCurateHandoffLeaf(t *testing.T) { synctest.Test(t, bubbleCaseSharedCurateHandoffLeaf) }

func bubbleCaseSharedCurateHandoffLeaf(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "lessons")
	a, b := newSharedCurator(t, dir, "project:a"), newSharedCurator(t, dir, "project:b")
	seedSharedCurator(t, dir, "project:a", 1, 160)
	seedSharedCurator(t, dir, "project:b", 161, 180)
	entered, release := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	a.provider.set("T-1/curator", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n != 0 {
			return digestReply(sharedCuratorDigest(180, "project:a", "project:b")), nil
		}
		close(entered)
		select {
		case <-release:
			return digestReply(sharedCuratorDigest(160, "project:a")), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	a.e.lessonsDue()
	b.e.lessonsDue()
	a.tick()
	awaitSignal(t, a.waitCtx, entered)
	b.tick()
	if len(curateRuns(t, b)) != 0 || len(b.e.curateDue) != 0 {
		t.Fatal("contending engine opened a run or requeued its notification")
	}
	if !b.e.tryLockMerge(mergeLockOwner{Holder: "test"}) {
		t.Fatal("merge lock already held")
	}
	b.tick()
	due := len(b.e.curateDue)
	b.e.unlockMerge()
	if due != 0 {
		t.Fatal("idle contender retried the merge mutex check")
	}
	close(release)
	waitCurator(t, a)
	assertSharedCuratorRun(t, a, 1, "succeeded", "shared-implementer", 160)
	a.tick()
	waitCurator(t, a)
	assertSharedCuratorRun(t, a, 2, "succeeded", "shared-implementer", 180)
	b.tick()
	if len(curateRuns(t, a))+len(curateRuns(t, b)) != 2 || len(a.e.curateDue) != 0 || len(b.e.curateDue) != 0 {
		t.Fatal("shared handoff did not terminate after exactly two runs")
	}
}

func checkCrossRoleHandoff(t *testing.T, own string) {
	dir := filepath.Join(t.TempDir(), "lessons")
	a, b := newSharedCurator(t, dir, "project:a"), newSharedCurator(t, dir, "project:b")
	other, ownDir, otherDir := "reviewer", dir, filepath.Join(dir, "reviewer")
	if own == "reviewer" {
		other, ownDir, otherDir = "implementer", otherDir, dir
	}
	seedCrossRolePairs(t, ownDir, "project:a", own, 20)
	seedCrossRolePairs(t, otherDir, "project:b", other, 19)
	for role, path := range map[string]string{own: ownDir, other: otherDir} {
		if err := os.WriteFile(filepath.Join(path, "digest.md"), []byte(digestText("0", role+" baseline")), 0600); err != nil {
			t.Fatal(err)
		}
	}
	entered, release := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	a.provider.set("T-1/curator", crossRoleCurator(t, dir, own, entered, release))
	a.e.lessonsDue()
	a.tick()
	awaitSignal(t, a.waitCtx, entered)
	if other == "implementer" {
		appendSharedCuratorMerge(t, b)
	} else {
		source := writeMissedRun(b, "T-1", 1, "review", "succeeded", "", `{"verdict":"pass","summary":"Missed boundary"}`)
		a := &attemptState{task: b.task("T-1"), runID: 99}
		review := &agent.Review{Findings: []agent.Finding{{File: "t1.txt", Summary: "Missed defect"}}}
		b.e.recordReviewLessons(b.ctx, a, review, []goalReviewMiss{{Task: "T-1", Finding: 1, ReviewRun: source}})
	}
	ids := strings.Fields(sharedPairFile(t, otherDir, "log"))
	if len(ids) != 20 || !strings.HasPrefix(ids[19], "project:b/") || strings.Contains(strings.Join(ids, "\n"), "project:a/") {
		t.Fatalf("other role must have exactly twenty B pairs and no A pair: %v", ids)
	}
	b.tick()
	if len(curateRuns(t, b)) != 0 || len(b.e.curateDue) != 0 {
		t.Fatal("cross-role contender retained a notification or opened a run")
	}
	close(release)
	waitCurator(t, a)
	assertSharedCuratorRun(t, a, 1, "succeeded", "shared-"+own, 20)
	if len(a.e.curateDue) != 1 {
		t.Fatal("owner did not notify for the other role at release")
	}
	a.tick()
	waitCurator(t, a)
	assertSharedCuratorRun(t, a, 2, "succeeded", "shared-"+other, 20)
	assertCrossRolePublished(t, own, other, ownDir, otherDir)
	a.tick()
	b.tick()
	if len(curateRuns(t, a)) != 2 || len(curateRuns(t, b)) != 0 || len(a.e.curateDue)+len(b.e.curateDue) != 0 || a.provider.count("T-1/curator") != 2 {
		t.Fatal("cross-role handoff left extra notifications or runs")
	}
}

func assertCrossRolePublished(t *testing.T, own, other, ownDir, otherDir string) {
	for role, path := range map[string]string{own: ownDir, other: otherDir} {
		key := "project:a"
		if role == other {
			key = "project:b"
		}
		if got := sharedPairFile(t, path, "digest.md"); got != crossRoleDigest(role, key) {
			t.Fatalf("%s published mixed material: %s", role, got)
		}
		if got := sharedPairFile(t, path, "digest-0.md"); got != digestText("0", role+" baseline") {
			t.Fatalf("%s archive changed: %s", role, got)
		}
	}
}

func crossRoleCurator(t *testing.T, dir, own string, entered chan<- struct{}, release <-chan struct{}) script {
	other := "implementer"
	if own == "implementer" {
		other = "reviewer"
	}
	return func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		notice := entered
		if n != 0 {
			notice = nil
		}
		defer func() {
			if notice != nil {
				close(notice)
			}
		}()
		role, key := own, "project:a"
		if n == 1 {
			role, key = other, "project:b"
		}
		if n > 1 {
			return codex.Response{}, fmt.Errorf("extra cross-role request %d", n)
		}
		path := dir
		if role == "reviewer" {
			path = filepath.Join(dir, role)
		}
		packet := req.Items[0].Text
		if packetValue(packet, "Material: ") != "shared-"+role || packetValue(packet, "Target: ") != "G-1/T-1" || packetValue(packet, "New through: ") != "20 (last input log line)." {
			err := fmt.Errorf("wrong cross-role run target or material: %s", packet)
			t.Error(err)
			return codex.Response{}, err
		}
		current, pairs, ok := strings.Cut(packet, "# New pairs (log order)\n\n")
		if !strings.Contains(current, digestText("0", role+" baseline")) {
			err := fmt.Errorf("cross-role packet omitted current digest: %s", current)
			t.Error(err)
			return codex.Response{}, err
		}
		data, err := os.ReadFile(filepath.Join(path, "pairs.md"))
		if err != nil {
			t.Error(err)
			return codex.Response{}, err
		}
		if !ok || strings.TrimSpace(pairs) != strings.TrimSpace(string(data)) {
			err := fmt.Errorf("cross-role packet mixed or omitted input pairs")
			t.Error(err)
			return codex.Response{}, err
		}
		if n == 0 {
			close(notice)
			notice = nil
			select {
			case <-release:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
		}
		return digestReply(crossRoleDigest(role, key)), nil
	}
}

func crossRoleDigest(role, key string) string {
	if role == "implementer" {
		return sharedCuratorDigest(20, key)
	}
	return digestText("20", "Check recurring review omissions across projects.\n\n## missed_boundary (20)\n- When: Reviewing multi-step changes.\n- Look: Check effects against the final observed state.\n- Where: At each write boundary.\n- Projects: "+key+"\n")
}

func seedCrossRolePairs(t *testing.T, dir, key, role string, count int) {
	if role == "implementer" {
		seedSharedCurator(t, dir, key, 100, 99+count)
		return
	}
	var log, pairs strings.Builder
	for i := 1; i <= count; i++ {
		fmt.Fprintf(&log, "%s/R%d.0\n", key, i)
		fmt.Fprintf(&pairs, "## %s/R%d.0\n- task: G-1/T-1\n- file: t1.txt:1\n- missed_by: 7\n- summary: Missed boundary %d\n\n", key, i, i)
	}
	for name, text := range map[string]string{"log": log.String(), "pairs.md": pairs.String()} {
		if err := appendLessonFile(filepath.Join(dir, name), text); err != nil {
			t.Fatal(err)
		}
	}
}

func caseSharedCurateReleaseRace(t *testing.T) {
	t.Parallel()
	t.Run("SyncLockErrorNoNotify", checkSyncLockErrorNoNotify)
	t.Run("SyncLockCanceledNotify", checkSyncLockCanceledNotify)
	for _, order := range []string{"append before release", "append after release"} {
		bubble := func(t *testing.T) {
			checkSharedCurateRelease(t, order)
		}
		t.Run(order, func(t *testing.T) { t.Parallel(); synctest.Test(t, bubble) })
	}
}

func checkSharedCurateRelease(t *testing.T, order string) {
	dir := filepath.Join(t.TempDir(), "lessons")
	a, b := newSharedCurator(t, dir, "project:a"), newSharedCurator(t, dir, "project:b")
	seedSharedCurator(t, dir, "project:a", 1, 19)
	arrived, permit := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	joined := false
	defer func() {
		select {
		case <-permit:
		default:
			close(permit)
		}
		if !joined {
			awaitSignal(t, a.waitCtx, done)
		}
	}()
	a.e.lockLessons = func(ctx context.Context, path string) (func() error, error) {
		if path != filepath.Join(dir, "sync.lock") {
			return nil, fmt.Errorf("unexpected lock %s", path)
		}
		close(arrived)
		select {
		case <-permit:
			return codex.LockFile(ctx, path)
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	a.e.lessonsDue()
	go func() { done <- a.e.Tick(a.ctx) }()
	select {
	case <-arrived:
	case err := <-done:
		joined = true
		t.Fatalf("curate release skipped the serialized sync lock check: %v", err)
	case <-a.waitCtx.Done():
		t.Fatal("curate release never requested sync.lock")
	}
	if order == "append before release" {
		appendSharedCuratorMerge(t, b)
		b.tick()
		if len(curateRuns(t, b)) != 0 || len(b.e.curateDue) != 0 {
			t.Fatal("append engine did not discard the contended notification")
		}
	}
	close(permit)
	err := awaitSignal(t, a.waitCtx, done)
	joined = true
	if err != nil {
		t.Fatal(err)
	}
	a.e.lockLessons = codex.LockFile
	if order == "append before release" {
		a.tick()
		waitCurator(t, a)
		assertSharedCuratorRun(t, a, 1, "succeeded", "shared-implementer", 20)
	} else {
		if len(a.e.curateDue) != 0 {
			t.Fatal("release below the threshold left a notification")
		}
		appendSharedCuratorMerge(t, b)
		b.tick()
		waitCurator(t, b)
		assertSharedCuratorRun(t, b, 1, "succeeded", "shared-implementer", 20)
	}
}

func appendSharedCuratorMerge(t *testing.T, f *fixture) {
	task := f.task("T-1")
	task.Attempt = 1
	source := writeMissedRun(f, "T-1", task.Attempt, "review", "failed", graph.ReviewRejected, `{"verdict":"changes_requested","findings":[{"file":"t1.txt","summary":"Missing behavior","rule":"DESIGN §12.7"}]}`)
	writeMissedRun(f, "T-1", task.Attempt, "implement", "succeeded", "", `{"dispositions":[{"finding":1,"action":"fixed","cause":"Wrong assumption at source","reason":"Corrected source"}]}`)
	head := f.head()
	a := &attemptState{task: task, base: head, candidate: head}
	if err := f.e.merge(f.ctx, a); err != nil || a.merged == "" {
		t.Fatalf("pair-producing merge: %v merged=%q", err, a.merged)
	}
	ids := strings.Fields(sharedPairFile(t, f.deps.SharedLessonsDir, "log"))
	if len(ids) != 20 || ids[19] != fmt.Sprintf("%s/L%d.0", f.deps.ProjectKey, source) {
		t.Fatalf("actual merge did not append the twentieth shared pair: %v", ids)
	}
}

func caseSharedCurateDeparted(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubbleCaseSharedCurateDeparted)
}

func bubbleCaseSharedCurateDeparted(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "lessons")
	seedSharedCurator(t, dir, "project:a", 1, 160)
	pairs := sharedPairFile(t, dir, "pairs.md")
	pairs = strings.ReplaceAll(pairs, "- task: G-1/T-1 attempt 1", "- task: departed/absent attempt 1")
	if err := os.WriteFile(filepath.Join(dir, "pairs.md"), []byte(pairs), 0600); err != nil {
		t.Fatal(err)
	}
	seedSharedCurator(t, dir, "project:b", 161, 180)
	c := newSharedCurator(t, dir, "project:c")
	c.e.lockLessons = func(context.Context, string) (func() error, error) {
		t.Error("engine without its own pair requested a shared lock")
		return nil, fmt.Errorf("no own pair")
	}
	c.e.lessonsDue()
	c.tick()
	if _, err := os.Stat(filepath.Join(dir, "curate.lock")); !os.IsNotExist(err) {
		t.Fatalf("engine without its own pair tried curate.lock: %v", err)
	}
	if len(curateRuns(t, c)) != 0 || len(c.e.curateDue) != 0 {
		t.Fatal("engine without its own pair opened a run or kept a notification")
	}
	b := newSharedCurator(t, dir, "project:b")
	b.e.lessonsDue()
	for n, through := range []int{160, 180} {
		b.tick()
		waitCurator(t, b)
		assertSharedCuratorRun(t, b, n+1, "succeeded", "shared-implementer", through)
	}
	if len(b.e.curateDue) != 0 {
		t.Fatal("departed input left a notification after both batches")
	}
}

func sharedCancelReview(t *testing.T, dir string) (*fixture, func(context.Context) error, string) {
	f := newFixture(t, twoReviewTasks(), nil)
	f.deps.SharedLessonsDir, f.deps.ProjectKey = dir, "project:a"
	f.e = New(f.deps)
	first := f.commit(map[string]string{"t1.txt": "first\n"})
	last := f.commit(map[string]string{"t2.txt": "last\n"})
	f.moveMain(last)
	seedReviewerTask(f, "T-1", f.base, first)
	seedReviewerTask(f, "T-2", first, last)
	f.transition("T-3", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	a := &attemptState{task: f.task("T-3"), stage: "goal_review"}
	var err error
	a.goalMerges, err = f.e.goalReviewMerges(f.ctx, "G-1")
	if err != nil {
		t.Fatal(err)
	}
	a.runID, _, err = f.db.StartGoalReviewRun(f.ctx, "G-1", "T-3", store.DesignHash(""), f.clock.Now())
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
