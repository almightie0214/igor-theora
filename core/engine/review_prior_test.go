package engine

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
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
