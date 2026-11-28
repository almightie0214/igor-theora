package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"strings"
	"testing"
	"testing/synctest"
)

func newCurator(t *testing.T) *fixture {
	f := newFixture(t, oneTask(), nil)
	f.deps.Roles.Retro = Role{Provider: "codex", Model: "curator", ContextTokens: 166667}
	f.deps.Retro.Every, f.deps.Retro.At = "off", "09:00"
	f.e = New(f.deps)
	f.e.reset = true

	f.transition("T-1", graph.Event{Kind: graph.Close, Reason: "digest fixture"})
	f.provider.set("T-1/curator", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		line := packetValue(req.Items[0].Text, "New through: ")
		n, _, _ := strings.Cut(line, " ")
		return digestReply(digestText(n, "New digest")), nil
	})
	f.write(".theora/roles/retro/digest.md", strings.Repeat("Summarize accepted pairs into the local digest. ", 100))
	f.write(".theora/roles/retro/agent.md", strings.Repeat("Operational cards contract marker. ", 150))
	return f
}

func digestText(through, body string) string {
	return "<!-- theora-lessons through=" + through + " -->\n# Lessons\n" + body + "\n"
}

func digestReply(text string) codex.Response {
	return response(toolCall("submit_digest", map[string]any{"content": text}))
}

func seedCurator(f *fixture, count int) {
	var log, pairs strings.Builder
	for i := 1; i <= count; i++ {

		id := fmt.Sprintf("L%d.0", 1000-i)
		fmt.Fprintln(&log, id)
		fmt.Fprintf(&pairs, "## %s\n- task: G-1/T-1 attempt 1\n- file: t1.txt:1\n- finding: finding %d\n- why: missed boundary %d\n- fix: accepted fix %d\n- fixed_in: run %d\n\n", id, i, i, i, 2000+i)
	}
	f.write(".theora/lessons/g1.pairs.md", pairs.String())
	f.write(".theora/lessons/log", log.String())
}

func checkCurator(t *testing.T, f *fixture) {
	mergeCurator(t, f)
	f.tick()
}

func waitCurator(t *testing.T, f *fixture) {
	f.e.mu.Lock()
	j := f.e.curator
	f.e.mu.Unlock()
	if j == nil {
		return
	}
	select {
	case err := <-j.done:
		if err != nil {
			t.Fatal(err)
		}
	case <-f.waitCtx.Done():
		t.Fatal("curator did not finish: ", f.log.String())
	}
	f.e.mu.Lock()
	f.e.curator = nil
	f.e.mu.Unlock()
}

func curateRuns(t *testing.T, f *fixture) []store.Run {
	runs, err := f.db.Runs(f.ctx, graph.TaskRef{GoalID: "G-1", ID: "T-1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return runsAt(runs, "curate")
}

func caseCuratorCorrectsRejectedDigest(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"old", "future", "run.index", "overflow"} {
		t.Run(mode, parallelFixtureBubble(func(t *testing.T) {

			f := newCurator(t)
			before := digestText("5", "Current")
			accepted := digestText("25", "Corrected content")
			f.write(".theora/lessons/digest.md", before)
			seedCurator(f, 25)
			f.provider.set("T-1/curator", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				if req.Model != f.deps.Roles.Retro.Model || !strings.HasSuffix(req.CacheKey, "/retro") || !strings.Contains(req.Instructions, "Summarize accepted pairs into the local digest.") || strings.Contains(req.Instructions, "Operational cards contract marker.") {
					t.Error("curate did not use the retro model, role and digest contract")
				}
				if len(req.Tools) != 1 || req.Tools[0].Name != "submit_digest" {
					t.Error("curate exposed tools other than submit_digest", req.Tools)
				}
				if n == 0 {
					return digestReply(badDigest(mode)), nil
				}
				out := req.Items[len(req.Items)-1].Output
				if !strings.HasPrefix(out, "submit_digest rejected:") || !strings.HasSuffix(out, "Fix it and call submit_digest again.") {
					t.Errorf("missing correction instruction: %q", out)
				}
				return digestReply(accepted), nil
			})
			checkCurator(t, f)
			waitCurator(t, f)
			runs := curateRuns(t, f)
			if len(runs) != 1 || runs[0].Status != "succeeded" || f.provider.count("T-1/curator") != 2 || lessonFile(t, f, "digest.md") != accepted || lessonFile(t, f, "digest-5.md") != before {
				t.Fatalf("corrected digest not published: %+v", runs)
			}
		}))
	}
}

