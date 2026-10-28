package engine

import (
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func briefJSON(value any) string { data, _ := json.Marshal(value); return string(data) }

func caseBriefHistory(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil, nil)
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.BriefGoal, TaskID: store.BriefTask, Stage: "brief", Round: 1, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	scopeSQL(t, f, `UPDATE runs SET input_tokens=17,output_tokens=4,cached_input_tokens=3 WHERE id=?`, id)
	if err := f.db.AppendEvent(f.ctx, id, "note", `{"text":"history"}`, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if added, err := f.db.AddBriefing(f.ctx, 42, 1, "question", f.clock.Now()); err != nil || !added {
		t.Fatal(added, err)
	}
	f.tick()
	f.tick()
	runs, err := f.db.Runs(f.ctx, briefRef(), nil)
	if err != nil || len(runs) != 1 || runs[0].ID != id || runs[0].Status != "interrupted" || runs[0].Failure != graph.Interrupted {
		t.Fatal(runs, err)
	}
	if runs[0].Usage != (store.Usage{Input: 17, Output: 4, CachedInput: 3}) {
		t.Fatal("usage lost", runs[0].Usage)
	}
	events, err := f.db.Events(f.ctx, id)
	if err != nil || len(events) != 1 || events[0].Payload != `{"text":"history"}` {
		t.Fatal("history lost", events, err)
	}
	if f.provider.requestCount() != 0 {
		t.Fatal("old briefing requested a model")
	}
}
