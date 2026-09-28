package bridge

import (
	"context"
	"crypto/rand"
	"fmt"
	"sync"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// sessionSignal broadcasts owner changes to both admission and approval waits.
// Subscribe before observing owner state to avoid losing a concurrent command.
type sessionSignal struct {
	mu   sync.Mutex
	next chan struct{}
}

func (s *sessionSignal) observe() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.next == nil {
		s.next = make(chan struct{})
	}
	return s.next
}
func (s *sessionSignal) wake() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.next != nil {
		close(s.next)
	}
	s.next = make(chan struct{})
}

type sessionResult struct {
	Request flow.ExecutionRequest
	Result  flow.DispatchResult
}
type sessionObservation struct {
	Active         int
	Reason         string
	LastError      string
	LastRun        string
	AdmissionError string
	lastErrorNode  flow.NodeID
}
type developmentSession struct {
	rt          *bridgeRuntime
	config      DevelopmentSessionConfig
	signal      sessionSignal
	mu          sync.Mutex
	observation sessionObservation
	gates       map[string]*sessionGate
	processes   map[string]*sessionProcess
	done        chan struct{}
	cancel      context.CancelFunc
}

func (s *developmentSession) observe() sessionObservation {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.observation
}

func (s *developmentSession) record(reason string, result *sessionResult, err error, active int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.observation.Active, s.observation.Reason = active, reason
	if result == nil {
		s.observation.AdmissionError = ""
		if err != nil {
			s.observation.AdmissionError = err.Error()
		}
	}
	if result != nil {
		s.observation.LastRun = result.Request.RunID
		if result.Result.Err != nil {
			s.observation.LastError = result.Result.Err.Error()
			s.observation.lastErrorNode = result.Request.Node
		} else if result.Request.Node == s.observation.lastErrorNode {
			s.observation.LastError, s.observation.lastErrorNode = "", ""
		}
	}
}

// Each result triggers new Flow admission immediately. No sibling barrier or
// count ceiling exists; an empty frontier sleeps until a real owner change or
// Flow's next retry deadline. Cancellation fences new claims and joins results.
func (s *developmentSession) run(ctx context.Context) {
	defer close(s.done)
	runner, err := flow.StartExecutionRunner(ctx, s.rt.root.flow, s.config.API.Project, s.executionRunnerPorts())
	if err != nil {
		s.record("runner_failed", nil, err, 0)
		return
	}
	defer runner.Close()
	s.record("waiting", nil, nil, 0)
	for {
		changed := s.signal.observe()
		select {
		case <-ctx.Done():
			s.record("stopped", nil, nil, 0)
			return
		case err = <-runner.Errors():
			s.record("runner_error", nil, err, 0)
		case <-changed:
			runner.Wake()
		}
	}
}

func sessionCommand() string {
	var id [16]byte
	_, _ = rand.Read(id[:])
	return fmt.Sprintf("session-%x", id)
}
