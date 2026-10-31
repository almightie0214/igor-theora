package engine

import (
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func inboxBlockFailure(f *fixture, id string) {
	f.transition(id, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition(id, graph.Event{Kind: graph.AttemptStarted})
	f.transition(id, graph.Event{Kind: graph.AttemptFailed, Failure: graph.InternalError})
}

func inboxFailRun(f *fixture, id, stage string, failure graph.Failure) int64 {
	runID, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: id, Stage: stage, Attempt: 1, Round: 1, StartedAt: f.clock.Now()})
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, runID, "failed", failure, `{}`, store.Usage{}, f.clock.Now()); err != nil {
		f.t.Fatal(err)
	}
	return runID
}

func inboxMaestro(f *fixture, id, result string) int64 {
	runID, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: id, Stage: "maestro", Attempt: 1, Round: 1, StartedAt: f.clock.Now()})
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, runID, "succeeded", "", result, store.Usage{}, f.clock.Now()); err != nil {
		f.t.Fatal(err)
	}
	return runID
}
