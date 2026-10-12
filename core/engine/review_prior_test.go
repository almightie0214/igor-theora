package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
)

func reviewRequestText(req codex.Request) string {
	var b strings.Builder
	for _, item := range req.Items {
		b.WriteString(item.Text)
		b.WriteString(item.Output)
		b.WriteString("\n")
	}
	return b.String()
}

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
			requireText(t, reviewRequestText(req), "submit_review rejected", "prior must cover")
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
