package bridge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"

	"github.com/almightie0214/igor-theora/internal/bridgewire"
)

var errSpawnIDMismatch = errors.New("bridge shutdown spawn identity does not match")

type eventIntent struct {
	eventType string
	result    chan error
}

type eventSerializer struct {
	spawnID string
	intents chan eventIntent
	done    chan struct{}
}

func startEventSerializer(cancel context.CancelFunc, spawnID string, output io.Writer) *eventSerializer {
	serializer := &eventSerializer{
		spawnID: spawnID,
		intents: make(chan eventIntent),
		done:    make(chan struct{}),
	}
	go serializer.run(cancel, output)
	return serializer
}

func (serializer *eventSerializer) run(cancel context.CancelFunc, output io.Writer) {
	defer close(serializer.done)
	var sequence uint64
	var writeErr error
	for intent := range serializer.intents {
		if writeErr == nil {
			writeErr = bridgewire.EncodeEvent(output, bridgewire.Event{

				Type:    intent.eventType,
				SpawnID: serializer.spawnID,
				Seq:     sequence,
			})
			if writeErr == nil {
				sequence++
			} else {
				cancel()
			}
		}
		intent.result <- writeErr
	}
}

func (serializer *eventSerializer) emit(eventType string) error {
	result := make(chan error, 1)
	serializer.intents <- eventIntent{eventType: eventType, result: result}
	return <-result
}

func (serializer *eventSerializer) close() {
	close(serializer.intents)
	<-serializer.done
}

type lifecycleEvents struct {
	mu              sync.Mutex
	serializer      *eventSerializer
	prepareRestart  func() bool
	ready           bool
	stopping        bool
	stoppingEmitted bool
	stoppingErr     error
	stopped         bool
	failed          bool
}

func newLifecycleEvents(serializer *eventSerializer) *lifecycleEvents {
	return &lifecycleEvents{serializer: serializer}
}

func (events *lifecycleEvents) emitReady(ctx context.Context) (bool, error) {
	events.mu.Lock()
	defer events.mu.Unlock()
	if events.stopping || ctx.Err() != nil {
		events.stopping = true
		return false, nil
	}
	err := events.serializer.emit(bridgewire.EventReady)
	events.ready = err == nil
	return true, err
}

func (events *lifecycleEvents) emitHeartbeat(ctx context.Context) (bool, error) {
	events.mu.Lock()
	defer events.mu.Unlock()
	if !events.ready || events.stopping || ctx.Err() != nil {
		events.stopping = events.stopping || ctx.Err() != nil
		return false, nil
	}
	return true, events.serializer.emit(bridgewire.EventHeartbeat)
}

func (events *lifecycleEvents) requestStop() {
	events.mu.Lock()
	if !events.failed {
		events.stopping = true
	}
	events.mu.Unlock()
}

func (events *lifecycleEvents) emitStopping() error {
	events.mu.Lock()
	defer events.mu.Unlock()
	if events.failed {
		return nil
	}
	events.stopping = true
	if events.stoppingEmitted {
		return events.stoppingErr
	}
	events.stoppingEmitted = true
	events.stoppingErr = events.serializer.emit(bridgewire.EventStopping)
	return events.stoppingErr
}

func (events *lifecycleEvents) emitStopped() error {
	events.mu.Lock()
	defer events.mu.Unlock()
	if events.stopped {
		return nil
	}
	events.stopped = true
	return events.serializer.emit(bridgewire.EventStopped)
}

func (events *lifecycleEvents) fail() {
	events.mu.Lock()
	events.failed = true
	events.stopping = true
	events.mu.Unlock()
}

func (events *lifecycleEvents) terminalRequested() bool {
	events.mu.Lock()
	defer events.mu.Unlock()
	return events.stopping || events.failed
}

type controlResult struct {
	reason string
	err    error
}

type controlWatcher struct {
	input         io.ReadCloser
	result        <-chan controlResult
	done          chan struct{}
	closeOnce     sync.Once
	locallyClosed atomic.Bool
}

func startControlWatcher(
	input io.ReadCloser,
	spawnID string,
	events *lifecycleEvents,
	cancel context.CancelFunc,
) *controlWatcher {
	result := make(chan controlResult, 1)
	watcher := &controlWatcher{input: input, result: result, done: make(chan struct{})}
	go func() {
		defer close(watcher.done)
		decoded := readControl(input, spawnID, events.requestRestart)
		if watcher.locallyClosed.Load() && localCloseError(decoded.err) {
			decoded = controlResult{reason: "context_canceled"}
		}
		if decoded.err == nil {
			_ = events.emitStopping()
		} else {
			events.fail()
		}
		result <- decoded
		cancel()
	}()
	return watcher
}

func (watcher *controlWatcher) closeInput() {
	watcher.closeOnce.Do(func() {
		watcher.locallyClosed.Store(true)
		_ = watcher.input.Close()
	})
}

func localCloseError(err error) bool {
	return errors.Is(err, os.ErrClosed) || errors.Is(err, io.ErrClosedPipe)
}

func readControl(input io.Reader, spawnID string, prepare ...func() error) controlResult {
	decoder := bridgewire.NewCommandDecoder(input)
	for {
		command, err := decoder.Decode()
		if errors.Is(err, io.EOF) {
			return controlResult{reason: "stdin_eof"}
		}
		if err != nil {
			return controlResult{err: fmt.Errorf("read bridge control command: %w", err)}
		}
		if command.SpawnID != spawnID {
			return controlResult{err: errSpawnIDMismatch}
		}
		if command.Type == bridgewire.CommandPrepareRestart {
			if len(prepare) != 0 {
				if err := prepare[0](); err != nil {
					return controlResult{err: err}
				}
			}
			continue
		}
		return controlResult{reason: command.Reason}
	}
}
