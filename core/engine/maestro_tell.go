package engine

import (
	"context"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) maestroTarget(ctx context.Context, task graph.Task, runs []store.Run) (*maestroCandidate, error) {
	messages, err := e.deps.Store.OperatorMessages(ctx, ref(task))
	if err != nil {
		return nil, err
	}
	c := messageMaestro(task, runs, messages)
	if c != nil {
		if c.counted < 3 {
			return c, nil
		}
		if err := e.maestroLimit(ctx, c.blockedRun, c.message.Seq); err != nil {
			return nil, err
		}
	}
	c = automaticMaestro(task, runs)
	if c == nil {
		return nil, nil
	}
	c.counted, err = e.deps.Store.CountAutomaticMaestroRuns(ctx, ref(task))
	if err != nil {
		return nil, err
	}
	if c.counted >= 5 {
		events, err := e.deps.Store.Events(ctx, runs[len(runs)-1].ID)
		if err != nil {
			return nil, err
		}
		var seq int64
		if len(events) > 0 {
			seq = events[len(events)-1].Seq
		}
		return nil, e.maestroLimit(ctx, c.blockedRun, seq)
	}
	return c, nil
}

// Tell attaches to the newest run at the time it is written. Later Maestro
// rows must not hide an unanswered message, including after a process restart.
// A tell written on an already running Maestro row requires a subsequent run:
// it may have arrived after that run's packet snapshot.
func messageMaestro(task graph.Task, runs []store.Run, messages []store.Event) *maestroCandidate {
	var message store.Event
	for _, event := range messages {
		if event.Seq > message.Seq {
			message = event
		}
	}
	if message.Seq == 0 {
		return nil
	}
	c := &maestroCandidate{task: task, runs: runs, round: 1, message: message, waitingAt: message.At}
	for _, run := range runs {
		if run.ID == message.RunID {
			c.blockedRun = run
		}
		if run.Stage != "maestro" {
			if run.ID > message.RunID {
				return nil
			}
			continue
		}
		c.round++
		if run.ID <= message.RunID {
			continue
		}
		if run.Status == "succeeded" {
			return nil
		}
		switch run.Failure {
		case "", graph.ProviderUnavailable, graph.ProviderRejected, graph.Interrupted:
		default:
			c.counted++
		}
	}
	return c
}
