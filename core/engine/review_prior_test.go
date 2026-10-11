package engine

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/release"
)

func TestE2EReviewPriorStoredInRun(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxFixRounds = 3
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "initial\n"), nil
		}
		return unchangedSubmit(agent.Disposition{Finding: 1, Action: "fixed", Reason: "Changed behavior"}), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return rejectReview(), nil
		case 1:
			requireText(t, req.Items[0].Text, "# Prior findings", "`prior`", "`reraises`")
			return response(toolCall("submit_review", map[string]any{"verdict": "pass", "findings": []any{}, "summary": "Missing prior"})), nil // Must not end this run.
		case 2:
			requireText(t, landRequestText(req), "submit_review rejected", "prior must cover")
			return rejectReview(1), nil
		default:
			return passReview(1), nil
		}
	})
	f.done()
	reviews := runsAt(f.runs("t1"), "review")
	if len(reviews) != 3 || f.provider.count("t1/reviewer") != 4 {
		t.Fatalf("reviews=%+v calls=%d", reviews, f.provider.count("t1/reviewer"))
	}
	var value agent.Review
	if err := json.Unmarshal([]byte(reviews[1].Result), &value); err != nil {
		t.Fatal(err)
	}
	if len(value.Prior) != 1 || value.Prior[0].Finding != 1 || value.Prior[0].Resolved || value.Prior[0].Reason != "Still needs evidence" || len(value.Findings) != 1 || value.Findings[0].Reraises != 1 {
		t.Fatalf("stored review: %s", reviews[1].Result)
	}
	if err := json.Unmarshal([]byte(reviews[2].Result), &value); err != nil {
		t.Fatal(err)
	}
	if len(value.Prior) != 1 || !value.Prior[0].Resolved || value.Prior[0].Reason != "Verified diff" {
		t.Fatalf("stored resolution: %s", reviews[2].Result)
	}
}

func TestE2ELandReviewPriorAcrossSkippedPass(t *testing.T) {
	t.Parallel()
	landPriorAcrossSkippedPass(t, false)
}

func TestE2ELandReviewPriorAcrossSameRunRetry(t *testing.T) {
	t.Parallel()
	landPriorAcrossSkippedPass(t, true)
}

func landPriorAcrossSkippedPass(t *testing.T, sameRun bool) {
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	enableRelease(f)
	main := f.base
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			if sameRun {
				main = moveRemoteMain(f, "external.txt")
			}
			// Reject pushes but keep main fetchable; the first rejection in the
			// same-run case sees changed main and triggers sync plus review omission.
			f.gitCmd("--git-dir="+f.fixtureRemote, "config", "receive.hideRefs", "refs/heads/main")
			findings := []agent.Finding{{Severity: "minor", File: "t1.txt", Summary: "First minor issue", Reason: "First evidence"}, {Severity: "minor", File: "t1.txt", Summary: "Second minor issue", Reason: "Second evidence"}}
			return response(toolCall("submit_review", map[string]any{"verdict": "pass", "findings": findings, "prior": []any{}, "summary": "Pass with minor findings"})), nil
		case 1:
			requireText(t, req.Items[0].Text, "# Prior findings", "1. [minor]", "2. [minor]", "First minor issue", "Second minor issue")
			return passReview(), nil // Spec must reject zero prior entries.
		case 2:
			requireText(t, landRequestText(req), "submit_review rejected", "prior must cover")
			return passReview(1), nil // Spec must also reject just one entry.
		case 3:
			requireText(t, landRequestText(req), "submit_review rejected", "prior must cover")
			return passReview(1, 2), nil
		default:
			t.Errorf("unexpected landing review %d", n)
			return passReview(1, 2), nil
		}
	})
	land := func(task string) {
		target := release.Target{Task: f.task(task), Head: f.gitCmd("rev-parse", "goal/g1")}
		if err := f.e.releaser().Release(f.ctx, target, func(int64) {}); err != nil {
			t.Fatal(err)
		}
	}
	land("t1")
	land("t1") // No Task changes: this pass must not replace the actual review.
	checkSkippedLandHistory(t, f, sameRun)
	// A gate failure creates a non-sync fix, making Goal review necessary again.
	taskGate := f.e.deps.Gate
	f.e.deps.Gate = oneLandFailure{}
	land("t1")
	if value := releaseValue(t, releaseRuns(f)[2]); value.AddedTask != "fix-1" || value.ReviewSkipped {
		t.Fatal("missing gate fix", value)
	}
	f.e.deps.Hosting = nil // Finish the fix Task without admitting a land worker.
	f.e.deps.Gate = taskGate
	f.provider.set("fix-1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return writeSubmit("t1.txt", "gate fix\n"), nil
	})
	prepareRelease(f)
	enableRelease(f)
	land("fix-1")
	third := runsAt(f.runs("fix-1"), "land")[0]
	value := releaseValue(t, third)
	if third.Status != "failed" || value.ReviewSkipped || len(value.Prior) != 2 || !value.Prior[0].Resolved || !value.Prior[1].Resolved || f.provider.count("/reviewer") != 4 {
		t.Fatal("prior findings lost after skipped review", third)
	}
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil || goal.LandedCommit != "" || f.gitCmd("--git-dir="+f.fixtureRemote, "rev-parse", "main") != main {
		t.Fatal("failed pushes unexpectedly landed Goal", goal, err)
	}
}