func mergeCurator(t *testing.T, f *fixture) {
	head := f.head()
	a := &attemptState{task: f.task("T-1"), base: head, candidate: head}
	if err := f.e.merge(f.ctx, a); err != nil || a.merged == "" {
		t.Fatalf("merge: %v, merged=%q", err, a.merged)
	}
}

func checkReviewerBatches(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"R", "D"} {
		t.Run(kind, parallelFixtureBubble(func(t *testing.T) {

			f := newCurator(t)
			seedImplementerLessons(f)
			before := digestText("0", "Current reviewer digest")
			f.write(".theora/lessons/reviewer/digest.md", before)
			f.provider.set("T-1/curator", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				packet := req.Items[0].Text
				requireText(t, packet, "Material: reviewer", "New through: 20", before, "## "+kind+"20")
				if strings.Contains(packet, "L42.0") {
					t.Error("implementer pair entered reviewer packet")
				}
				return digestReply(digestText("20", "Reviewer digest")), nil
			})
			appendReviewerBatch(f, kind, 1, 19)
			f.tick()
			if len(curateRuns(t, f)) != 0 {
				t.Fatal("curator started below the 20-pair boundary")
			}
			appendReviewerBatch(f, kind, 20, 20)
			f.tick()
			waitCurator(t, f)
			runs := curateRuns(t, f)
			if len(runs) != 1 || runs[0].Status != "succeeded" || lessonFile(t, f, "reviewer/digest.md") != digestText("20", "Reviewer digest") || lessonFile(t, f, "reviewer/digest-0.md") != before {
				t.Fatalf("reviewer digest not published: %+v; %s", runs, f.log.String())
			}
			checkImplementerLessons(t, f)
			if len(runsAt(f.runs("T-1"), "merge")) != 0 || f.head() != f.base {
				t.Fatal("reviewer batches required a Task merge")
			}
		}))
	}
	for _, outcome := range []string{"succeeded", "failed", "interrupted"} {
		t.Run(outcome, parallelFixtureBubble(func(t *testing.T) { checkCuratorAlternation(t, outcome) }))
	}
}

func appendReviewerBatch(f *fixture, kind string, from, to int) {
	pairs := map[string]lessonPair{}
	for i := from; i <= to; i++ {
		id := fmt.Sprintf("%s%d", kind, i)
		if kind == "R" {
			id += ".0"
		}
		files := "- files: [\"t1.txt\"]"
		if kind == "R" {
			files = "- file: t1.txt:1"
		}
		text := fmt.Sprintf("## %s\n- task: G-1/T-1\n- missed_by: 7\n%s\n- summary: Missed defect\n\n", id, files)
		if err := f.e.appendReviewerLesson(id, text, pairs); err != nil {
			f.t.Fatal(err)
		}
	}
}

func checkCuratorAlternation(t *testing.T, outcome string) {

	f := newCurator(t)
	seedCurator(f, 20)
	appendReviewerBatch(f, "D", 1, 20)
	entered := make(chan struct{}, 1)
	f.provider.set("T-1/curator", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		material := packetValue(req.Items[0].Text, "Material: ")
		if material == "reviewer" {
			through, _, _ := strings.Cut(packetValue(req.Items[0].Text, "New through: "), " ")
			return digestReply(digestText(through, "Reviewer digest")), nil
		}
		if material != "implementer" {
			t.Errorf("unexpected material %q", material)
		}
		entered <- struct{}{}
		switch outcome {
		case "failed":
			return codex.Response{}, fmt.Errorf("digest failed")
		case "interrupted":
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		default:
			return digestReply(digestText("20", "Implementer digest")), nil
		}
	})
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	if outcome == "interrupted" {
		f.e.curator.cancel()
	}
	f.waitJobs()
	if runs := curateRuns(t, f); len(runs) != 1 || runs[0].Status != outcome {
		t.Fatalf("first batch: %+v; %s", runs, f.log.String())
	}
	if outcome == "succeeded" {
		if err := f.e.checkCurator(f.ctx); err != nil || len(f.e.curateDue) != 1 {
			t.Fatalf("successful worker's notification lost before collection: %v", err)
		}
	} else {
		f.tick()
		if len(curateRuns(t, f)) != 1 || len(f.e.curateDue) != 0 {
			t.Fatal("failed or interrupted batch retried without external notification")
		}
		f.e = New(f.deps)
		f.e.reset = true
		appendReviewerBatch(f, "D", 21, 21)
	}
	f.tick()
	waitCurator(t, f)
	runs := curateRuns(t, f)
	through := "20"
	if outcome != "succeeded" {
		through = "21"
	}
	if len(runs) != 2 || runs[1].Status != "succeeded" || lessonFile(t, f, "reviewer/digest.md") != digestText(through, "Reviewer digest") {
		t.Fatalf("other material did not follow first batch: %+v; %s", runs, f.log.String())
	}
}

