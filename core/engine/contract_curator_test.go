package engine

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"strings"
	"testing"
)

func newCurator(t *testing.T) *fixture {
	f := newFixture(t, oneTask(), nil)
	f.deps.Roles.Curator = Role{Provider: "codex", Model: "curator", ContextTokens: 166667}
	f.e = New(f.deps)
	f.e.reset = true

	f.transition("t1", graph.Event{Kind: graph.Close, Reason: "digest fixture"})
	f.provider.set("t1/curator", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		line := packetValue(req.Items[0].Text, "New through: ")
		n, _, _ := strings.Cut(line, " ")
		return digestReply(digestText(n, "New digest")), nil
	})
	f.write(".theora/roles/curator/agent.md", strings.Repeat("Summarize accepted pairs into the local digest. ", 100))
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
		fmt.Fprintf(&pairs, "## %s\n- task: g1/t1 attempt 1\n- file: t1.txt:1\n- finding: finding %d\n- why: missed boundary %d\n- fix: accepted fix %d\n- fixed_in: run %d\n\n", id, i, i, i, 2000+i)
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
	runs, err := f.db.Runs(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return runsAt(runs, "curate")
}

func caseCuratorCorrectsRejectedDigest(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"old", "future", "run.index", "overflow"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newCurator(t)
			before := digestText("5", "Current")
			accepted := digestText("25", "Corrected content")
			f.write(".theora/lessons/digest.md", before)
			seedCurator(f, 25)
			f.provider.set("t1/curator", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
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
			if len(runs) != 1 || runs[0].Status != "succeeded" || f.provider.count("t1/curator") != 2 || lessonFile(t, f, "digest.md") != accepted || lessonFile(t, f, "digest-5.md") != before {
				t.Fatalf("corrected digest not published: %+v", runs)
			}
		})
	}
}

func mergeCurator(t *testing.T, f *fixture) {
	head := f.head()
	a := &attemptState{task: f.task("t1"), base: head, candidate: head}
	if err := f.e.merge(f.ctx, a); err != nil || a.merged == "" {
		t.Fatalf("merge: %v, merged=%q", err, a.merged)
	}
}

func checkReviewerBatches(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"R", "D"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			f := newCurator(t)
			seedImplementerLessons(f)
			before := digestText("0", "Current reviewer digest")
			f.write(".theora/lessons/reviewer/digest.md", before)
			f.provider.set("t1/curator", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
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
			if len(runsAt(f.runs("t1"), "merge")) != 0 || f.head() != f.base {
				t.Fatal("reviewer batches required a Task merge")
			}
		})
	}
	for _, outcome := range []string{"succeeded", "failed", "interrupted"} {
		t.Run(outcome, func(t *testing.T) { checkCuratorAlternation(t, outcome) })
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
		text := fmt.Sprintf("## %s\n- task: g1/t1\n- missed_by: 7\n%s\n- summary: Missed defect\n\n", id, files)
		if err := f.e.appendReviewerLesson(id, text, pairs); err != nil {
			f.t.Fatal(err)
		}
	}
}

func checkCuratorAlternation(t *testing.T, outcome string) {
	t.Parallel()
	f := newCurator(t)
	seedCurator(f, 20)
	appendReviewerBatch(f, "D", 1, 20)
	entered := make(chan struct{}, 1)
	f.provider.set("t1/curator", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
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
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			f := newCurator(t)
			seedCurator(f, 20)
			host := &testSwitch{}
			f.e.deps.Switch = host
			switch state {
			case "building":
				f.e.building = &buildJob{done: make(chan buildOutcome, 1)}
			case "switching":
				f.e.switching = &buildReady{since: f.clock.Now()}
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
		})
	}
	t.Run("merge starts build before curate", checkCuratorMergeBuild)
	t.Run("running curator permits switch", checkCuratorSwitch)
}

func checkCuratorMergeBuild(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	enableBuild(f)
	f.e.reset = true
	if err := f.e.initRebuild(f.ctx); err != nil {
		t.Fatal(err)
	}
	candidate := f.commit(map[string]string{"core/change.go": "new source\n"})
	seedCurator(f, 20)
	a := &attemptState{task: f.task("t1"), base: f.base, candidate: candidate}
	a.task.Attempt = 1
	if err := f.e.stage(f.ctx, a, "merge", func() error { return f.e.merge(f.ctx, a) }); err != nil || a.merged != candidate {
		t.Fatalf("merge source change: merged=%s error=%v", a.merged, err)
	}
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

func checkCuratorSwitch(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	seedCurator(f, 20)
	entered, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	f.provider.set("t1/curator", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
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
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			f := newCurator(t)
			seedCurator(f, 20)
			before := 0
			if state == "interrupted" {
				entered := make(chan struct{})
				f.provider.set("t1/curator", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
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
		})
	}
}

func caseCuratorSkipsFailedBatch(t *testing.T) {
	t.Parallel()
	t.Run("per-material failed batch", checkCuratorFailedMaterial)
	t.Run("old note without through", func(t *testing.T) {
		t.Parallel()
		f := newCurator(t)
		seedCurator(f, 20)
		run, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Stage: "curate", StartedAt: f.clock.Now()})
		if err != nil {
			t.Fatal(err)
		}
		if err := f.db.AppendEvent(f.ctx, run, "note", `{"material":"implementer"}`, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
		if err := f.db.FinishRun(f.ctx, run, "failed", graph.NoSubmit, "", store.Usage{}, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
		f.e = New(f.deps)
		f.tick()
		waitCurator(t, f)
		assertCuratorRun(t, f, 2, "succeeded", "implementer", 20)
	})
}

func checkCuratorFailedMaterial(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	seedCurator(f, 20)
	appendReviewerBatch(f, "D", 1, 20)
	f.provider.set("t1/curator", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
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
