package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func newCurator(t *testing.T) *fixture {
	f := newFixture(t, oneTask(), nil)
	f.deps.Roles.Curator = Role{Provider: "codex", Model: "curator", ContextTokens: 166667}
	f.e = New(f.deps)
	f.e.reset = true
	// A closed Task is not admitted as an attempt, while its logged pairs
	// remain eligible for a digest. Do not bypass provider admission.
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
		// Descending run ids deliberately differ from recording order.
		id := fmt.Sprintf("L%d.0", 1000-i)
		fmt.Fprintln(&log, id)
		fmt.Fprintf(&pairs, "## %s\n- task: g1/t1 attempt 1\n- file: t1.txt:1\n- finding: finding %d\n- why: missed boundary %d\n- fix: accepted fix %d\n- fixed_in: run %d\n\n", id, i, i, i, 2000+i)
	}
	f.write(".theora/lessons/g1.pairs.md", pairs.String())
	f.write(".theora/lessons/log", log.String())
}

// Existing digest tests explicitly publish a no-change candidate, then tick.
// Ordinary ticks alone must never trigger a digest run.
func mergeCurator(t *testing.T, f *fixture) {
	head := f.head()
	a := &attemptState{task: f.task("t1"), base: head, candidate: head}
	if err := f.e.merge(f.ctx, a); err != nil || a.merged == "" {
		t.Fatalf("merge: %v, merged=%q", err, a.merged)
	}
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
	case <-time.After(30 * time.Second):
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

func TestE2ECurateWritesDigest(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	before := digestText("5", "Old digest marker")
	f.write(".theora/lessons/digest.md", before)
	seedCurator(f, 25)
	f.provider.set("t1/curator", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		packet := req.Items[0].Text
		requireText(t, packet, "New through: 25", before, "## L994.0", "## L975.0", "accepted fix 25")
		if strings.Contains(packet, "## L995.0") {
			t.Error("included already summarized pair")
		}
		return digestReply(digestText("25", "Revised digest")), nil
	})
	checkCurator(t, f)
	waitCurator(t, f)
	if lessonFile(t, f, "digest.md") != digestText("25", "Revised digest") || lessonFile(t, f, "digest-5.md") != before {
		t.Fatal("digest replacement or archive differs")
	}
	runs := curateRuns(t, f)
	if len(runs) != 1 || runs[0].Status != "succeeded" || runs[0].Attempt != 0 || runs[0].GoalID != "g1" || runs[0].TaskID != "t1" || runs[0].Usage.Input != 5 {
		t.Fatalf("curate row: %+v", runs)
	}
	checkCurator(t, f)
	waitCurator(t, f)
	if len(curateRuns(t, f)) != 1 {
		t.Fatal("repeated summarized batch")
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

func TestE2ECurateRejectsBadThrough(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"old", "future", "run.index", "overflow", "invalid UTF-8"} {
		t.Run(mode, func(t *testing.T) {
			f := newCurator(t)
			before := digestText("5", "Current")
			f.write(".theora/lessons/digest.md", before)
			seedCurator(f, 25)
			text := badDigest(mode)
			f.e.deps.Limits.MaxTotalTokens = 6 // One rejection, then exhaust on the next response.
			if mode == "invalid UTF-8" {
				// The provider protocol itself replaces invalid bytes in JSON;
				// exercise the publication validator directly for that boundary.
				if err := f.e.writeDigest(f.ctx, curatorBatch{digest: before, through: 25}, text); err == nil {
					t.Fatal("accepted invalid bytes")
				}
				return
			}
			f.provider.set("t1/curator", func(context.Context, codex.Request, int) (codex.Response, error) { return digestReply(text), nil })
			checkCurator(t, f)
			waitCurator(t, f)
			runs := curateRuns(t, f)
			if len(runs) != 1 || runs[0].Status != "failed" || runs[0].Failure != graph.BudgetExhausted || runs[0].Usage.Input != 10 {
				t.Fatalf("bad output row: %+v", runs)
			}
			if lessonFile(t, f, "digest.md") != before {
				t.Fatal("invalid output replaced digest")
			}
			if _, err := os.Stat(filepath.Join(f.e.lessonsDir(), "digest-5.md")); !os.IsNotExist(err) {
				t.Fatalf("invalid output archived digest: %v", err)
			}
			checkCurator(t, f)
			waitCurator(t, f)
			if len(curateRuns(t, f)) != 2 {
				t.Fatal("next merge did not make failed batch eligible")
			}
		})
	}
}

func TestCuratorKeepsRejectedDigest(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	before := digestText("5", "Current")
	last := digestText("26", "Last rejected content")
	f.write(".theora/lessons/digest.md", before)
	seedCurator(f, 25)
	f.e.deps.Limits.MaxTotalTokens = 12 // Two rejections; the third response exceeds the budget.
	f.provider.set("t1/curator", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n > 0 {
			out := req.Items[len(req.Items)-1].Output
			if !strings.HasPrefix(out, "submit_digest rejected:") || !strings.Contains(out, "must equal input log line 25") {
				t.Errorf("missing validation feedback: %q", out)
			}
		}
		if n == 0 {
			return digestReply(digestText("5", "First rejected content")), nil
		}
		return digestReply(last), nil
	})
	checkCurator(t, f)
	waitCurator(t, f)
	runs := curateRuns(t, f)
	if len(runs) != 1 || runs[0].Status != "failed" || runs[0].Failure != graph.BudgetExhausted || f.provider.count("t1/curator") != 3 {
		t.Fatalf("rejected run: %+v", runs)
	}
	var result struct {
		Digest *struct {
			Content string `json:"content"`
		} `json:"digest"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(runs[0].Result), &result); err != nil {
		t.Fatal(err)
	}
	if result.Digest == nil || result.Digest.Content != last || !strings.Contains(result.Reason, "budget_exhausted") {
		t.Fatalf("lost last rejected content: %+v", result)
	}
	if lessonFile(t, f, "digest.md") != before {
		t.Fatal("published rejected digest")
	}
	if _, err := os.Stat(filepath.Join(f.e.lessonsDir(), "digest-5.md")); !os.IsNotExist(err) {
		t.Fatalf("archived current digest on rejection: %v", err)
	}
}

func TestCuratorCorrectsRejectedDigest(t *testing.T) {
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

func TestE2ENoLessonsGoalCreated(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	before := f.task("t1")
	seedCurator(f, 20)
	checkCurator(t, f)
	waitCurator(t, f)
	goals, err := f.db.Goals(f.ctx)
	if err != nil || len(goals) != 1 || goals[0].ID != "g1" {
		t.Fatalf("created a Goal: %+v %v", goals, err)
	}
	runs := curateRuns(t, f)
	if len(runs) != 1 || runs[0].Status != "succeeded" {
		t.Fatalf("no digest run: %+v", runs)
	}
	task, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"})
	if err != nil || task.Attempt != before.Attempt || task.Status != before.Status || task.BlockedReason != before.BlockedReason {
		t.Fatalf("changed target lifecycle: %+v %v", task, err)
	}
	if f.provider.count("t1/implementer") != 0 || f.provider.count("t1/reviewer") != 0 {
		t.Fatal("digest entered attempt pipeline")
	}
}

// The old Goal-completion trigger is replaced by the 20-pair log threshold.
func TestCuratorGoalAfterGoalDone(t *testing.T) {
	t.Parallel()
	for _, n := range []int{0, 19, 20, 21} {
		t.Run(strconv.Itoa(n), func(t *testing.T) {
			f := newCurator(t)
			seedCurator(f, n)
			checkCurator(t, f)
			waitCurator(t, f)
			want := 0
			if n >= 20 {
				want = 1
			}
			if len(curateRuns(t, f)) != want {
				t.Fatalf("threshold %d", n)
			}
		})
	}
	t.Run("role off", func(t *testing.T) {
		f := newCurator(t)
		seedCurator(f, 20)
		f.e.deps.Roles.Curator = Role{}
		checkCurator(t, f)
		waitCurator(t, f)
		if len(curateRuns(t, f)) != 0 {
			t.Fatal("ran without curator configuration")
		}
	})
}

func TestCuratorWaitsForRunningReview(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	seedCurator(f, 20)
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: 1, Stage: "review", StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	checkCurator(t, f)
	waitCurator(t, f)
	if len(curateRuns(t, f)) != 1 {
		t.Fatal("accepted pairs waited on unrelated running review")
	}
	if err := f.db.FinishRun(f.ctx, id, "succeeded", "", `{"findings":[]}`, store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestCuratorSpecCutsAtFindingLimit(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	seedCurator(f, 64)
	f.provider.set("t1/curator", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		packet := req.Items[0].Text
		if strings.Count(packet, "- fixed_in:") != 64 {
			t.Error("dropped input pairs")
		}
		requireText(t, packet, "New through: 64", "## L936.0")
		text := digestText("64", "")
		text += strings.Repeat("가", 30000-utf8.RuneCountInString(text))
		return digestReply(text), nil
	})
	checkCurator(t, f)
	waitCurator(t, f)
	if utf8.RuneCountInString(lessonFile(t, f, "digest.md")) != 30000 || curateRuns(t, f)[0].Status != "succeeded" {
		t.Fatal("rejected large digest")
	}
}

func TestCuratorSpecMarksReceivedLessons(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	seedCurator(f, 20)
	f.provider.set("t1/curator", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Items[0].Text, "- why: missed boundary 1", "- fix: accepted fix 1", "- fixed_in: run 2020")
		if strings.Contains(req.Items[0].Text, "받은 교훈:") {
			t.Error("old finding enrichment remains")
		}
		return digestReply(digestText("20", "Output")), nil
	})
	checkCurator(t, f)
	waitCurator(t, f)
}

func TestE2ECurateStartsOnlyAfterMerge(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	seedCurator(f, 20)
	for range 5 {
		f.tick()
	}
	if len(curateRuns(t, f)) != 0 || f.provider.count("t1/curator") != 0 {
		t.Fatal("curate started before a merge")
	}
	// Drive prepare, implement, gate, review and publication, without findings.
	// Even a merge recording zero new pairs must send a notice.
	f.transition("t1", graph.Event{Kind: graph.Retry, AllDependenciesDone: true})
	f.done()
	waitCurator(t, f)
	for range 5 {
		f.tick()
	}
	runs := curateRuns(t, f)
	if len(runs) != 1 || runs[0].Status != "succeeded" || f.provider.count("t1/curator") != 1 {
		t.Fatalf("merge did not start exactly one curate: %+v", runs)
	}
	if lessonFile(t, f, "digest.md") != digestText("20", "New digest") {
		t.Fatal("merged batch not published")
	}
}

func TestCurateNoticeKeptWhileMergeHeld(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	seedCurator(f, 20)
	f.e.deps.Limits.MaxTotalTokens = 6
	f.provider.set("t1/curator", func(context.Context, codex.Request, int) (codex.Response, error) {
		return digestReply(digestText("21", "Rejected")), nil
	})
	mergeCurator(t, f)
	// Coalescing must not block a second merge before the next tick.
	mergeCurator(t, f)
	f.e.mergeMu.Lock()
	err := f.e.Tick(f.ctx)
	f.e.mergeMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if len(curateRuns(t, f)) != 0 || len(f.e.curateDue) != 1 {
		t.Fatal("busy merge consumed the notice or started a run")
	}
	f.tick()
	waitCurator(t, f)
	for range 5 {
		f.tick()
	}
	runs := curateRuns(t, f)
	if len(runs) != 1 || runs[0].Status != "failed" || runs[0].Failure != graph.BudgetExhausted || len(f.e.curateDue) != 0 {
		t.Fatalf("notice retried after starting: %+v", runs)
	}
}

func TestE2ECurateFailureIsNotRetried(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	seedCurator(f, 20)
	before := digestText("0", "Current")
	f.write(".theora/lessons/digest.md", before)
	// Keep reported input below the context-compaction threshold while making
	// two uncorrected submissions exhaust the run's token budget.
	f.e.deps.Roles.Curator.ContextTokens = 10000000
	reject := func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n%2 == 1 && !strings.HasPrefix(req.Items[len(req.Items)-1].Output, "submit_digest rejected:") {
			t.Error("curator did not receive rejection")
		}
		r := digestReply(digestText("0", "Still wrong"))
		r.Usage.Input = f.deps.Limits.MaxTotalTokens/2 + 1
		return r, nil
	}
	f.provider.set("t1/curator", reject)
	f.transition("t1", graph.Event{Kind: graph.Retry, AllDependenciesDone: true})
	f.done()
	waitCurator(t, f)
	for range 10 {
		f.clock.advance(time.Hour)
		f.tick()
	}
	runs := curateRuns(t, f)
	if len(runs) != 1 || runs[0].Status != "failed" || runs[0].Failure != graph.BudgetExhausted || f.provider.count("t1/curator") != 2 {
		t.Fatalf("failed curate retried: %+v", runs)
	}
	// A second Task fixes a review finding, publishes, and records a fresh pair.
	if err := f.db.AddGoal(f.ctx, graph.Goal{ID: "g2", Title: "Next", Spec: "Next", Issue: 10}, []graph.Task{{GoalID: "g2", ID: "t2", Title: "Next", Spec: "Next", Status: graph.Pending, Touches: []string{"t2.txt"}}}, nil); err != nil {
		t.Fatal(err)
	}
	f.provider.set("t2/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		return passReview(1), nil
	})
	f.provider.set("t2/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t2.txt", "first\n"), nil
		}
		return response(toolCall("write_file", map[string]any{"path": "t2.txt", "content": "fixed\n"}), toolCall("submit", map[string]any{"summary": "Fixed", "tests_run": []string{"fixture gate"}, "dispositions": []map[string]any{{"finding": 1, "action": "fixed", "reason": "Corrected boundary"}}})), nil
	})
	f.provider.set("t2/curator", reject)
	f.until(func() bool {
		task, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: "g2", ID: "t2"})
		if err != nil {
			t.Fatal(err)
		}
		return task.Status == graph.Done
	})
	waitCurator(t, f)
	for range 5 {
		f.tick()
	}
	next, err := f.db.Runs(f.ctx, graph.TaskRef{GoalID: "g2", ID: "t2"}, nil)
	next = runsAt(next, "curate")
	if err != nil || len(next) != 1 || next[0].Failure != graph.BudgetExhausted || f.provider.count("t2/curator") != 2 || len(curateRuns(t, f)) != 1 {
		t.Fatalf("next merge did not start one new curate: %+v, %v", next, err)
	}
	if lines := strings.Count(lessonFile(t, f, "log"), "\n"); lines != 21 {
		t.Fatalf("next merge did not record a fresh pair: %d", lines)
	}
	if lessonFile(t, f, "digest.md") != before {
		t.Fatal("rejected digest was published")
	}
}

func TestCurateNoticeDiscardedWhenIneligible(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"role off", "backoff", "short batch", "input error"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newCurator(t)
			seedCurator(f, 20)
			role := f.e.deps.Roles.Curator
			switch mode {
			case "role off":
				f.e.deps.Roles.Curator = Role{}
			case "backoff":
				f.e.startAfter = f.clock.Now().Add(time.Hour)
			case "short batch":
				seedCurator(f, 19)
			case "input error":
				f.write(".theora/lessons/g1.pairs.md", "")
			}
			checkCurator(t, f)
			if len(curateRuns(t, f)) != 0 || len(f.e.curateDue) != 0 {
				t.Fatal("ineligible notice was not discarded")
			}
			seedCurator(f, 20)
			f.e.deps.Roles.Curator = role
			f.e.startAfter = f.clock.Now()
			for range 5 {
				f.tick()
			}
			if len(curateRuns(t, f)) != 0 {
				t.Fatal("discarded notice was retried after condition cleared")
			}
			checkCurator(t, f)
			waitCurator(t, f)
			if runs := curateRuns(t, f); len(runs) != 1 || runs[0].Status != "succeeded" {
				t.Fatalf("next merge did not start curate: %+v", runs)
			}
		})
	}
}

func TestCuratorStartsAfterFinishedBatches(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	seedCurator(f, 20)
	checkCurator(t, f)
	waitCurator(t, f)
	seedCurator(f, 39)
	checkCurator(t, f)
	waitCurator(t, f)
	if len(curateRuns(t, f)) != 1 {
		t.Fatal("ran with only 19 new pairs")
	}
	seedCurator(f, 40)
	checkCurator(t, f)
	waitCurator(t, f)
	if len(curateRuns(t, f)) != 2 || lessonFile(t, f, "digest-20.md") != digestText("20", "New digest") {
		t.Fatal("next edition did not retain previous one")
	}
}