func caseCuratorWaitsForRebuild(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"building", "switching", "host pending"} {
		t.Run(state, parallelFixtureBubble(func(t *testing.T) {

			f := newCurator(t)
			seedCurator(f, 20)
			host := &testSwitch{}
			f.e.deps.Switch = host
			switch state {
			case "building":
				f.e.building = &buildJob{done: make(chan buildOutcome, 1)}
			case "switching":
				f.e.switching = &buildReady{}
			default:
				host.pending = true
			}
			f.e.lessonsDue()
			f.tick()
			runs, due := len(curateRuns(t, f)), len(f.e.curateDue)
			f.e.building, f.e.switching, host.pending = nil, nil, false
			if runs != 0 || due != 1 {
				t.Fatalf("curator not deferred: runs=%d due=%d", runs, due)
			}
			f.tick()
			waitCurator(t, f)
			assertCuratorRun(t, f, 1, "succeeded", "implementer", 20)
		}))
	}
	t.Run("merge starts build before curate", checkCuratorMergeBuild)
	t.Run("running curator permits switch", checkCuratorSwitch)
}

func checkCuratorMergeBuild(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecheckCuratorMergeBuild)
}

func bubblecheckCuratorMergeBuild(t *testing.T) {

	f := newCurator(t)
	enableBuild(f)
	f.e.reset = true
	if err := f.e.initRebuild(f.ctx); err != nil {
		t.Fatal(err)
	}
	candidate := f.commit(map[string]string{"core/change.go": "new source\n"})
	seedCurator(f, 20)
	f.transition("T-1", graph.Event{Kind: graph.Reopen, AllDependenciesDone: true})
	selectExecution(t, f, "task", "start", "G-1/T-1")
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	a := &attemptState{task: f.task("T-1"), base: f.base, candidate: candidate}
	if err := f.e.stage(f.ctx, a, "merge", func() error { return f.e.merge(f.ctx, a) }); err != nil || a.merged != candidate {
		t.Fatalf("merge source change: merged=%s error=%v", a.merged, err)
	}
	f.transition("T-1", graph.Event{Kind: graph.AttemptMerged, Commit: a.merged})
	f.tick()
	if f.e.building == nil || len(curateRuns(t, f)) != 0 || len(f.e.curateDue) != 1 {
		t.Fatalf("merge tick opened curate before build: %+v; %s", curateRuns(t, f), f.log.String())
	}
	awaitBuild(f, f.e.building)
	if err := f.e.collectBuild(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.e.switching, f.e.buildOn = nil, false
	f.tick()
	waitCurator(t, f)
	assertCuratorRun(t, f, 1, "succeeded", "implementer", 20)
}

func checkCuratorSwitch(t *testing.T) { t.Parallel(); synctest.Test(t, bubblecheckCuratorSwitch) }

func bubblecheckCuratorSwitch(t *testing.T) {

	f := newCurator(t)
	seedCurator(f, 20)
	entered, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	f.provider.set("T-1/curator", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		select {
		case <-release:
			return digestReply(digestText("20", "Digest")), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	f.e.lessonsDue()
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	if safe, err := f.e.canSwitchJobs(f.ctx); err != nil || !safe {
		t.Fatalf("curator blocked replacement: safe=%t err=%v", safe, err)
	}
}

func caseCuratorStartsAfterRestart(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"interrupted", "deferred"} {
		t.Run(state, parallelFixtureBubble(func(t *testing.T) {

			f := newCurator(t)
			seedCurator(f, 20)
			before := 0
			if state == "interrupted" {
				entered := make(chan struct{})
				f.provider.set("T-1/curator", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
					if n > 0 {
						return digestReply(digestText("20", "Restarted digest")), nil
					}
					close(entered)
					<-ctx.Done()
					return codex.Response{}, ctx.Err()
				})
				f.e.lessonsDue()
				f.tick()
				awaitSignal(t, f.waitCtx, entered)
				f.e.curator.cancel()
				waitCurator(t, f)
				assertCuratorRun(t, f, 1, "interrupted", "implementer", 20)
				before = 1
			} else {
				f.e.deps.Switch = &testSwitch{pending: true}
				f.e.lessonsDue()
				f.tick()
				if len(curateRuns(t, f)) != 0 || len(f.e.curateDue) != 1 {
					t.Fatal("notification was not deferred before restart")
				}
			}
			f.e = New(f.deps)
			f.tick()
			if !f.e.reset {
				t.Fatal("restart did not pass through reset")
			}
			waitCurator(t, f)
			assertCuratorRun(t, f, before+1, "succeeded", "implementer", 20)
			for i := 0; i < 3; i++ {
				f.tick()
			}
			assertCuratorRun(t, f, before+1, "succeeded", "implementer", 20)
		}))
	}
}

func caseCuratorSkipsFailedBatch(t *testing.T) {
	t.Parallel()
	t.Run("per-material failed batch", checkCuratorFailedMaterial)
	t.Run("old note without through", parallelFixtureBubble(func(t *testing.T) {

		f := newCurator(t)
		seedCurator(f, 20)
		run, err := f.db.StartRun(f.ctx, store.Run{GoalID: "G-1", TaskID: "T-1", Stage: "curate", StartedAt: f.clock.Now()})
		if err != nil {
			t.Fatal(err)
		}
		if err := f.db.AppendEvent(f.ctx, run, "note", `{"material":"implementer"}`, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
		if err := f.db.FinishRun(f.ctx, run, "failed", graph.NoSubmit, "", f.clock.Now()); err != nil {
			t.Fatal(err)
		}
		f.e = New(f.deps)
		f.tick()
		waitCurator(t, f)
		assertCuratorRun(t, f, 2, "succeeded", "implementer", 20)
	}))
}

func checkCuratorFailedMaterial(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecheckCuratorFailedMaterial)
}

func bubblecheckCuratorFailedMaterial(t *testing.T) {

	f := newCurator(t)
	seedCurator(f, 20)
	appendReviewerBatch(f, "D", 1, 20)
	f.provider.set("T-1/curator", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return codex.Response{}, fmt.Errorf("digest failed")
		}
		through, _, _ := strings.Cut(packetValue(req.Items[0].Text, "New through: "), " ")
		return digestReply(digestText(through, "Digest")), nil
	})
	f.tick()
	waitCurator(t, f)
	assertCuratorRun(t, f, 1, "failed", "implementer", 20)
	f.e = New(f.deps)
	f.tick()
	waitCurator(t, f)
	assertCuratorRun(t, f, 2, "succeeded", "reviewer", 20)
	for i := 0; i < 3; i++ {
		f.tick()
		assertCuratorRun(t, f, 2, "succeeded", "reviewer", 20)
	}
	f.e = New(f.deps)
	for i := 0; i < 3; i++ {
		f.tick()
		assertCuratorRun(t, f, 2, "succeeded", "reviewer", 20)
	}
	appendReviewerBatch(f, "D", 21, 40)
	f.tick()
	waitCurator(t, f)
	assertCuratorRun(t, f, 3, "succeeded", "reviewer", 40)
	seedCurator(f, 21)
	f.e.lessonsDue()
	f.tick()
	waitCurator(t, f)
	assertCuratorRun(t, f, 4, "succeeded", "implementer", 21)
}

