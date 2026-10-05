package maestro

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"

	"github.com/almightie0214/igor-theora/internal/bridgewire"
)

var (
	errSpawnIDMismatch  = errors.New("bridge event spawn identity does not match")
	errSequenceInvalid  = errors.New("bridge event sequence is not strictly increasing")
	errUnexpectedEOF    = errors.New("bridge protocol closed unexpectedly")
	errLifecycleInvalid = errors.New("bridge event violates lifecycle order")
)

type protocolResult struct {
	terminal  bool
	err       error
	afterStop bool
	afterKill bool
}

type protocolSettlement struct {
	mu              sync.Mutex
	terminal        bool
	stopStarted     bool
	stopStartedDone chan struct{}
	killStarted     bool
	killStartedDone chan struct{}
}

func newProtocolSettlement() *protocolSettlement {
	return &protocolSettlement{
		stopStartedDone: make(chan struct{}),
		killStartedDone: make(chan struct{}),
	}
}

func (settlement *protocolSettlement) complete(result protocolResult) protocolResult {
	settlement.mu.Lock()
	if result.terminal {
		settlement.terminal = true
		result.afterStop = settlement.stopStarted
	}
	result.afterKill = settlement.killStarted
	settlement.mu.Unlock()
	return result
}

func (settlement *protocolSettlement) startStop() bool {
	settlement.mu.Lock()
	if !settlement.stopStarted {
		settlement.stopStarted = true
		close(settlement.stopStartedDone)
	}
	terminalBeforeStop := settlement.terminal
	settlement.mu.Unlock()
	return terminalBeforeStop
}

func (settlement *protocolSettlement) startKill() {
	settlement.mu.Lock()
	if !settlement.killStarted {
		settlement.killStarted = true
		close(settlement.killStartedDone)
	}
	settlement.mu.Unlock()
}

func observeProtocol(
	reader io.Reader,
	child *childRecord,
	logger *slog.Logger,
	settlement *protocolSettlement,
) (result protocolResult) {
	defer func() {
		if child.cancellation != nil {
			source := cancellationPending
			if result.err != nil {
				source = cancellationProtocol
			}
			child.cancellation.recordOutcome(child, source, result.err)
		}
	}()
	decoder := bridgewire.NewEventDecoder(reader)
	state := stateStarting
	var lastSequence uint64
	first := true
	for {
		event, err := decoder.Decode()
		if errors.Is(err, io.EOF) {
			if state == stateStopped {
				return settlement.complete(protocolResult{terminal: true})
			}
			return settlement.complete(protocolResult{err: errUnexpectedEOF})
		}
		if err != nil {
			return settlement.complete(protocolResult{err: fmt.Errorf("decode bridge event: %w", err)})
		}
		if event.SpawnID != child.spawnID {
			return settlement.complete(protocolResult{err: errSpawnIDMismatch})
		}
		if (first && event.Seq != 0) || (!first && event.Seq <= lastSequence) {
			return settlement.complete(protocolResult{err: errSequenceInvalid})
		}
		first = false
		lastSequence = event.Seq
		next, err := recordEvent(child, logger, state, event)
		if err != nil {
			return settlement.complete(protocolResult{err: err})
		}
		state = next
	}
}

func recordEvent(
	child *childRecord,
	logger *slog.Logger,
	state supervisorState,
	event bridgewire.Event,
) (supervisorState, error) {
	attributes := []any{"event", "bridge_" + event.Type, "seq", event.Seq}
	switch event.Type {
	case bridgewire.EventReady:
		if state != stateStarting {
			return state, errLifecycleInvalid
		}
		if child.recordHeartbeat(child.now()) {
			logger.Info("Bridge ready", attributes...)
		}
		return stateHealthy, nil
	case bridgewire.EventHeartbeat:
		if state != stateHealthy {
			return state, errLifecycleInvalid
		}
		if child.recordHeartbeat(child.now()) {
			logger.Info("Bridge heartbeat", attributes...)
		}
		return stateHealthy, nil
	case bridgewire.EventRestartReady:
		if state != stateHealthy {
			return state, errLifecycleInvalid
		}
		select {
		case child.restartReady <- struct{}{}:
		default:
		}
		return state, nil
	case bridgewire.EventStopping:
		if state != stateStarting && state != stateHealthy {
			return state, errLifecycleInvalid
		}
		logger.Info("Bridge stopping", attributes...)
		return stateStopping, nil
	case bridgewire.EventStopped:
		if state != stateStopping {
			return state, errLifecycleInvalid
		}
		logger.Info("Bridge stopped", attributes...)
		return stateStopped, nil
	default:
		return state, fmt.Errorf("unknown bridge event %q", event.Type)
	}
}