func checkSkippedLandHistory(t *testing.T, f *fixture, sameRun bool) {
	rows := releaseRuns(f)
	if len(rows) != 2 {
		t.Fatalf("expected two failed land attempts: %+v", rows)
	}
	first := releaseValue(t, rows[0])
	if rows[0].Status != "failed" || first.Verdict == nil || *first.Verdict != "pass" || first.LastReview == nil || len(first.LastReview.Findings) != 2 || first.ReviewSkipped != sameRun {
		t.Fatal("did not retain actual pass before failed push", rows[0])
	}
	if sameRun {
		checkSameRunReviewRetry(t, f, rows[0].ID)
	}
	second := releaseValue(t, rows[1])
	if rows[1].Status != "failed" || second.Verdict == nil || *second.Verdict != "pass" || len(second.Findings) != 0 || !second.ReviewSkipped || f.provider.count("/reviewer") != 1 {
		t.Fatal("did not store skipped pass after failed push", rows[1])
	}
}

func checkSameRunReviewRetry(t *testing.T, f *fixture, id int64) {
	events, err := f.db.Events(f.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	steps := map[string]int{}
	failedPushes := 0
	for _, event := range events {
		var record struct {
			Step string   `json:"land_step"`
			Argv []string `json:"argv"`
			Exit int      `json:"exit_code"`
		}
		if err := json.Unmarshal([]byte(event.Payload), &record); err != nil {
			t.Fatal(err)
		}
		steps[record.Step]++
		if len(record.Argv) == 5 && record.Argv[1] == "push" && record.Exit != 0 {
			failedPushes++
		}
	}
	if steps["sync"] != 2 || steps["gate"] != 2 || steps["review"] != 1 || failedPushes != 2 {
		t.Fatalf("same-run retry missing: steps=%v failed pushes=%d", steps, failedPushes)
	}
}

func TestE2ELandReviewPriorStored(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	f.provider.set("fix-1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return pairSubmit("t1.txt", "fix landing\n", []agent.Disposition{{Finding: 1, Action: "fixed", Reason: "Fixed first"}, {Finding: 2, Action: "fixed", Reason: "Fixed second"}}), nil
	})
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return pairReview([]agent.Finding{{Severity: "blocking", File: "t1.txt", Summary: "First issue", Reason: "First evidence"}, {Severity: "blocking", File: "t1.txt", Summary: "Second issue", Reason: "Second evidence"}}), nil
		case 1:
			requireText(t, req.Items[0].Text, "# Prior findings", "1. [blocking]", "2. [blocking]", "`prior`", "`reraises`")
			return response(toolCall("submit_review", map[string]any{"verdict": "pass", "findings": []any{}, "summary": "Missing prior"})), nil
		case 2:
			requireText(t, landRequestText(req), "submit_review rejected", "prior must cover")
			return passReview(), nil // Empty array would be accepted with a zero count.
		case 3:
			requireText(t, req.Items[len(req.Items)-1].Output, "prior must cover")
			return passReview(1), nil // One item would be accepted with a count of one.
		case 4:
			// Both refusals establish that the actual Spec count is two, after
			// crossing the engine adapter; production never parses packet numbers.
			requireText(t, req.Items[len(req.Items)-1].Output, "prior must cover")
			return pairReview([]agent.Finding{{Severity: "blocking", File: "t1.txt", Summary: "Second issue", Reason: "Still open", Reraises: 2}}, agent.PriorFinding{Finding: 1, Resolved: true, Reason: "Verified first"}, agent.PriorFinding{Finding: 2, Resolved: false, Reason: "Second remains"}), nil
		default:
			t.Errorf("unexpected landing review %d", n)
			return passReview(1, 2), nil
		}
	})
	enableRelease(f)
	first := landOnce(f)
	if releaseValue(t, first).AddedTask != "fix-1" {
		t.Fatal(first.Result)
	}
	f.until(func() bool {
		rows := runsAt(f.runs("fix-1"), "land")
		return len(rows) > 0 && rows[0].Status != "running"
	})
	rows := runsAt(f.runs("fix-1"), "land")
	value := releaseValue(t, rows[0])
	if f.provider.count("/reviewer") != 5 || len(value.Prior) != 2 || value.Prior[0].Finding != 1 || !value.Prior[0].Resolved || value.Prior[0].Reason != "Verified first" || value.Prior[1].Finding != 2 || value.Prior[1].Resolved || value.Prior[1].Reason != "Second remains" || len(value.Findings) != 1 || value.Findings[0].Reraises != 2 || value.AddedTask != "fix-2" {
		t.Fatalf("landing result: %s", rows[0].Result)
	}
	if f.task("fix-1").Status != graph.Done {
		t.Fatal("landing review did not follow the generated fix Task")
	}
}