func assertCuratorRun(t *testing.T, f *fixture, count int, status, material string, through int) {
	runs := curateRuns(t, f)
	if len(runs) != count || runs[len(runs)-1].Status != status {
		t.Fatalf("curate runs: %+v; want %d runs ending %s; %s", runs, count, status, f.log.String())
	}
	if status == "succeeded" {
		path := "digest.md"
		if material == "reviewer" {
			path = "reviewer/digest.md"
		}
		if text := lessonFile(t, f, path); !strings.HasPrefix(text, fmt.Sprintf("<!-- theora-lessons through=%d -->\n", through)) {
			t.Fatalf("digest did not advance to %d: %s", through, text)
		}
	}
	events, err := f.db.Events(f.ctx, runs[len(runs)-1].ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		var note map[string]any
		if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
			t.Fatal(err)
		}
		if note["material"] == material && note["through"] == float64(through) {
			return
		}
	}
	t.Fatalf("run %d missing one note with material=%s through=%d: %+v", runs[len(runs)-1].ID, material, through, events)
}

func caseSharedCurateProjectFirst(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseSharedCurateProjectFirst)
}

func bubblecaseSharedCurateProjectFirst(t *testing.T) {

	dir := t.TempDir()
	f := newSharedCurator(t, dir, "project:a")
	seedCurator(f, 20)
	seedSharedCurator(t, dir, "project:a", 1, 20)
	entered, release := make(chan struct{}), make(chan struct{}, 1)
	defer close(release)
	f.provider.set("T-1/curator", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		material := packetValue(req.Items[0].Text, "Material: ")
		if n > 0 {
			if material != "shared-implementer" {
				t.Errorf("second material = %q", material)
			}
			return digestReply(sharedCuratorDigest(20, "project:a")), nil
		}
		if material != "implementer" {
			t.Errorf("first material = %q", material)
		}
		close(entered)
		select {
		case <-release:
			return digestReply(digestText("20", "Project digest")), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	f.e.lessonsDue()
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	if len(f.e.curateDue) != 1 {
		t.Fatal("choosing the project batch lost the shared notification")
	}
	f.tick()
	if len(f.e.curateDue) != 1 || len(curateRuns(t, f)) != 1 {
		t.Fatal("running project curator consumed the shared notification")
	}
	release <- struct{}{}
	waitCurator(t, f)
	assertCuratorRun(t, f, 1, "succeeded", "implementer", 20)
	f.tick()
	waitCurator(t, f)
	assertSharedCuratorRun(t, f, 2, "succeeded", "shared-implementer", 20)
}

func caseSharedCurateFailed(t *testing.T) {
	t.Parallel()
	t.Run("another engine and changed log end", checkSharedFailedLogEnd)
	t.Run("append during failed run", checkSharedFailedAppend)
}

func checkSharedFailedLogEnd(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecheckSharedFailedLogEnd)
}

func bubblecheckSharedFailedLogEnd(t *testing.T) {

	dir := t.TempDir()
	a, b := newSharedCurator(t, dir, "project:a"), newSharedCurator(t, dir, "project:b")
	seedSharedCurator(t, dir, "project:a", 1, 349)
	seedSharedCurator(t, dir, "project:b", 350, 350)
	a.provider.set("T-1/curator", func(context.Context, codex.Request, int) (codex.Response, error) {
		return codex.Response{}, fmt.Errorf("shared digest failed")
	})
	a.e.lessonsDue()
	a.tick()
	waitCurator(t, a)
	assertSharedCuratorRun(t, a, 1, "failed", "shared-implementer", 160)
	if got := strings.TrimSpace(sharedPairFile(t, dir, "failed")); got != "160 350" {
		t.Fatalf("failed input version = %q", got)
	}
	b.e.lessonsDue()
	b.tick()
	if len(curateRuns(t, b)) != 0 || len(b.e.curateDue) != 0 || len(a.e.curateDue) != 0 {
		t.Fatal("unchanged failed input retried or retained a notification")
	}
	seedImplementerLessons(b)
	mergeCurator(t, b)
	if got := len(strings.Fields(sharedPairFile(t, dir, "log"))); got != 351 {
		t.Fatalf("append did not advance shared log: %d", got)
	}
	b.provider.set("T-1/curator", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Items[0].Text, "Material: shared-implementer", "New through: 160")
		return digestReply(sharedCuratorDigest(160, "project:a")), nil
	})
	b.tick()
	waitCurator(t, b)
	assertSharedCuratorRun(t, b, 1, "succeeded", "shared-implementer", 160)
	if _, err := os.Stat(filepath.Join(dir, "failed")); !os.IsNotExist(err) {
		t.Fatalf("successful publication retained failed marker: %v", err)
	}
}

