package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func scriptMergedReviewFix(t *testing.T, f *fixture) {
	disposition := agent.Disposition{Finding: 1, Action: "rejected", Reason: "Behavior matches the task; only a minor note remains"}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return writeSubmit("changed/file.go", "candidate\n"), nil
		case 1:
			requireText(t, req.Items[len(req.Items)-1].Text, "# Round 2", "# Findings")
			return unchangedSubmit(disposition), nil
		default:
			last := req.Items[len(req.Items)-1].Text
			if strings.Contains(last, "# Findings") {
				t.Error("merged gate round imposed finding obligations")
			}
			requireText(t, requestText(req), "# Round 3", "# Merged tree")
			return unchangedSubmit(), nil
		}
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		requireText(t, req.Items[0].Text, "# Prior findings", "Check behavior", "1. rejected: "+disposition.Reason)
		if n == 1 {
			f.write("external.txt", "new head\n")
			f.gitCmd("add", "external.txt")
			f.gitCmd("commit", "-qm", "Advance after review fix")
			f.gitCmd("update-ref", "refs/heads/goal/g1", "HEAD")
			return response(toolCall("submit_review", map[string]any{
				"verdict": "pass", "findings": []agent.Finding{{Severity: "minor", File: "t1.txt", Summary: "Check behavior", Reason: "Nonblocking note"}}, "summary": "Accept implementation with a minor note", "prior": []agent.PriorFinding{{Finding: 1, Resolved: true, Reason: "Accept implementation"}},
			})), nil
		}
		_, next := mergedFixRecord(t, f)
		requireText(t, req.Items[0].Text, "Nonblocking note", "base_commit: "+next.Base, "Diff: "+next.Base+".."+next.Candidate)
		return passReview(1), nil
	})
}

func seedReviewFixMergedBoundary(t *testing.T, f *fixture) *attemptState {
	_, a := seedTaskImplementRun(t, f, "t1")
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	a.entry = "capture"
	if err := f.e.rounds(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	err := f.e.stage(f.ctx, a, "merge", func() error { return f.e.merge(f.ctx, a) })
	if failure(err) != graph.MergedGateFailed {
		t.Fatalf("merge: %v", err)
	}
	if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestMergedContinueKeepsReviewDispositions(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"live", "merge boundary", "requested", "submitted"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f, g := newMergedFix(t)
			f.e.deps.Limits.MaxFixRounds = 3
			f.deps = f.e.deps
			scriptMergedReviewFix(t, f)
			if mode != "live" {
				a := seedReviewFixMergedBoundary(t, f)
				if mode == "requested" {
					openMergedImplement(t, f, a, true)
				}
				if mode == "submitted" {
					f.e.continueMergedRound(a)
					if err := f.e.stage(f.ctx, a, "implement", func() error { return f.e.implement(f.ctx, a) }); err != nil {
						t.Fatal(err)
					}
				}
				f.e = New(f.deps)
				if err := f.e.Reset(f.ctx); err != nil {
					t.Fatal(err)
				}
				if f.e.continued[taskKey{"g1", "t1"}] == nil {
					t.Fatal(f.log.String())
				}
			}
			f.done()
			_, next := mergedFixRecord(t, f)
			if f.task("t1").Attempt != 1 || f.task("t1").MergedCommit != next.Candidate || len(g.trees) != 1 {
				t.Fatal("review fix did not finish with merged candidate in the same attempt")
			}
			reviews := runsAt(f.runs("t1"), "review")
			if len(reviews) != 3 || reviews[2].Round != 3 {
				t.Fatal("merged round skipped or repeated review")
			}
			if err := checkImplementOrder(f.runs("t1")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
