package engine

import (
	"context"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// A queued instruction is already an answer even before Maestro starts its next run.
func TaskHandoverWaiting(ctx context.Context, s *store.Store, task graph.Task, run int64) (bool, error) {
	current, err := TaskHandover(ctx, s, task)
	if err != nil || current == 0 || current != run {
		return false, err
	}
	runs, err := s.Runs(ctx, ref(task), nil)
	if err != nil {
		return false, err
	}
	messages, err := s.OperatorMessages(ctx, ref(task))
	if err != nil {
		return false, err
	}
	active, err := s.TaskInputsActive(ctx)
	if err != nil {
		return false, err
	}
	if active {
		input, err := s.BlockedTaskInput(ctx, ref(task), MaestroBlockingRun(runs).ID)
		return input == nil, err
	}
	return messageMaestro(task, runs, messages) == nil, nil
}

func (e *Engine) maestroTarget(ctx context.Context, task graph.Task, runs []store.Run) (*maestroCandidate, error) {
	active, err := e.deps.Store.TaskInputsActive(ctx)
	if err != nil {
		return nil, err
	}
	if active {
		return e.blockedInputTarget(ctx, task, runs)
	}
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
	return e.automaticMaestroTarget(ctx, task, runs)
}

func (e *Engine) automaticMaestroTarget(ctx context.Context, task graph.Task, runs []store.Run) (*maestroCandidate, error) {
	c := automaticMaestro(task, runs)
	if c == nil {
		return nil, nil
	}
	var err error
	if c.counted, err = e.deps.Store.CountAutomaticMaestroRuns(ctx, ref(task)); err != nil {
		return nil, err
	}
	if c.counted >= 10 {
		var seq int64
		for i := len(runs) - 1; i >= 0; i-- {
			if runs[i].Stage == "maestro" {
				events, err := e.deps.Store.Events(ctx, runs[i].ID)
				if err != nil {
					return nil, err
				}
				if len(events) > 0 {
					seq = events[len(events)-1].Seq
				}
				break
			}
		}
		return nil, e.maestroLimit(ctx, c.blockedRun, seq)
	}
	return c, nil
}

// Tell attaches to the newest run when written; a later Maestro row must not hide an unanswered message, including after restart.
// A tell on an already running row needs a subsequent run: it may have missed that run's packet snapshot.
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
		if maestroFailureCounted(run) {
			c.counted++
		}
	}
	return c
}