func checkSharedFailedAppend(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecheckSharedFailedAppend)
}

func bubblecheckSharedFailedAppend(t *testing.T) {

	dir := t.TempDir()
	a, b := newSharedCurator(t, dir, "project:a"), newSharedCurator(t, dir, "project:b")
	seedSharedCurator(t, dir, "project:a", 1, 350)
	entered, release := make(chan struct{}), make(chan struct{}, 1)
	defer close(release)
	a.provider.set("T-1/curator", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n > 0 {
			return digestReply(sharedCuratorDigest(160, "project:a")), nil
		}
		close(entered)
		select {
		case <-release:
			return codex.Response{}, fmt.Errorf("shared digest failed")
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	a.e.lessonsDue()
	a.tick()
	awaitSignal(t, a.waitCtx, entered)
	seedImplementerLessons(b)
	mergeCurator(t, b)
	b.tick()
	if len(curateRuns(t, b)) != 0 || len(b.e.curateDue) != 0 {
		t.Fatal("competing append engine retried while curator held the lock")
	}
	release <- struct{}{}
	waitCurator(t, a)
	assertSharedCuratorRun(t, a, 1, "failed", "shared-implementer", 160)
	if got := strings.TrimSpace(sharedPairFile(t, dir, "failed")); got != "160 350" {
		t.Fatalf("failed marker did not retain the consumed snapshot: %q", got)
	}
	if len(a.e.curateDue) != 1 {
		t.Fatal("failed worker did not notify after observing the concurrent append")
	}
	a.tick()
	waitCurator(t, a)
	assertSharedCuratorRun(t, a, 2, "succeeded", "shared-implementer", 160)
	if _, err := os.Stat(filepath.Join(dir, "failed")); !os.IsNotExist(err) {
		t.Fatalf("successful retry retained failed marker: %v", err)
	}
}

func caseSharedCurateRotation(t *testing.T) {
	t.Parallel()
	for _, row := range []struct{ last, want string }{
		{"reviewer", "shared-implementer"},
		{"shared-reviewer", "implementer"},
	} {
		t.Run(row.last, parallelFixtureBubble(func(t *testing.T) {

			dir := t.TempDir()
			f := newSharedCurator(t, dir, "project:a")
			seedCurator(f, 20)
			appendReviewerBatch(f, "D", 1, 20)
			seedSharedCurator(t, dir, "project:a", 1, 20)
			seedSharedCurator(t, filepath.Join(dir, "reviewer"), "project:a", 1, 20)
			run, err := f.db.StartRun(f.ctx, store.Run{GoalID: "G-1", TaskID: "T-1", Stage: "curate", StartedAt: f.clock.Now()})
			if err != nil {
				t.Fatal(err)
			}
			note := fmt.Sprintf(`{"material":%q,"through":0}`, row.last)
			if err := f.db.AppendEvent(f.ctx, run, "note", note, f.clock.Now()); err != nil {
				t.Fatal(err)
			}
			if err := f.db.FinishRun(f.ctx, run, "succeeded", "", "", f.clock.Now()); err != nil {
				t.Fatal(err)
			}
			f.provider.set("T-1/curator", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				if got := packetValue(req.Items[0].Text, "Material: "); got != row.want {
					t.Errorf("last %s selected %s, want %s", row.last, got, row.want)
				}
				text := digestText("20", "Project digest")
				if row.want == "shared-implementer" {
					text = sharedCuratorDigest(20, "project:a")
				}
				return digestReply(text), nil
			})
			f.e.lessonsDue()
			f.tick()
			waitCurator(t, f)
			if row.want == "implementer" {
				assertCuratorRun(t, f, 2, "succeeded", row.want, 20)
			} else {
				assertSharedCuratorRun(t, f, 2, "succeeded", row.want, 20)
			}
		}))
	}
}

func caseSharedDigestProjects(t *testing.T) {
	t.Parallel()
	for _, row := range []struct{ name, key string }{
		{"missing type Projects", "Projects"},
		{"empty Projects", "nonempty"},
		{"missing batch key", "project:b"},
		{"unknown key", "project:absent"},
		{"key beyond through", "project:future"},
	} {
		t.Run(row.name, parallelFixtureBubble(func(t *testing.T) {

			dir := t.TempDir()
			f := newSharedCurator(t, dir, "project:a")
			seedSharedCurator(t, dir, "project:a", 1, 10)
			seedSharedCurator(t, dir, "project:b", 11, 20)
			through := 20
			if row.name == "key beyond through" {
				seedSharedCurator(t, dir, "project:a", 21, 160)
				seedSharedCurator(t, dir, "project:future", 161, 161)
				through = 160
			}
			accepted := sharedCuratorDigest(through, "project:a", "project:b")
			bad := accepted
			switch row.name {
			case "missing type Projects":
				bad += "\n## untagged (1)\n- When: A result changes.\n- Don't: Drop it.\n- Fix: Retain it.\n"
			case "empty Projects":
				bad = sharedCuratorDigest(through, "")
			case "missing batch key":
				bad = sharedCuratorDigest(through, "project:a")
			case "unknown key":
				bad = sharedCuratorDigest(through, "project:a", "project:b", "project:absent")
			case "key beyond through":
				bad = sharedCuratorDigest(through, "project:a", "project:b", "project:future")
			}
			f.provider.set("T-1/curator", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					requireText(t, req.Items[0].Text, "Material: shared-implementer", "project:a/L1.0", "project:b/L20.0")
					return digestReply(bad), nil
				}
				if n > 1 {
					return codex.Response{}, fmt.Errorf("corrected digest rejected again")
				}
				out := req.Items[len(req.Items)-1].Output
				requireText(t, out, "submit_digest rejected:", row.key, "Fix it and call submit_digest again.")
				if _, err := os.Stat(filepath.Join(dir, "digest.md")); !os.IsNotExist(err) {
					t.Errorf("rejected digest was published: %v", err)
				}
				return digestReply(accepted), nil
			})
			f.e.lessonsDue()
			f.tick()
			waitCurator(t, f)
			assertSharedCuratorRun(t, f, 1, "succeeded", "shared-implementer", through)
			if f.provider.count("T-1/curator") != 2 || sharedPairFile(t, dir, "digest.md") != accepted {
				t.Fatal("corrected digest did not publish in the same run")
			}
		}))
	}
}

