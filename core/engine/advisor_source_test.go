package engine

import (
	"testing"

	"github.com/almightie0214/igor-theora/core/store"
)

func checkAdvisorSourceIdentity(t *testing.T) {
	for _, test := range []struct{ name, source, kind string }{
		{"decision as question", "decision", "question"},
		{"question as decision", "question", "decision"},
		{"wrong decision owner", "decision", "decision"},
		{"wrong question owner", "question", "question"},
		{"missing decision", "decision", "decision"},
		{"missing question", "question", "question"},
	} {
		t.Run(test.name, fixtureBubble(func(t *testing.T) {
			f, a, _, _ := advisorFixture(t)
			owner := *a
			if test.name == "wrong decision owner" || test.name == "wrong question owner" {
				id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "G-1", TaskID: "T-1", Attempt: 1, Round: 1, Stage: "implement", StartedAt: f.clock.Now()})
				if err != nil {
					t.Fatal(err)
				}
				owner.runID = id
			}
			request := advisorSource(t, f, &owner, test.source, "recorded source")
			request.Kind = test.kind
			if test.name == "missing decision" || test.name == "missing question" {
				request.ID += 999
			}
			before, err := f.db.ScreenLastSeq(f.ctx)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.db.StartAdvisor(f.ctx, a.runID, request.ID, request.Kind, request.Body, f.clock.Now()); err == nil {
				t.Fatal("invalid first source was accepted", request)
			}
			after, err := f.db.ScreenLastSeq(f.ctx)
			if err != nil || after != before || len(laneRows(t, f, a.runID)) != 0 {
				t.Fatal("rejected source left a child or log", before, after, err)
			}
		}))
	}
}
