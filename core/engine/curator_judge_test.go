package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
)

// Candidate classification is removed; even a configured judge sees no calls.
func TestCuratorSpecShowsCandidateTypes(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	seedCurator(f, 20)
	j := &testJudge{}
	f.e.deps.Judge = j
	f.e.deps.JudgeSettings = &config.Judge{Model: "test-jev"}
	checkCurator(t, f)
	waitCurator(t, f)
	runs := curateRuns(t, f)
	if len(runs) != 1 || runs[0].Status != "succeeded" {
		t.Fatalf("curator did not complete: %+v", runs)
	}
	if j.calls != 0 {
		t.Fatal("curator used Jev candidates")
	}
	totals, err := f.db.JudgeUsageBy(f.ctx, "g1")
	if err != nil || len(totals) != 0 {
		t.Fatalf("curator judge usage: %+v %v", totals, err)
	}
}

func awaitCuratorSignal(t *testing.T, signal <-chan struct{}) {
	select {
	case <-signal:
	case <-time.After(30 * time.Second):
		t.Fatal("curator signal timed out")
	}
}

// Blocking the digest model does not block another Task or start a second run.
func TestCuratorJudgeOutsideTick(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"reply", "timeout", "stop", "new pairs"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()

			f := newCurator(t)
			seedCurator(f, 20)
			before := digestText("0", "Current")
			f.write(".theora/lessons/digest.md", before)
			entered, answer := make(chan struct{}), make(chan struct{})
			f.provider.set("t1/curator", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
				close(entered)
				requireText(t, req.Items[0].Text, "New through: 20")
				select {
				case <-answer:
					return digestReply(digestText("20", "Output")), nil
				case <-ctx.Done():
					return codex.Response{}, ctx.Err()
				}
			})
			checkCurator(t, f)
			awaitCuratorSignal(t, entered)
			f.e.mu.Lock()
			original := f.e.curator
			f.e.mu.Unlock()
			f.transition("t1", graph.Event{Kind: graph.Retry, AllDependenciesDone: true})
			f.done()
			f.e.mu.Lock()
			same := f.e.curator == original
			f.e.mu.Unlock()
			if !same || len(curateRuns(t, f)) != 1 {
				t.Fatal("parallel curator runs or Task stalled")
			}
			switch mode {
			case "timeout":
				f.clock.advance(2*time.Hour + time.Second)
			case "stop":
				if err := f.e.stop(context.Background()); err != nil {
					t.Fatal(err)
				}
			case "new pairs":
				seedCurator(f, 21)
				close(answer)
			default:
				close(answer)
			}
			if mode != "stop" {
				waitCurator(t, f)
			}
			checkCuratorOutcome(t, f, mode, before)
		})
	}
}

func checkCuratorOutcome(t *testing.T, f *fixture, mode, before string) {
	runs := curateRuns(t, f)
	if len(runs) != 1 {
		t.Fatalf("rows: %+v", runs)
	}
	if mode == "stop" || mode == "timeout" {
		want := graph.BudgetExhausted
		if mode == "stop" {
			want = graph.Interrupted
		}
		if runs[0].Failure != want || lessonFile(t, f, "digest.md") != before {
			t.Fatalf("cancelled digest: %+v", runs)
		}
	} else if runs[0].Status != "succeeded" || lessonFile(t, f, "digest.md") != digestText("20", "Output") {
		t.Fatalf("snapshot output: %+v", runs)
	}
}

func TestCuratorStageUsesCuratorRole(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	seedCurator(f, 20)
	f.provider.set("t1/curator", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if req.Provider != "codex" || req.Model != "curator" || len(req.Tools) != 1 || req.Tools[0].Name != "submit_digest" || !strings.Contains(req.Instructions, "Summarize accepted pairs") || strings.Contains(req.Instructions, "# Lessons") || strings.Contains(req.Items[0].Text, "# Relevant files") {
			t.Errorf("wrong curator request: %+v", req)
		}
		return digestReply(digestText("20", "Output")), nil
	})
	checkCurator(t, f)
	waitCurator(t, f)
	if f.provider.count("t1/curator") != 1 || f.provider.count("t1/reviewer") != 0 {
		t.Fatal("wrong role lifecycle")
	}
	events, err := f.db.Events(f.ctx, curateRuns(t, f)[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, event := range events {
		kinds = append(kinds, event.Kind)
	}
	if strings.Join(kinds, ",") != "model_request,model_response,tool_call,tool_result" {
		t.Fatalf("missing digest events: %v", kinds)
	}
}

func TestCuratorJudgeOffMidBatch(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	seedCurator(f, 20)
	j := &testJudge{}
	f.e.deps.Judge = j
	f.e.deps.JudgeSettings = &config.Judge{Model: "test-jev"}
	checkCurator(t, f)
	waitCurator(t, f)
	runs := curateRuns(t, f)
	if strings.Contains(f.log.String(), "candidate types") || len(runs) != 1 || runs[0].Status != "succeeded" {
		t.Fatal("obsolete judge-dependent run")
	}
	if j.calls != 0 {
		t.Fatal("curator used Jev candidates")
	}
	totals, err := f.db.JudgeUsageBy(f.ctx, "g1")
	if err != nil || len(totals) != 0 {
		t.Fatalf("curator judge usage: %+v %v", totals, err)
	}
}

func TestCuratorPublicationFailureKeepsDigest(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	seedCurator(f, 20)
	before := digestText("0", "Current")
	f.write(".theora/lessons/digest.md", before)
	if err := os.Mkdir(filepath.Join(f.e.lessonsDir(), "digest-0.md"), 0700); err != nil {
		t.Fatal(err)
	}
	checkCurator(t, f)
	waitCurator(t, f)
	if curateRuns(t, f)[0].Status != "failed" || lessonFile(t, f, "digest.md") != before {
		t.Fatal("publication failure lost current edition")
	}
	entries, err := os.ReadDir(f.e.lessonsDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Fatal("left staged output")
		}
	}
}

func TestCuratorMissingPairDoesNotAdvance(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	seedCurator(f, 20)
	f.write(".theora/lessons/g1.pairs.md", "")
	checkCurator(t, f)
	waitCurator(t, f)
	if len(curateRuns(t, f)) != 0 || !strings.Contains(f.log.String(), "logged pair") {
		t.Fatal("advanced past missing input")
	}
}
