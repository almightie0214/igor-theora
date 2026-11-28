package engine

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func caseRetroCardAdoptedByRegistration(t *testing.T) {

	t.Run("adopted", testCardRegistration)
	t.Run("dropped", testCardDroppedRegistration)
}

func testCardRegistration(t *testing.T) { synctest.Test(t, bubbletestCardRegistration) }

func bubbletestCardRegistration(t *testing.T) {

	f, h := newCardFixture(t)
	cardCycle(t, f)
	registerCardChat(t, f, "other", f.clock.Now().Add(time.Minute))
	_, regGoal := registerCardChat(t, f, "registered", f.clock.Now())
	cardCycle(t, f)
	c := cardValue(t, f)
	calls, _ := h.snapshot()
	if c.Status != "adopted" || c.Goal != regGoal || c.Notified != "" || calls != "issue" {
		t.Fatal(c, calls)
	}
	_, err := f.db.SetGoalIssueIfMissing(f.ctx, regGoal, 42)
	designOK(t, err)
	cardCycle(t, f)
	cardCycle(t, f)
	c = cardValue(t, f)
	calls, body := h.snapshot()
	if c.Notified != "adopted" || calls != "issue,comment" || !strings.Contains(body, "Goal "+regGoal+" (#42)") {
		t.Fatal(c, calls, body)
	}
	registerCardChat(t, f, "late", f.clock.Now().Add(-time.Hour))
	cardCycle(t, f)
	if cardValue(t, f).Goal != regGoal {
		t.Fatal("late chat replaced final adoption")
	}
	checkCardCompletion(t, f, h, regGoal)
}

func testCardDroppedRegistration(t *testing.T) { synctest.Test(t, bubbletestCardDroppedRegistration) }

func bubbletestCardDroppedRegistration(t *testing.T) {

	f, h := newCardFixture(t)
	cardCycle(t, f)
	if _, err := (designActions{ctx: f.ctx, e: f.e}).UpdateCard("R100.1", "dropped", "declined", nil); err != nil {
		t.Fatal(err)
	}
	cardCycle(t, f)
	registerCardChat(t, f, "registered", f.clock.Now())
	cardCycle(t, f)
	cardCycle(t, f)
	c := cardValue(t, f)
	calls, _ := h.snapshot()
	if c.Status != "dropped" || c.Goal != "" || c.Notified != "dropped" || calls != "issue,close" {
		t.Fatal(c, calls)
	}
}

func checkCardCompletion(t *testing.T, f *fixture, h *testHosting, regGoal string) {
	tasks, err := f.db.Tasks(f.ctx, regGoal)
	designOK(t, err)
	for _, event := range []graph.Event{{Kind: graph.AttemptStarted}, {Kind: graph.AttemptMerged, Commit: f.base}} {
		task, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: regGoal, ID: tasks[0].ID})
		designOK(t, err)
		change, err := graph.Next(task, event)
		designOK(t, err)
		designOK(t, f.db.ApplyTransition(f.ctx, ref(task), change, f.clock.Now()))
	}
	cardCycle(t, f)
	cardCycle(t, f)
	c := cardValue(t, f)
	calls, _ := h.snapshot()
	if c.Notified != "closed" || calls != "issue,comment,close" {
		t.Fatal(c, calls)
	}
	body := c.Body + "closed edit"
	if _, err := (designActions{ctx: f.ctx, e: f.e}).UpdateCard(c.ID, "", "", &body); err != nil {
		t.Fatal(err)
	}
	cardCycle(t, f)
	cardCycle(t, f)
	calls, _ = h.snapshot()
	if calls != "issue,comment,close,edit" {
		t.Fatal(calls)
	}
	if _, err := (designActions{ctx: f.ctx, e: f.e}).UpdateCard(c.ID, "dropped", "late decision", nil); err == nil {
		t.Fatal("changed final decision")
	}
}

func (h *cardFailHost) CreateIssue(ctx context.Context, title, path string) (int, string, []gitops.CommandResult, error) {
	records, err := h.record("issue", path)
	if err != nil {
		return 0, "", records, err
	}
	if h.entered != nil {
		close(h.entered)
		<-ctx.Done()
		close(h.cancelled)
		return 0, "", records, ctx.Err()
	}
	if h.fail {
		return 0, "", records, errors.New("gh failed")
	}
	return 9, "issue url", records, nil
}