func caseSharedCurateTaskSource(t *testing.T) {
	t.Parallel()
	for _, target := range []string{"G-1/T-1", "invalid", "G-1/absent"} {
		t.Run(target, parallelFixtureBubble(func(t *testing.T) {

			dir := t.TempDir()
			f := newSharedCurator(t, dir, "project:a")
			otherTask := graph.Task{GoalID: "G-2", ID: "T-2", Status: graph.Pending}
			if err := f.db.AddGoal(f.ctx, graph.Goal{ID: "G-2", Title: "Other", Spec: "Other"}, []graph.Task{otherTask}, nil); err != nil {
				t.Fatal(err)
			}
			closed, err := graph.Next(otherTask, graph.Event{Kind: graph.Close, Reason: "digest fixture"})
			if err != nil {
				t.Fatal(err)
			}
			if err := f.db.ApplyTransition(f.ctx, ref(otherTask), closed, f.clock.Now()); err != nil {
				t.Fatal(err)
			}
			if target == "G-1/T-1" {
				seedSharedCurator(t, dir, "project:a", 21, 21)
			} else {
				seedSharedCurator(t, dir, "project:a", 1, 20)
			}
			other := strings.ReplaceAll(sharedPairFile(t, dir, "pairs.md"), "G-1/T-1 attempt", "G-2/T-2 attempt")
			if err := os.WriteFile(filepath.Join(dir, "pairs.md"), []byte(other), 0600); err != nil {
				t.Fatal(err)
			}
			reviewerDir := filepath.Join(dir, "reviewer")
			seedSharedCurator(t, reviewerDir, "project:other", 1, 19)
			seedSharedCurator(t, reviewerDir, "project:a", 20, 20)
			pairs := sharedPairFile(t, reviewerDir, "pairs.md")
			pairs = strings.ReplaceAll(pairs, "G-1/T-1 attempt", target+" attempt")
			if err := os.WriteFile(filepath.Join(reviewerDir, "pairs.md"), []byte(pairs), 0600); err != nil {
				t.Fatal(err)
			}
			f.provider.set("T-1/curator", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				requireText(t, req.Items[0].Text, "Material: shared-reviewer", "Target: G-1/T-1")
				text := sharedCuratorDigest(20, "project:a", "project:other")
				text = strings.ReplaceAll(strings.ReplaceAll(text, "- Don't:", "- Look:"), "- Fix:", "- Where:")
				return digestReply(text), nil
			})
			f.e.lessonsDue()
			f.tick()
			waitCurator(t, f)
			otherRuns, err := f.db.Runs(f.ctx, graph.TaskRef{GoalID: "G-2", ID: "T-2"}, nil)
			if err != nil || len(otherRuns) != 0 {
				t.Fatalf("selected role used the other role's Task: %+v, %v", otherRuns, err)
			}
			if target == "G-1/T-1" {
				assertSharedCuratorRun(t, f, 1, "succeeded", "shared-reviewer", 20)
			} else {
				checkSharedCuratorTaskRefusal(t, f)
			}
		}))
	}
}

