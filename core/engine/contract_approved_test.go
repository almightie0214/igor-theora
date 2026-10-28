package engine

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestApprovedRun(t *testing.T) {
	t.Parallel()
	for _, approved := range []bool{false, true} {
		t.Run(map[bool]string{false: "undecided", true: "approved"}[approved], func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			runID := seedOldRequest(t, f, approved)
			before, err := f.db.Events(f.ctx, runID)
			if err != nil {
				t.Fatal(err)
			}
			if err := f.db.Close(); err != nil {
				t.Fatal(err)
			}
			f.db, err = store.Open(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
			if err != nil {
				t.Fatal(err)
			}
			var calls atomic.Int32
			f.deps.Store = f.db
			f.deps.ApprovedCommand = func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
				calls.Add(1)
				return gate.CommandResult{}, nil
			}
			f.e = New(f.deps)
			f.tick()
			f.waitJobs()
			f.tick()
			after, err := f.db.Events(f.ctx, runID)
			if err != nil || !reflect.DeepEqual(before, after) || calls.Load() != 0 {
				t.Fatalf("old request produced an effect: calls=%d events before=%+v after=%+v err=%v", calls.Load(), before, after, err)
			}
			ref, seq, found, err := f.db.TelegramRunRequest(f.ctx, 12, 34)
			if err != nil || !found || ref.GoalID != "g1" || ref.ID != "t1" || seq == 0 {
				t.Fatalf("old delivery changed: ref=%+v seq=%d found=%v err=%v", ref, seq, found, err)
			}
		})
	}
}

func seedOldRequest(t *testing.T, f *fixture, approved bool) int64 {
	inboxBlockNeeds(f, "t1", "Which?")
	runID, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Stage: "implement", Attempt: 1, Round: 1, Worktree: f.dir, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, runID, "failed", graph.NeedsInput, `{}`, store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	appendRestartEvent(t, f, runID, "note", map[string]any{"run_request": map[string]any{"argv": []string{"old-command"}, "reason": "old request", "by": "maestro"}}, f.clock.Now())
	events, err := f.db.Events(f.ctx, runID)
	if err != nil || len(events) == 0 {
		t.Fatal(events, err)
	}
	seq := events[len(events)-1].Seq
	if err := f.db.SaveTelegramMessage(f.ctx, store.TelegramMessage{Key: fmt.Sprintf("request:g1/t1:%d", seq), ChatID: 12, MessageID: 34, Task: graph.TaskRef{GoalID: "g1", ID: "t1"}, SentAt: f.clock.Now()}); err != nil {
		t.Fatal(err)
	}
	if approved {
		appendRestartEvent(t, f, runID, "note", map[string]any{"run_approval": map[string]any{"request": seq, "approve": true, "by": "human"}}, f.clock.Now())
	}
	requests, err := f.db.PendingRunRequests(f.ctx)
	if err != nil || len(requests) != map[bool]int{false: 0, true: 1}[approved] {
		t.Fatalf("pending requests: %+v %v", requests, err)
	}
	if approved {
		if err := f.db.RunRequestValid(f.ctx, seq); err != nil {
			t.Fatalf("fixture request is not executable: %v", err)
		}
	}
	return runID
}
