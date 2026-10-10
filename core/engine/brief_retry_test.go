package engine

import (
	"fmt"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/briefer"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestBriefLogAfterRetry(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		attempts int
		by       string
	}{{1, "human"}, {3, "human"}, {1, "maestro"}, {3, "maestro"}} {
		t.Run(fmt.Sprintf("%s/%d", tc.by, tc.attempts), func(t *testing.T) {
			t.Parallel()
			f := newBriefFixture(t, oneTask())
			old := briefFailedAttempts(t, f, tc.attempts)
			if tc.by == "maestro" {
				briefLogRun(t, f, tc.attempts, 1, "maestro", "old coordination")
			}
			r := graph.TaskRef{GoalID: "g1", ID: "t1"}
			if err := f.db.Retry(f.ctx, r, tc.by); err != nil {
				t.Fatal(err)
			}
			f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
			if f.task("t1").Attempt != 1 {
				t.Fatal("retry did not reset attempt")
			}
			// Every run has the same timestamp. IDs, not clocks or attempt maxima,
			// distinguish the two executions of attempt 1.
			preparation := briefLogRun(t, f, 1, 0, "prepare", "fresh preparation")
			if err := f.db.FinishRun(f.ctx, preparation, "succeeded", "", `{}`, store.Usage{}, f.clock.Now()); err != nil {
				t.Fatal(err)
			}
			first := briefLogRun(t, f, 1, 1, "implement", "fresh first round")
			if err := f.db.FinishRun(f.ctx, first, "interrupted", graph.Interrupted, `{}`, store.Usage{}, f.clock.Now()); err != nil {
				t.Fatal(err)
			}
			briefLogRun(t, f, 1, 1, "implement", "fresh continued run")
			briefLogRun(t, f, 1, 2, "review", "fresh second round")
			briefLogRun(t, f, 1, 1, "maestro", "fresh coordination")
			// A late note on an old run must not enter the new execution's log.
			if err := f.db.AppendEvent(f.ctx, old, "note", `{"text":"old late note"}`, f.clock.Now()); err != nil {
				t.Fatal(err)
			}
			actions := briefer.Actions{Ctx: f.ctx, Store: f.db, ID: 1, Wake: f.e.Wake}
			text, err := actions.Log("g1/t1", 100)
			if err != nil {
				t.Fatal(err)
			}
			requireText(t, text, "fresh preparation", "fresh first round", "fresh continued run", "fresh second round", "fresh coordination")
			if strings.Contains(text, "old") {
				t.Fatalf("prior execution leaked into current log: %s", text)
			}
			text, err = actions.Log("g1/t1", 1)
			if err != nil || !strings.Contains(text, "fresh coordination") || strings.Contains(text, "fresh preparation") {
				t.Fatal(text, err)
			}
		})
	}
}

func briefFailedAttempts(t *testing.T, f *fixture, attempts int) int64 {
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	var last int64
	for attempt := 1; attempt <= attempts; attempt++ {
		f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
		last = briefLogRun(t, f, attempt, 1, "implement", fmt.Sprintf("old attempt %d", attempt))
		if err := f.db.FinishRun(f.ctx, last, "failed", graph.GateFailed, `{}`, store.Usage{}, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
		f.transition("t1", graph.Event{Kind: graph.AttemptFailed, Failure: graph.GateFailed, MaxAttempts: attempts})
	}
	return last
}

func briefLogRun(t *testing.T, f *fixture, attempt, round int, stage, text string) int64 {
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Stage: stage, Attempt: attempt, Round: round, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.AppendEvent(f.ctx, id, "note", briefJSON(map[string]string{"text": text}), f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	return id
}