func checkSharedCuratorTaskRefusal(t *testing.T, f *fixture) {
	if len(curateRuns(t, f)) != 0 || f.provider.requestCount() != 0 || len(f.e.curateDue) != 0 {
		t.Fatal("invalid selected-role Task was bypassed or retried")
	}
	requireText(t, f.log.String(), "WARN", "curator input unavailable")
	before := f.log.String()
	f.tick()
	f.tick()
	if f.log.String() != before || len(f.e.curateDue) != 0 || f.provider.requestCount() != 0 || len(curateRuns(t, f)) != 0 {
		t.Fatal("invalid shared candidate generated its own retry, warning or run")
	}
}

func checkSyncLockErrorNoNotify(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name string
		err  error
	}{{"file error", nil}, {"canceled error with live context", context.Canceled}, {"deadline error with live context", context.DeadlineExceeded}} {
		t.Run(row.name, parallelFixtureBubble(func(t *testing.T) {

			dir := t.TempDir()
			f := newSharedCurator(t, dir, "project:a")
			seedSharedCurator(t, dir, "project:a", 1, 19)
			if err := os.Mkdir(filepath.Join(dir, "sync.lock"), 0700); err != nil {
				t.Fatal(err)
			}
			calls := 0
			f.e.lockLessons = func(ctx context.Context, path string) (func() error, error) {
				calls++
				if row.err != nil {
					return nil, row.err
				}
				return codex.LockFile(ctx, path)
			}
			f.e.lessonsDue()
			f.tick()
			requireText(t, f.log.String(), "WARN", "curator input unavailable")
			if f.ctx.Err() != nil || calls != 1 || len(f.e.curateDue) != 0 || len(curateRuns(t, f)) != 0 {
				t.Fatalf("live-context lock error: ctx=%v calls=%d due=%d", f.ctx.Err(), calls, len(f.e.curateDue))
			}
			before := f.log.String()
			f.tick()
			f.tick()
			if calls != 1 || f.log.String() != before || len(f.e.curateDue) != 0 || f.provider.requestCount() != 0 {
				t.Fatal("persistent lock failure generated its own retry, warning or request")
			}
			assertSharedCuratorUnlocked(t, dir)
		}))
	}
}

