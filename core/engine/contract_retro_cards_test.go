package engine

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"strings"
	"testing"
	"time"
)

func caseRetroCardAdoptedByRegistration(t *testing.T) {
	t.Parallel()
	t.Run("adopted", testCardRegistration)
	t.Run("dropped", testCardDroppedRegistration)
}

func testCardRegistration(t *testing.T) {
	t.Parallel()
	f, h := newCardFixture(t)
	cardCycle(t, f)
	if err := f.db.AddGoal(f.ctx, graph.Goal{ID: "other", Title: "other", Spec: "other", Issue: 8}, nil, nil); err != nil {
		t.Fatal(err)
	}
	registerCardChat(t, f, "other", f.clock.Now().Add(time.Minute))
	registerCardChat(t, f, "g1", f.clock.Now())
	cardCycle(t, f)
	c := cardValue(t, f)
	calls, _ := h.snapshot()
	if c.Status != "adopted" || c.Goal != "g1" || c.Notified != "" || calls != "issue" {
		t.Fatal(c, calls)
	}
	if err := f.db.SetGoalIssue(f.ctx, "g1", 42); err != nil {
		t.Fatal(err)
	}
	cardCycle(t, f)
	cardCycle(t, f)
	c = cardValue(t, f)
	calls, body := h.snapshot()
	if c.Notified != "adopted" || calls != "issue,comment" || !strings.Contains(body, "Goal g1 (#42)") {
		t.Fatal(c, calls, body)
	}
	registerCardChat(t, f, "other", f.clock.Now().Add(-time.Hour))
	cardCycle(t, f)
	if cardValue(t, f).Goal != "g1" {
		t.Fatal("late chat replaced final adoption")
	}
	checkCardCompletion(t, f, h)
}

func testCardDroppedRegistration(t *testing.T) {
	t.Parallel()
	f, h := newCardFixture(t)
	cardCycle(t, f)
	if _, err := (designActions{ctx: f.ctx, e: f.e}).UpdateCard("R100.1", "dropped", "declined", nil); err != nil {
		t.Fatal(err)
	}
	cardCycle(t, f)
	registerCardChat(t, f, "g1", f.clock.Now())
	cardCycle(t, f)
	cardCycle(t, f)
	c := cardValue(t, f)
	calls, _ := h.snapshot()
	if c.Status != "dropped" || c.Goal != "" || c.Notified != "dropped" || calls != "issue,close" {
		t.Fatal(c, calls)
	}
}

func checkCardCompletion(t *testing.T, f *fixture, h *testHosting) {
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	f.transition("t1", graph.Event{Kind: graph.AttemptMerged, Commit: f.base})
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
	t.Parallel()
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
	f.e.reset = true
	if _, err := f.db.SetRunControl(f.ctx, store.RunControl{Mode: store.ControlStopped}, nil); err != nil {
		t.Fatal(err)
	}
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

func registerCardChat(t *testing.T, f *fixture, goal string, at time.Time) int64 {
	chat, turn, err := f.db.AddDesignTurn(f.ctx, 0, store.DesignTurnInput{Text: "retro 카드 R100.1를 상담하자"}, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.SaveDesignDraft(f.ctx, chat, []byte(`{"id":"`+goal+`"}`), f.clock.Now()); err != nil {
		t.Fatal(err)
	}

	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.SetDesignTurnRun(f.ctx, turn, run); err != nil {
		t.Fatal(err)
	}
	result := map[string]any{"text": "등록 " + goal + " r1", "draft_action": store.DraftAction{Action: "register", Goal: goal, Revision: 1}}
	if err := f.db.SetDesignRunResult(f.ctx, run, result, store.Usage{}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.AnswerDesignTurn(f.ctx, turn, run, "discussed", store.DesignTurnMeta{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, run, "succeeded", "", briefJSON(result), store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}

	_, confirmation, err := f.db.AddDesignTurn(f.ctx, chat, store.DesignTurnInput{Text: "등록 " + goal + " r1"}, at)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.AnswerDesignTurn(f.ctx, confirmation, 0, "registered", store.DesignTurnMeta{}, at); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.BeginDesignRegistration(f.ctx, chat, 1); err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishDesignRegistration(f.ctx, chat, goal, at); err != nil {
		t.Fatal(err)
	}
	_, turns, err := f.db.DesignChat(f.ctx, chat)
	if err != nil || turns[len(turns)-1].RunID != 0 {
		t.Fatal(turns, err)
	}
	return chat
}

type cardFailHost struct {
	*testHosting
	entered, cancelled chan struct{}
	fail               bool
}
