package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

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
		case <-time.After(30 * time.Second):
			t.Fatal("card worker stalled")
		}
	}
	f.tick()
}

func TestRetroCardsLocalOnlyWithoutHosting(t *testing.T) {
	t.Parallel()
	for _, issue := range []int{0, 9} {
		t.Run(fmt.Sprint(issue), func(t *testing.T) {
			t.Parallel()
			f, h := newCardFixture(t)
			c := cardValue(t, f)
			root, err := cardRoot(f.dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			c.Issue = issue
			c.Synced = c.hash()
			if err := writeRetroFile(root, c.ID+".md", c.bytes()); err != nil {
				t.Fatal(err)
			}
			f.e.deps.Hosting = nil
			registerCardChat(t, f, "g1", f.clock.Now())
			f.tick()
			got := cardValue(t, f)
			calls, _ := h.snapshot()
			want := c
			want.Status, want.Goal = "adopted", "g1"
			if string(got.bytes()) != string(want.bytes()) || calls != "" {
				t.Fatal(got, calls)
			}
			if f.e.cardSync != nil || f.e.cardRetry != nil {
				t.Fatal("local sync launched a remote job or scheduled retry")
			}
			// A fixed old mtime detects rewriting even on coarse timestamp filesystems.
			path := f.e.retroDir() + "/cards/" + c.ID + ".md"
			if err := os.Chtimes(path, f.clock.Now(), f.clock.Now()); err != nil {
				t.Fatal(err)
			}
			before, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			f.tick()
			after, err := os.Stat(path)
			if err != nil || !before.ModTime().Equal(after.ModTime()) {
				t.Fatal("unchanged card rewritten", err)
			}
			if f.e.cardSync != nil || f.e.cardRetry != nil || strings.Contains(f.log.String(), `"level":"WARN"`) {
				t.Fatal(f.log.String())
			}
		})
	}
}

func TestRetroCardOpensIssue(t *testing.T) {
	t.Parallel()
	f, h := newCardFixture(t)
	cardCycle(t, f)
	c := cardValue(t, f)
	calls, body := h.snapshot()
	if c.Issue != 9 || c.Synced != c.hash() || calls != "issue" || !strings.Contains(body, "로컬 `.theora/retro/cards/R100.1.md`의 사본\n\n"+c.Body) {
		t.Fatal(c, calls, body)
	}
	h.mu.Lock()
	title := strings.Join(h.titles, ",")
	h.mu.Unlock()
	if title != "[retro] title" {
		t.Fatal(title)
	}
	cardCycle(t, f)
	calls, _ = h.snapshot()
	if calls != "issue" {
		t.Fatal(calls)
	}
}

func TestRetroCardEditUpdatesIssue(t *testing.T) {
	t.Parallel()
	f, h := newCardFixture(t)
	cardCycle(t, f)
	body := cardValue(t, f).Body + "new body\n"
	a := designActions{ctx: f.ctx, e: f.e}
	if _, err := a.UpdateCard("R100.1", "", "", &body); err != nil {
		t.Fatal(err)
	}
	cardCycle(t, f)
	cardCycle(t, f)
	c := cardValue(t, f)
	calls, sent := h.snapshot()
	if calls != "issue,edit" || c.Body != body || c.Synced != c.hash() || !strings.Contains(sent, body) {
		t.Fatal(c, calls, sent)
	}
}

func TestRetroCardDropClosesIssue(t *testing.T) {
	t.Parallel()
	f, h := newCardFixture(t)
	cardCycle(t, f)
	if _, err := (designActions{ctx: f.ctx, e: f.e}).UpdateCard("R100.1", "dropped", "not useful", nil); err != nil {
		t.Fatal(err)
	}
	cardCycle(t, f)
	cardCycle(t, f)
	cardCycle(t, f)
	c := cardValue(t, f)
	calls, _ := h.snapshot()
	if c.Status != "dropped" || c.Notified != "dropped" || calls != "issue,close" {
		t.Fatal(c, calls)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if !strings.Contains(strings.Join(h.closeTexts, "\n"), "not useful") {
		t.Fatal(h.closeTexts)
	}
}

func registerCardChat(t *testing.T, f *fixture, goal string, at time.Time) int64 {
	chat, turn, err := f.db.AddDesignTurn(f.ctx, 0, store.DesignTurnInput{Text: "retro 카드 R100.1를 상담하자"}, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.SaveDesignDraft(f.ctx, chat, []byte(`{"id":"`+goal+`"}`), f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	// Seed a historical saved proposal without launching a designer.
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
	// Seed historical run-free registration for the card adoption fixture.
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

func TestRetroCardAdoptedByRegistration(t *testing.T) {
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
	registerCardChat(t, f, "g1", f.clock.Now()) // Earlier registration wins, not smaller chat ID.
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

func TestRetroCardBatchLimit(t *testing.T) {
	t.Parallel()
	f, h := newCardFixture(t)
	cards := make([]agent.Card, 5)
	for i := range cards {
		cards[i] = agent.Card{Title: fmt.Sprintf("card %d", i), Problem: "problem", Improvement: "improvement", Effect: "effect", Proposal: "proposal"}
	}
	if err := f.e.writeRetroCards(101, retroResult{Cards: cards}); err != nil {
		t.Fatal(err)
	}
	f.tick()
	j := f.e.cardSync
	select {
	case err := <-j.done:
		j.done <- err
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("batch stalled")
	}
	calls, _ := h.snapshot()
	if len(strings.Split(calls, ",")) != 5 {
		t.Fatal(calls)
	}
	cardCycle(t, f)
	calls, _ = h.snapshot()
	if len(strings.Split(calls, ",")) != 6 {
		t.Fatal(calls)
	}
	cardCycle(t, f)
	again, _ := h.snapshot()
	if again != calls {
		t.Fatal(again)
	}
}

func TestRetroCardCallDeadline(t *testing.T) {
	t.Parallel()
	f, base := newCardFixture(t)
	h := &cardFailHost{testHosting: base, entered: make(chan struct{}), cancelled: make(chan struct{})}
	f.e.deps.Hosting = h
	f.tick()
	select {
	case <-h.entered:
	case <-time.After(30 * time.Second):
		t.Fatal("not started")
	}
	f.clock.advance(30 * time.Second)
	select {
	case <-h.cancelled:
	case <-time.After(10 * time.Second):
		t.Fatal("gh exceeded 30 second deadline")
	}
	cardCycle(t, f)
	calls, _ := h.snapshot()
	if calls != "issue" || cardValue(t, f).Issue != 0 {
		t.Fatal(calls)
	}
}

type cardFailHost struct {
	*testHosting
	entered, cancelled chan struct{}
	fail               bool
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

func TestRetroCardGhFailureRetries(t *testing.T) {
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

func TestRetroSyncDoesNotBlockTick(t *testing.T) {
	t.Parallel()
	f, base := newCardFixture(t)
	h := &cardFailHost{testHosting: base, entered: make(chan struct{}), cancelled: make(chan struct{})}
	f.e.deps.Hosting = h
	f.tick()
	select {
	case <-h.entered:
	case <-time.After(30 * time.Second):
		t.Fatal("not started")
	}
	tick := make(chan error, 1)
	go func() { tick <- f.e.Tick(f.ctx) }()
	select {
	case err := <-tick:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("tick blocked on gh")
	}
	if err := f.e.stop(f.ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-h.cancelled:
	default:
		t.Fatal("shutdown did not cancel hosting")
	}
}

func TestDesignerUpdateCard(t *testing.T) {
	t.Parallel()
	f, _ := newCardFixture(t)
	a := designActions{ctx: f.ctx, e: f.e}
	before := cardValue(t, f)
	huge := strings.Repeat("a", 64<<10)
	for _, input := range []struct {
		id, status, reason string
		body               *string
	}{{"R100.2", "", "", nil}, {"../R100.1", "", "", nil}, {"R100.1", "dropped", "", nil}, {"R100.1", "adopted", "reason", nil}, {"R100.1", "", "", &huge}} {
		if _, err := a.UpdateCard(input.id, input.status, input.reason, input.body); err == nil {
			t.Fatalf("accepted %+v", input)
		}
	}
	if string(cardValue(t, f).Source) != string(before.Source) {
		t.Fatal("invalid update changed file")
	}
	text := "# changed\nbody\n"
	if _, err := a.UpdateCard(before.ID, "dropped", "user decided", &text); err != nil {
		t.Fatal(err)
	}
	c := cardValue(t, f)
	if c.Status != "dropped" || c.Reason != "user decided" || c.Body != text {
		t.Fatal(c)
	}
	if _, err := a.UpdateCard(c.ID, "dropped", "again", nil); err == nil {
		t.Fatal("changed dropped decision")
	}
	if _, err := os.Stat(f.e.retroDir() + "/cards/R100.1.md.tmp"); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
