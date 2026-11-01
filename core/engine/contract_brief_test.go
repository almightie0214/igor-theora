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
	scopeSQL(t, f, `INSERT INTO goals(id,title,spec,created_at) VALUES('theora-briefer','history','reserved','2026-01-01T00:00:00Z');
 INSERT INTO tasks(goal_id,id,title,spec,status,blocked_reason,created_at,updated_at) VALUES('theora-briefer','briefer','history','reserved','blocked','closed: reserved','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`)
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.BriefGoal, TaskID: store.BriefTask, Stage: "brief", Round: 1, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	scopeSQL(t, f, `INSERT INTO usage(at,kind,run_id,owner_run,goal_id,task_id,stage,input,output,cached_input) SELECT started_at,'response',id,id,goal_id,task_id,stage,17,4,3 FROM runs WHERE id=?`, id)
	if err := f.db.AppendEvent(f.ctx, id, "note", `{"text":"history"}`, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	f.tick()
	f.tick()
	runs, err := f.db.Runs(f.ctx, briefRef(), nil)
	if err != nil || len(runs) != 1 || runs[0].ID != id || runs[0].Status != "interrupted" || runs[0].Failure != graph.Interrupted {
		t.Fatal(runs, err)
	}
	if runUsage(t, f, runs[0].ID) != (store.Usage{Input: 17, Output: 4, CachedInput: 3}) {
		t.Fatal("usage lost", runUsage(t, f, runs[0].ID))
	}
	events, err := f.db.Events(f.ctx, id)
	if err != nil || len(events) != 1 || events[0].Payload != `{"text":"history"}` {
		t.Fatal("history lost", events, err)
	}
	if f.provider.requestCount() != 0 {
		t.Fatal("old briefing requested a model")
	}
}
