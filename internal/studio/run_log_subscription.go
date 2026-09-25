package studio

import (
	"context"
	"database/sql"
	"sync"
)

type RunLogSubscription struct {
	store    *Store
	run      AgentRunID
	project  string
	ctx      context.Context
	cancel   context.CancelFunc
	events   chan RunLogPublication
	wake     chan struct{}
	done     chan struct{}
	mu       sync.Mutex
	queue    []RunLogPublication
	retained int
	maximum  int
	limit    int
	overflow bool
}

func (s *Store) SubscribeRunLog(ctx context.Context, lane LaneRef, run AgentRunID, queueBytes int) (*RunLogSubscription, int64, error) {
	if queueBytes < 1 {
		return nil, 0, ErrConflict
	}
	s.writer.Lock()
	if s.closed {
		s.writer.Unlock()
		return nil, 0, ErrUnavailable
	}
	var high int64
	err := s.transactionLocked(ctx, func(tx *sql.Tx) error {
		if err := checkRun(ctx, tx, lane, run); err != nil {
			return err
		}
		return tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(e.sequence),0) FROM studio_run_evidence e JOIN studio_runs r ON r.run_id=e.run_id WHERE r.project=?`, lane.Room.Project).Scan(&high)
	})
	if err != nil {
		s.writer.Unlock()
		return nil, 0, err
	}
	subscriptionCtx, cancel := context.WithCancel(ctx)
	subscription := &RunLogSubscription{store: s, run: run, project: lane.Room.Project, ctx: subscriptionCtx, cancel: cancel, events: make(chan RunLogPublication), wake: make(chan struct{}, 1), done: make(chan struct{}), limit: queueBytes}
	s.subscriptions[subscription] = struct{}{}
	s.subscriptionWG.Go(subscription.runDelivery)
	s.writer.Unlock()
	return subscription, high, nil
}

// SubscribeProjectRunLog atomically registers before capturing the Project
// evidence high-water. Bridge validates every admitted source with Flow before
// any publication can cross the API.
func (s *Store) SubscribeProjectRunLog(ctx context.Context, project string, queueBytes int) (*RunLogSubscription, int64, error) {
	if !validKey(project) || queueBytes < 1 {
		return nil, 0, ErrConflict
	}
	s.writer.Lock()
	if s.closed {
		s.writer.Unlock()
		return nil, 0, ErrUnavailable
	}
	var high int64
	err := s.transactionLocked(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(e.sequence),0) FROM studio_run_evidence e JOIN studio_runs r ON r.run_id=e.run_id WHERE r.project=?`, project).Scan(&high)
	})
	if err != nil {
		s.writer.Unlock()
		return nil, 0, err
	}
	subscriptionCtx, cancel := context.WithCancel(ctx)
	subscription := &RunLogSubscription{store: s, project: project, ctx: subscriptionCtx, cancel: cancel, events: make(chan RunLogPublication), wake: make(chan struct{}, 1), done: make(chan struct{}), limit: queueBytes}
	s.subscriptions[subscription] = struct{}{}
	s.subscriptionWG.Go(subscription.runDelivery)
	s.writer.Unlock()
	return subscription, high, nil
}

func (s *Store) publishRunLogLocked(batch RunLogBatch) {
	for subscription := range s.subscriptions {
		if subscription.project == batch.project && (subscription.run == "" || subscription.run == batch.Run) {
			subscription.enqueue(batch)
		}
	}
}

func (s *Store) removeRunLogSubscription(subscription *RunLogSubscription) {
	s.writer.Lock()
	delete(s.subscriptions, subscription)
	s.writer.Unlock()
}

func (s *RunLogSubscription) Events() <-chan RunLogPublication { return s.events }
func (s *RunLogSubscription) Cancel()                          { s.cancel() }
func (s *RunLogSubscription) Wait()                            { <-s.done }
func (s *RunLogSubscription) RetainedBytes() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.retained
}
func (s *RunLogSubscription) MaxRetainedBytes() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.maximum
}

func (s *RunLogSubscription) enqueue(batch RunLogBatch) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.overflow || s.ctx.Err() != nil {
		return
	}
	if batch.bytes > s.limit || s.retained+batch.bytes > s.limit {
		s.overflow = true
		s.queue = []RunLogPublication{{CatchUpRequired: true, Through: batch.Sequence}}
		s.retained = 0
	} else {
		s.queue = append(s.queue, RunLogPublication{Batch: batch, Through: batch.Sequence})
		s.retained += batch.bytes
		s.maximum = max(s.maximum, s.retained)
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *RunLogSubscription) runDelivery() {
	defer close(s.done)
	defer close(s.events)
	defer s.store.removeRunLogSubscription(s)
	for {
		publication, ok := s.peek()
		if ok {
			select {
			case s.events <- publication:
				s.pop(publication)
				if publication.CatchUpRequired {
					return
				}
			case <-s.ctx.Done():
				return
			}
			continue
		}
		select {
		case <-s.wake:
		case <-s.ctx.Done():
			return
		}
	}
}

func (s *RunLogSubscription) peek() (RunLogPublication, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.queue) == 0 {
		return RunLogPublication{}, false
	}
	return s.queue[0], true
}

func (s *RunLogSubscription) pop(sent RunLogPublication) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.queue) == 0 || s.queue[0].CatchUpRequired != sent.CatchUpRequired || s.queue[0].Batch.Sequence != sent.Batch.Sequence {
		return
	}
	s.retained -= s.queue[0].Batch.bytes
	s.queue = s.queue[1:]
}
