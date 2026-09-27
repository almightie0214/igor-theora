package studio

import (
	"encoding/json"
	"slices"
	"sync"
	"time"
)

const runLogDeltaBatchBytes = 32 << 10
const runLogDeltaBatchDelay = 50 * time.Millisecond

type runLogBatchRequest struct {
	observations []RunLogPublicObservation
	close        bool
	result       chan error
}

type runLogBatcher struct {
	sink   RunLogPublicSink
	input  chan runLogBatchRequest
	mu     sync.Mutex
	closed bool
	wg     sync.WaitGroup
}

type runLogBatchState struct {
	sink         RunLogPublicSink
	pending      []RunLogPublicObservation
	pendingBytes int
	first        bool
	timer        *time.Timer
	timerC       <-chan time.Time
	failed       error
}

func newRunLogBatcher(sink RunLogPublicSink) *runLogBatcher {
	batcher := &runLogBatcher{sink: sink, input: make(chan runLogBatchRequest)}
	batcher.wg.Go(batcher.run)
	return batcher
}

func (b *runLogBatcher) Add(observations []RunLogPublicObservation) error {
	if len(observations) == 0 {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return ErrUnavailable
	}
	result := make(chan error, 1)
	b.input <- runLogBatchRequest{observations: slices.Clone(observations), result: result}
	return <-result
}

func (b *runLogBatcher) Close() error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		b.wg.Wait()
		return nil
	}
	b.closed = true
	result := make(chan error, 1)
	b.input <- runLogBatchRequest{close: true, result: result}
	b.mu.Unlock()
	err := <-result
	b.wg.Wait()
	return err
}

func (b *runLogBatcher) run() {
	state := newRunLogBatchState(b.sink)
	for {
		select {
		case request := <-b.input:
			if request.close {
				state.stopTimer()
				request.result <- state.flush()
				return
			}
			request.result <- state.add(request.observations)
		case <-state.timerC:
			state.timerC = nil
			_ = state.flush()
		}
	}
}

func newRunLogBatchState(sink RunLogPublicSink) *runLogBatchState {
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	return &runLogBatchState{sink: sink, first: true, timer: timer}
}

func (s *runLogBatchState) add(observations []RunLogPublicObservation) error {
	if s.failed != nil {
		return s.failed
	}
	immediate := s.first || !allRunLogDeltas(observations)
	s.first = false
	if immediate {
		return s.addImmediate(observations)
	}
	return s.addDeltas(observations)
}

func (s *runLogBatchState) addImmediate(observations []RunLogPublicObservation) error {
	if err := s.flush(); err != nil {
		return err
	}
	s.pending = observations
	return s.flush()
}

func (s *runLogBatchState) addDeltas(observations []RunLogPublicObservation) error {
	incomingBytes := runLogObservationBytes(observations)
	candidateBytes := incomingBytes
	if len(s.pending) != 0 {
		candidateBytes = s.pendingBytes + incomingBytes - 1 // merge two JSON arrays with one comma
	}
	if len(s.pending) != 0 && candidateBytes >= runLogDeltaBatchBytes {
		if err := s.flush(); err != nil {
			return err
		}
		candidateBytes = incomingBytes
	}
	s.pending = append(s.pending, observations...)
	s.pendingBytes = candidateBytes
	if s.pendingBytes >= runLogDeltaBatchBytes {
		s.stopTimer()
		return s.flush()
	}
	s.startTimer()
	return nil
}

func (s *runLogBatchState) flush() error {
	if len(s.pending) == 0 || s.failed != nil {
		return s.failed
	}
	s.failed = s.sink(s.pending)
	s.pending, s.pendingBytes = nil, 0
	return s.failed
}

func (s *runLogBatchState) startTimer() {
	if s.timerC == nil {
		s.timer.Reset(runLogDeltaBatchDelay)
		s.timerC = s.timer.C
	}
}

func (s *runLogBatchState) stopTimer() {
	s.timerC = nil
	if !s.timer.Stop() {
		select {
		case <-s.timer.C:
		default:
		}
	}
}

func allRunLogDeltas(observations []RunLogPublicObservation) bool {
	return !slices.ContainsFunc(observations, func(observation RunLogPublicObservation) bool { return observation.Kind != "text_append" })
}

func runLogObservationBytes(observations []RunLogPublicObservation) int {
	raw, err := json.Marshal(observations)
	if err != nil {
		return MaxRunLogBatchBytes + 1
	}
	return len(raw)
}
