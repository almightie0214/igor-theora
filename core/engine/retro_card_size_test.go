package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

// Fill a particular serialized state exactly, independently of admission checks.
func cardBodyAtLimit(c RetroCard) string {
	c.Body = "# boundary\n"
	return c.Body + strings.Repeat("x", (64<<10)-len(c.bytes()))
}

type cardNumberHost struct {
	*testHosting
	number int
}

func (h *cardNumberHost) CreateIssue(ctx context.Context, title, path string) (int, string, []gitops.CommandResult, error) {
	_, url, records, err := h.testHosting.CreateIssue(ctx, title, path)
	return h.number, url, records, err
}

func TestRetroCardSizeBoundary(t *testing.T) {
	t.Parallel()
	t.Run("create", testCardCreateSize)
	t.Run("drop", testCardDropSize)
	t.Run("adopt", testCardAdoptSize)
}

func testCardCreateSize(t *testing.T) {
	t.Parallel()
	f, h := newCardFixture(t)
	number := int(^uint(0) >> 1)
	f.e.deps.Hosting = &cardNumberHost{testHosting: h, number: number}
	c := cardValue(t, f)
	final := c
	final.Issue = number
	final.Synced = strings.Repeat("a", 64)
	final.Status, final.Goal, final.Notified = "adopted", strings.Repeat("g", 40), "adopted"
	body := cardBodyAtLimit(final)
	a := designActions{ctx: f.ctx, e: f.e}
	// Current bytes still fit, but one byte beyond the completed head cannot.
	tooLarge := body + "x"
	if _, err := a.UpdateCard(c.ID, "", "", &tooLarge); err == nil {
		t.Fatal("accepted body without space for sync head")
	}
	rawLimit := cardBodyAtLimit(c)
	if _, err := a.UpdateCard(c.ID, "", "", &rawLimit); err == nil {
		t.Fatal("accepted 64 KiB unsynced state without head space")
	}
	if string(cardValue(t, f).Source) != string(c.Source) {
		t.Fatal("rejected input changed card")
	}
	if _, err := a.UpdateCard(c.ID, "", "", &body); err != nil {
		t.Fatal(err)
	}
	cardCycle(t, f)
	checkCardSizeResult(t, f, h, "issue", body, "", (64<<10)-50)
	if cardValue(t, f).Issue != number {
		t.Fatal("issue number not saved")
	}
	f.clock.advance(5 * time.Minute)
	f.e.Wake()
	cardCycle(t, f)
	checkCardSizeResult(t, f, h, "issue", body, "", (64<<10)-50)
	// The admitted open body must still permit adoption of the longest Goal id.
	if err := f.db.AddGoal(f.ctx, graph.Goal{ID: final.Goal, Title: "goal", Spec: "goal", Issue: 42}, nil, nil); err != nil {
		t.Fatal(err)
	}
	registerCardChat(t, f, final.Goal, f.clock.Now())
	cardCycle(t, f)
	checkCardSizeResult(t, f, h, "issue,comment", body, "adopted", 64<<10)
	f.clock.advance(5 * time.Minute)
	cardCycle(t, f)
	checkCardSizeResult(t, f, h, "issue,comment", body, "adopted", 64<<10)
}

func testCardDropSize(t *testing.T) {
	t.Parallel()
	f, h := newCardFixture(t)
	cardCycle(t, f)
	c := cardValue(t, f)
	final := c
	final.Status = "dropped"
	final.Reason = "declined"
	final.Notified = "dropped"
	body := cardBodyAtLimit(final)
	a := designActions{ctx: f.ctx, e: f.e}
	tooLarge := body + "x"
	if _, err := a.UpdateCard(c.ID, "dropped", "declined", &tooLarge); err == nil {
		t.Fatal("accepted drop without notified space")
	}
	if string(cardValue(t, f).Source) != string(c.Source) {
		t.Fatal("rejected drop changed decision")
	}
	if _, err := a.UpdateCard(c.ID, "dropped", "declined", &body); err != nil {
		t.Fatal(err)
	}
	cardCycle(t, f)
	checkCardSizeResult(t, f, h, "issue,edit,close", body, "dropped", 64<<10)
	f.clock.advance(5 * time.Minute)
	f.e.Wake()
	cardCycle(t, f)
	checkCardSizeResult(t, f, h, "issue,edit,close", body, "dropped", 64<<10)
	if cardValue(t, f).Reason != "declined" {
		t.Fatal("lost drop reason")
	}
}

