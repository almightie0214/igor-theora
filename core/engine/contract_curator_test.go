package engine

import (
	"context"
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