func caseRetroCardGhFailureRetries(t *testing.T) {
	synctest.Test(t, bubblecaseRetroCardGhFailureRetries)
}

func bubblecaseRetroCardGhFailureRetries(t *testing.T) {

	f, base := newCardFixture(t)
	h := &cardFailHost{testHosting: base, fail: true}
	f.e.deps.Hosting = h
	cardCycle(t, f)
	c := cardValue(t, f)
	if c.Issue != 0 || c.Synced != "" {
		t.Fatal(c)
	}
	for i := 0; i < 4; i++ {
		f.e.Wake()
		cardCycle(t, f)
	}
	calls, _ := h.snapshot()
	if calls != "issue" {
		t.Fatal(calls)
	}
	f.clock.advance(5*time.Minute - time.Second)
	cardCycle(t, f)
	calls, _ = h.snapshot()
	if calls != "issue" {
		t.Fatal(calls)
	}
	h.fail = false
	f.clock.advance(time.Second)
	cardCycle(t, f)
	calls, _ = h.snapshot()
	if calls != "issue,issue" || cardValue(t, f).Issue != 9 {
		t.Fatal(calls)
	}
	if !strings.Contains(f.log.String(), "retro card sync failed") {
		t.Fatal(f.log.String())
	}
}

func newCardFixture(t *testing.T) (*fixture, *testHosting) {
	f := newIssueFixture(t, oneTask(), nil, 0)
	f.setGate([]string{"./fixture", "pass"})
	// This fixture observes retro copies, not the ordinary Goal issue job.
	designOK(t, f.db.SetIssueClosed(f.ctx, "G-1", 1))
	f.write(".theora/config/theora.json", `{}`)
	f.writeSettings(`{"roles":{"reviewer":{"provider":"codex","model":"reviewer","effort":"high"}},"models":{"shown":["codex:reviewer"],"capabilities":{"codex:reviewer":{"context_tokens":166667}}}}`)
	f.e.reset = true
	clearSelection(t, f)
	h := &testHosting{f: f}
	f.e.deps.Hosting = h
	if err := f.e.writeRetroCards(100, retroResult{Cards: []agent.Card{{Title: "title", Problem: "problem", Improvement: "improvement", Effect: "effect", Proposal: "proposal"}}}); err != nil {
		t.Fatal(err)
	}
	return f, h
}

func cardValue(t *testing.T, f *fixture) RetroCard {
	cards, err := ReadRetroCards(f.dir, nil)
	if err != nil || len(cards) != 1 {
		t.Fatal(cards, err)
	}
	return cards[0]
}

func cardCycle(t *testing.T, f *fixture) {
	f.tick()
	f.e.mu.Lock()
	j := f.e.cardSync
	f.e.mu.Unlock()
	if j != nil {
		select {
		case err := <-j.done:
			j.done <- err
			if err != nil {
				t.Fatal(err)
			}
		case <-f.waitCtx.Done():
			t.Fatal("card worker stalled")
		}
	}
	f.tick()
}

func registerCardChat(t *testing.T, f *fixture, title string, at time.Time) (int64, string) {
	// Drive the PASS path; registration is not read from per-chat columns.
	first := queueDesign(t, f, 0, "retro 카드 R100.1를 상담하자")
	designOK(t, f.db.AnswerDesignTurn(f.ctx, first.ID, 0, "discussed", store.DesignTurnMeta{}, at))
	card := draftGoal(title)
	card["design"] = reviewDraftText
	turn := requestDraftReview(t, f, first.ChatID, card)
	f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return passReview(), nil })
	original := f.clock.Now()
	f.clock.advance(at.Sub(original))
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	drafts, err := f.db.DesignDrafts(f.ctx, first.ChatID)
	designOK(t, err)
	goalID := drafts[0].GoalID
	// Keep registration's Goal copy outside this retro-only hosting recorder.
	designOK(t, f.db.SetIssueClosed(f.ctx, goalID, 1))
	clearSelection(t, f)
	f.clock.advance(original.Sub(at))
	row := readDesignTurn(t, f, turn)
	if !strings.Contains(row.Answer, "PASS") || !strings.Contains(row.Notice, "Goal "+goalID+"를 등록했습니다") {
		t.Fatal(row)
	}
	return first.ChatID, goalID
}

type cardFailHost struct {
	*testHosting
	entered, cancelled chan struct{}
	fail               bool
}