func testCardAdoptSize(t *testing.T) {
	t.Parallel()
	f, h := newCardFixture(t)
	cardCycle(t, f)
	registerCardChat(t, f, "g1", f.clock.Now())
	cardCycle(t, f)
	c := cardValue(t, f)
	if c.Status != "adopted" || c.Goal != "g1" {
		t.Fatal(c.Status, c.Goal)
	}
	final := c
	final.Notified = "adopted"
	body := cardBodyAtLimit(final)
	a := designActions{ctx: f.ctx, e: f.e}
	tooLarge := body + "x"
	if _, err := a.UpdateCard(c.ID, "", "", &tooLarge); err == nil {
		t.Fatal("accepted adoption without notified space")
	}
	if _, err := a.UpdateCard(c.ID, "", "", &body); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SetGoalIssue(f.ctx, "g1", 42); err != nil {
		t.Fatal(err)
	}
	cardCycle(t, f)
	checkCardSizeResult(t, f, h, "issue,edit,comment", body, "adopted", 64<<10)
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	f.transition("t1", graph.Event{Kind: graph.AttemptMerged, Commit: f.base})
	cardCycle(t, f)
	checkCardSizeResult(t, f, h, "issue,edit,comment,close", body, "closed", (64<<10)-1)
	f.clock.advance(5 * time.Minute)
	f.e.Wake()
	cardCycle(t, f)
	checkCardSizeResult(t, f, h, "issue,edit,comment,close", body, "closed", (64<<10)-1)
}

func checkCardSizeResult(t *testing.T, f *fixture, h *testHosting, wantCalls, body, notified string, size int) {
	c := cardValue(t, f)
	calls, _ := h.snapshot()
	if calls != wantCalls || c.Body != body || c.Synced != c.hash() || c.Notified != notified || len(c.Source) != size {
		t.Fatal(calls, c.Notified, len(c.Source), "unexpected saved sync state")
	}
}

func TestRetroCardPublishSize(t *testing.T) {
	t.Parallel()
	f, _ := newCardFixture(t)
	final := cardValue(t, f)
	final.Status, final.Goal, final.Notified = "adopted", strings.Repeat("g", 40), "adopted"
	final.Issue = int(^uint(0) >> 1)
	final.Synced = strings.Repeat("a", 64)
	padding := strings.Repeat("x", (64<<10)-len(final.bytes()))
	c := agent.Card{Title: "title", Problem: "problem", Improvement: "improvement", Effect: "effect", Proposal: "proposal" + padding}
	// The publisher must use the same completed-head limit as update_card.
	if err := f.e.writeRetroCards(101, retroResult{Cards: []agent.Card{c}}); err != nil {
		t.Fatal(err)
	}
	c.Proposal += "x"
	if err := f.e.writeRetroCards(102, retroResult{Cards: []agent.Card{c}}); err != nil {
		t.Fatal(err)
	}
	cards, err := ReadRetroCards(f.dir, nil)
	if err != nil || len(cards) != 2 {
		t.Fatal("publisher admitted an unsavable head", len(cards), err)
	}
	if cards[1].ID != "R101.1" || !strings.HasSuffix(cards[1].Body, "proposal"+padding+"\n") {
		t.Fatal("publisher altered admitted body")
	}
}

func TestRetroCardSizePreflight(t *testing.T) {
	t.Parallel()
	for _, status := range []string{"open", "dropped", "adopted", "wide-notified"} {
		t.Run(status, func(t *testing.T) {
			t.Parallel()
			f, h := newCardFixture(t)
			c := cardValue(t, f)
			if status != "open" {
				cardCycle(t, f)
				c = cardValue(t, f)
				c.Status = status
			}
			if status == "dropped" {
				c.Reason = "declined"
			}
			if status == "adopted" || status == "wide-notified" {
				c.Status = "adopted"
				registerCardChat(t, f, "g1", f.clock.Now())
				c.Goal = "g1"
				if err := f.db.SetGoalIssue(f.ctx, "g1", 42); err != nil {
					t.Fatal(err)
				}
			}
			if status == "wide-notified" {
				c.Synced = ""
				c.Notified = strings.Repeat("n", 100)
			}
			c.Body = cardBodyAtLimit(c)
			source := string(c.bytes())
			if len(source) != 64<<10 {
				t.Fatal(len(source))
			}
			// A card written outside update_card must also be checked before gh.
			f.write(".theora/retro/cards/"+c.ID+".md", source)
			before, _ := h.snapshot()
			cardCycle(t, f)
			f.clock.advance(5 * time.Minute)
			f.e.Wake()
			cardCycle(t, f)
			calls, _ := h.snapshot()
			if calls != before || string(cardValue(t, f).Source) != source {
				t.Fatal("gh ran before unsavable sync state was rejected", calls)
			}
		})
	}
}
