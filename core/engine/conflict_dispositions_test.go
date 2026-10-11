package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func scriptCaptureReviewFix(t *testing.T, f *fixture, markers bool, disposition agent.Disposition) {
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "first\n"), nil
		}
		if n == 1 {
			requireText(t, req.Items[len(req.Items)-1].Text, "# Round 2", "# Findings")
			body := "fixed behavior\n"
			if markers {
				body = "<<<<<<< candidate\nfixed\n=======\nupstream\n>>>>>>> head\n"
			} else {
				moveSyncHead(f, "t1.txt", "upstream\n")
			}
			return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": body}), toolCall("submit", map[string]any{
				"summary": "Address review finding", "tests_run": []string{"fixture"}, "dispositions": []agent.Disposition{disposition},
			})), nil
		}
		last := req.Items[len(req.Items)-1].Text
		if strings.Contains(last, "# Findings") {
			t.Error("conflict round imposed finding obligations")
		}
		heading := "# Merge conflict"
		if markers {
			heading = "# Conflict markers left"
		}
		requireText(t, requestText(req), "# Round 3", heading)
		return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "combined\n"}), toolCall("submit", map[string]any{
			"summary": "Resolve conflict", "tests_run": []string{"fixture"}, "dispositions": []agent.Disposition{},
		})), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		requireText(t, req.Items[0].Text, "# Prior findings", "Check behavior", "Needs evidence", "1. fixed: "+disposition.Reason)
		return passReview(1), nil
	})
}

func seedCaptureReviewRejection(t *testing.T, f *fixture) *attemptState {
	_, a := seedTaskImplementRun(t, f, "t1")
	a.stage = "implement"
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	a.entry = "capture"
	err := f.e.roundStages(f.ctx, a)
	if failure(err) != graph.ReviewRejected {
		t.Fatalf("review: %v", err)
	}
	if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
		t.Fatal(err)
	}
	a.round, a.fromReview = 2, true
	a.feedback = agent.BuildRoundMessage(2, "", a.findings)
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	return a
}

func seedCaptureReviewConflict(t *testing.T, f *fixture, a *attemptState, markers bool) {
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) })
	want := graph.MergeConflict
	if markers {
		want = graph.ConflictUnresolved
	}
	if failure(err) != want {
		t.Fatalf("capture: %v", err)
	}
	if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
		t.Fatal(err)
	}
}

func restartCaptureConflict(t *testing.T, f *fixture, a *attemptState, mode string) *attemptState {
	if mode != "boundary" {
		f.e.continueConflictRound(a)
	}
	if mode == "requested" {
		if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
			t.Fatal(err)
		}
		if err := f.e.moveConflictTree(f.ctx, a); err != nil {
			t.Fatal(err)
		}
		syncRequest(t, f, a)
	}
	if mode == "submitted" {
		if err := f.e.stage(f.ctx, a, "implement", func() error { return f.e.implement(f.ctx, a) }); err != nil {
			t.Fatal(err)
		}
	}
	if mode != "live" {
		return restartSync(t, f)
	}
	return a
}

func TestCaptureConflictKeepsReviewDispositions(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"head_sync", "markers"} {
		t.Run(kind, func(t *testing.T) {
			for _, mode := range []string{"live", "boundary", "requested", "submitted"} {
				t.Run(mode, func(t *testing.T) {
					t.Parallel()
					f, g := syncFixture(t)
					disposition := agent.Disposition{Finding: 1, Action: "fixed", Reason: "Corrected behavior and verified the regression"}
					scriptCaptureReviewFix(t, f, kind == "markers", disposition)
					a := seedCaptureReviewRejection(t, f)
					seedCaptureReviewConflict(t, f, a, kind == "markers")
					a = restartCaptureConflict(t, f, a, mode)
					if len(a.reviewDispositions) != 1 || a.reviewDispositions[0] != disposition {
						t.Fatalf("finding response lost: %+v", a.reviewDispositions)
					}
					out := f.e.runAttempt(f.ctx, a, false)
					if out.err != nil || out.event.Commit == "" || len(g.trees) != 0 {
						t.Fatalf("completion: %+v", out)
					}
					reviews := runsAt(f.runs("t1"), "review")
					if len(reviews) != 2 || reviews[1].Round != 3 || f.task("t1").Attempt != 1 {
						t.Fatal("review fix did not finish in the same attempt")
					}
					if len(a.submit.Dispositions) != 0 {
						t.Fatal("conflict submit must have empty dispositions")
					}
					if err := checkImplementOrder(f.runs("t1")); err != nil {
						t.Fatal(err)
					}
				})
			}
		})
	}
}