func checkSyncLockCanceledNotify(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecheckSyncLockCanceledNotify)
}

func bubblecheckSyncLockCanceledNotify(t *testing.T) {

	dir := t.TempDir()
	f := newSharedCurator(t, dir, "project:a")
	seedSharedCurator(t, dir, "project:a", 1, 19)
	held, err := codex.LockFile(f.ctx, filepath.Join(dir, "sync.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := held(); err != nil {
			t.Error(err)
		}
	}()
	arrived, abort := make(chan context.Context, 1), make(chan struct{})
	f.e.lockLessons = func(ctx context.Context, path string) (func() error, error) {
		release, acquired, err := codex.TryLockFile(path)
		if err != nil || acquired {
			if acquired {
				err = errors.Join(err, release())
			}
			return nil, fmt.Errorf("expected held sync.lock: acquired=%t: %v", acquired, err)
		}
		arrived <- ctx
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-abort:
			return nil, context.Canceled
		}
	}
	ctx, cancel := context.WithCancel(f.ctx)
	done := make(chan error, 1)
	joined := false
	defer func() {
		cancel()
		close(abort)
		if !joined {
			awaitSignal(t, f.waitCtx, done)
		}
	}()
	f.e.lessonsDue()
	go func() { done <- f.e.Tick(ctx) }()
	requestCtx := awaitSignal(t, f.waitCtx, arrived)
	if requestCtx.Err() != nil {
		t.Fatal("sync.lock request arrived already canceled: ", requestCtx.Err())
	}
	cancel()
	if requestCtx.Err() != context.Canceled {
		t.Fatal("sync.lock wait did not receive the caller's cancellation")
	}
	err = awaitSignal(t, f.waitCtx, done)
	joined = true
	if err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	requireText(t, f.log.String(), "WARN", "curator input unavailable")
	if len(f.e.curateDue) != 1 || len(curateRuns(t, f)) != 0 || f.provider.requestCount() != 0 {
		t.Fatal("canceled lock wait did not retain exactly one notification without a run")
	}
	assertSharedCuratorUnlocked(t, dir)
}

func assertSharedCuratorUnlocked(t *testing.T, dir string) {
	release, acquired, err := codex.TryLockFile(filepath.Join(dir, "curate.lock"))
	if err != nil || !acquired {
		t.Fatalf("failed recheck retained curate.lock: %v", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
}

func badDigest(mode string) string {
	switch mode {
	case "old":
		return digestText("5", "Output")
	case "future":
		return digestText("26", "Output")
	case "run.index":
		return digestText("25.0", "Output")
	case "overflow":
		return digestText(strings.Repeat("9", 100), "Output")
	default:
		return digestText("25", "Output") + "\xff"
	}
}
