package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/bridgewire"
)

func TestRunEmitsReadyHeartbeatsAndStopsForMatchingCommand(t *testing.T) {
	config := resolvedTestConfig(t, t.TempDir())
	childInput, parentInput := io.Pipe()
	output := newLockedBuffer()
	stderr := newLockedBuffer()
	result := make(chan error, 1)
	go func() {
		result <- runWithIO(context.Background(), config, newTestLogger(stderr), childInput, output, 5*time.Millisecond)
	}()

	decoder := bridgewire.NewEventDecoder(output)
	ready := decodeEvent(t, decoder, time.Second)
	assertEvent(t, ready, bridgewire.EventReady, 0)
	heartbeat := decodeEvent(t, decoder, time.Second)
	assertEvent(t, heartbeat, bridgewire.EventHeartbeat, 1)

	command := bridgewire.Command{

		Type:    bridgewire.CommandShutdown,
		SpawnID: config.SpawnID,
		Reason:  bridgewire.ReasonMaestroStop,
	}
	if err := bridgewire.EncodeCommand(parentInput, command); err != nil {
		t.Fatalf("EncodeCommand() error = %v", err)
	}
	stopping := decodeEvent(t, decoder, time.Second)
	assertEvent(t, stopping, bridgewire.EventStopping, heartbeat.Seq+1)
	stopped := decodeEvent(t, decoder, time.Second)
	assertEvent(t, stopped, bridgewire.EventStopped, stopping.Seq+1)

	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("runWithIO() error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("runWithIO() did not stop")
	}
	assertProtocolLines(t, output.Bytes(), config.SpawnID)
	assertStructuredLifecycleLogs(t, stderr.Bytes())
	assertLeaseReleased(t, config)
}

func TestRunTreatsStdinEOFAsGracefulShutdown(t *testing.T) {
	config := resolvedTestConfig(t, t.TempDir())
	output := newLockedBuffer()
	err := runWithIO(context.Background(), config, newTestLogger(io.Discard), io.NopCloser(bytes.NewReader(nil)), output, time.Hour)
	if err != nil {
		t.Fatalf("runWithIO() error = %v", err)
	}
	events := decodeAllEvents(t, output.Bytes())
	if len(events) != 2 || events[0].Type != bridgewire.EventStopping || events[1].Type != bridgewire.EventStopped {
		t.Fatalf("events = %#v, want stopping then stopped", events)
	}
	if events[0].Seq != 0 || events[1].Seq != 1 {
		t.Fatalf("event sequences = %d, %d, want 0, 1", events[0].Seq, events[1].Seq)
	}
	assertLeaseReleased(t, config)
}

func TestRunRejectsMismatchedShutdownAndReleasesRuntime(t *testing.T) {
	config := resolvedTestConfig(t, t.TempDir())
	var input bytes.Buffer
	if err := bridgewire.EncodeCommand(&input, bridgewire.Command{

		Type:    bridgewire.CommandShutdown,
		SpawnID: "fedcba9876543210fedcba9876543210",
		Reason:  bridgewire.ReasonMaestroStop,
	}); err != nil {
		t.Fatalf("EncodeCommand() error = %v", err)
	}
	output := newLockedBuffer()
	err := runWithIO(context.Background(), config, newTestLogger(io.Discard), io.NopCloser(&input), output, time.Hour)
	if !errors.Is(err, errSpawnIDMismatch) {
		t.Fatalf("runWithIO() error = %v, want errSpawnIDMismatch", err)
	}
	assertLeaseReleased(t, config)
}

func TestRunCancelsInitializedRuntimeBeforeReady(t *testing.T) {
	tests := []struct {
		name    string
		trigger func(context.CancelFunc, *io.PipeWriter) error
	}{
		{
			name: "shutdown command",
			trigger: func(_ context.CancelFunc, input *io.PipeWriter) error {
				return bridgewire.EncodeCommand(input, bridgewire.Command{

					Type:    bridgewire.CommandShutdown,
					SpawnID: testSpawnID,
					Reason:  bridgewire.ReasonMaestroStop,
				})
			},
		},
		{name: "stdin EOF", trigger: func(_ context.CancelFunc, input *io.PipeWriter) error { return input.Close() }},
		{name: "caller cancellation", trigger: func(cancel context.CancelFunc, _ *io.PipeWriter) error { cancel(); return nil }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			testPreReadyCancellation(t, test.trigger)
		})
	}
}

func testPreReadyCancellation(t *testing.T, trigger func(context.CancelFunc, *io.PipeWriter) error) {
	t.Helper()
	config := resolvedTestConfig(t, t.TempDir())
	started := make(chan struct{})
	release := make(chan struct{})
	open := func(ctx context.Context, config Config) (*bridgeRuntime, error) {
		runtime, err := openRuntime(ctx, config)
		if err != nil {
			return nil, err
		}
		close(started)
		select {
		case <-ctx.Done():
			return runtime, ctx.Err()
		case <-release:
			return runtime, nil
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	childInput, parentInput := io.Pipe()
	output := newLockedBuffer()
	result := make(chan error, 1)
	go func() {
		result <- runLifecycle(ctx, config, newTestLogger(io.Discard), childInput, output, time.Hour, open)
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("initialization did not acquire runtime")
	}
	if err := trigger(cancel, parentInput); err != nil {
		t.Fatalf("trigger shutdown: %v", err)
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("runLifecycle() error = %v", err)
		}
	case <-time.After(time.Second):
		close(release)
		t.Fatal("shutdown did not cancel initialization")
	}
	events := decodeAllEvents(t, output.Bytes())
	if len(events) != 2 || events[0].Type != bridgewire.EventStopping || events[1].Type != bridgewire.EventStopped {
		t.Fatalf("events = %#v, want pre-ready stopping then stopped", events)
	}
	assertLeaseReleased(t, config)
}

func TestRunEmitsStoppingBeforePreReadyCleanup(t *testing.T) {
	config := resolvedTestConfig(t, t.TempDir())
	started := make(chan struct{})
	cleanupStarted := make(chan struct{})
	cleanupRelease := make(chan struct{})
	open := func(ctx context.Context, _ Config) (*bridgeRuntime, error) {
		close(started)
		<-ctx.Done()
		close(cleanupStarted)
		<-cleanupRelease
		return nil, ctx.Err()
	}
	childInput, parentInput := io.Pipe()
	output := newLockedBuffer()
	result := make(chan error, 1)
	go func() {
		result <- runLifecycle(context.Background(), config, newTestLogger(io.Discard), childInput, output, time.Hour, open)
	}()
	<-started
	if err := bridgewire.EncodeCommand(parentInput, bridgewire.Command{

		Type:    bridgewire.CommandShutdown,
		SpawnID: config.SpawnID,
		Reason:  bridgewire.ReasonMaestroStop,
	}); err != nil {
		t.Fatalf("EncodeCommand() error = %v", err)
	}

	decoder := bridgewire.NewEventDecoder(output)
	decoded := make(chan bridgewire.Event, 1)
	go func() {
		event, _ := decoder.Decode()
		decoded <- event
	}()
	select {
	case event := <-decoded:
		assertEvent(t, event, bridgewire.EventStopping, 0)
	case <-time.After(100 * time.Millisecond):
		close(cleanupRelease)
		<-result
		t.Fatal("stopping was not emitted before initialization cleanup completed")
	}
	select {
	case <-cleanupStarted:
	case <-time.After(time.Second):
		close(cleanupRelease)
		t.Fatal("initialization cleanup did not start after stopping")
	}
	close(cleanupRelease)
	assertEvent(t, decodeEvent(t, decoder, time.Second), bridgewire.EventStopped, 1)
	if err := <-result; err != nil {
		t.Fatalf("runLifecycle() error = %v", err)
	}
}

func TestRunPreservesCleanupErrorJoinedWithCancellation(t *testing.T) {
	config := resolvedTestConfig(t, t.TempDir())
	cleanupErr := errors.New("fixture cleanup failure")
	started := make(chan struct{})
	open := func(ctx context.Context, _ Config) (*bridgeRuntime, error) {
		close(started)
		<-ctx.Done()
		return nil, errors.Join(ctx.Err(), cleanupErr)
	}
	ctx, cancel := context.WithCancel(context.Background())
	childInput, parentInput := io.Pipe()
	defer parentInput.Close()
	output := newLockedBuffer()
	result := make(chan error, 1)
	go func() {
		result <- runLifecycle(ctx, config, newTestLogger(io.Discard), childInput, output, time.Hour, open)
	}()
	<-started
	cancel()
	if err := <-result; !errors.Is(err, cleanupErr) {
		t.Fatalf("runLifecycle() error = %v, want cleanup error", err)
	}
	events := decodeAllEvents(t, output.Bytes())
	if len(events) != 2 || events[0].Type != bridgewire.EventStopping || events[1].Type != bridgewire.EventStopped {
		t.Fatalf("events = %#v, want stopping then stopped", events)
	}
}

func TestRunTreatsRacingInitializationCancellationAsGraceful(t *testing.T) {
	for attempt := 0; attempt < 100; attempt++ {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		childInput, parentInput := io.Pipe()
		output := newLockedBuffer()
		open := func(ctx context.Context, _ Config) (*bridgeRuntime, error) {
			return nil, ctx.Err()
		}
		err := runLifecycle(ctx, resolvedTestConfig(t, t.TempDir()), newTestLogger(io.Discard), childInput, output, time.Hour, open)
		_ = parentInput.Close()
		if err != nil {
			t.Fatalf("attempt %d runLifecycle() error = %v", attempt, err)
		}
		events := decodeAllEvents(t, output.Bytes())
		if len(events) != 2 || events[0].Type != bridgewire.EventStopping || events[1].Type != bridgewire.EventStopped {
			t.Fatalf("attempt %d events = %#v, want stopping then stopped", attempt, events)
		}
	}
}

func TestRunPreservesMismatchedCommandRacingCancellation(t *testing.T) {
	config := resolvedTestConfig(t, t.TempDir())
	command := bridgewire.Command{

		Type:    bridgewire.CommandShutdown,
		SpawnID: "fedcba9876543210fedcba9876543210",
		Reason:  bridgewire.ReasonMaestroStop,
	}
	open := func(ctx context.Context, _ Config) (*bridgeRuntime, error) {
		return nil, ctx.Err()
	}

	for attempt := 0; attempt < 100; attempt++ {
		var input bytes.Buffer
		if err := bridgewire.EncodeCommand(&input, command); err != nil {
			t.Fatalf("EncodeCommand() error = %v", err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := runLifecycle(ctx, config, newTestLogger(io.Discard), io.NopCloser(&input), io.Discard, time.Hour, open)
		if !errors.Is(err, errSpawnIDMismatch) {
			t.Fatalf("attempt %d runLifecycle() error = %v, want errSpawnIDMismatch", attempt, err)
		}
	}
}

func TestRunReleasesRuntimeWhenReadyWriteFails(t *testing.T) {
	config := resolvedTestConfig(t, t.TempDir())
	childInput, parentInput := io.Pipe()
	defer parentInput.Close()
	err := runWithIO(context.Background(), config, newTestLogger(io.Discard), childInput, failingWriter{}, time.Hour)
	if err == nil {
		t.Fatal("runWithIO() succeeded when protocol output failed")
	}
	assertLeaseReleased(t, config)
}

func TestLifecycleGateSuppressesHeartbeatAfterStopRequest(t *testing.T) {
	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	output := newLockedBuffer()
	serializer := startEventSerializer(cancel, testSpawnID, output)
	events := newLifecycleEvents(serializer)
	if emitted, err := events.emitReady(context.Background()); err != nil || !emitted {
		t.Fatalf("emitReady() = %v, %v", emitted, err)
	}

	const producers = 32
	start := make(chan struct{})
	results := make(chan error, producers)
	for range producers {
		go func() {
			<-start
			_, err := events.emitHeartbeat(context.Background())
			results <- err
		}()
	}
	close(start)
	events.requestStop()
	for range producers {
		if err := <-results; err != nil {
			t.Fatalf("emitHeartbeat() error = %v", err)
		}
	}
	if err := events.emitStopping(); err != nil {
		t.Fatalf("emitStopping() error = %v", err)
	}
	for range producers {
		if emitted, err := events.emitHeartbeat(context.Background()); err != nil || emitted {
			t.Fatalf("emitHeartbeat() after stop = %v, %v", emitted, err)
		}
	}
	if err := events.emitStopped(); err != nil {
		t.Fatalf("emitStopped() error = %v", err)
	}
	serializer.close()

	eventsOutput := decodeAllEvents(t, output.Bytes())
	stoppingSeen := false
	for _, event := range eventsOutput {
		if event.Type == bridgewire.EventStopping {
			stoppingSeen = true
			continue
		}
		if stoppingSeen && event.Type == bridgewire.EventHeartbeat {
			t.Fatalf("heartbeat follows stopping: %#v", eventsOutput)
		}
	}
}

func TestEventSerializerSerializesConcurrentIntents(t *testing.T) {
	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	output := newLockedBuffer()
	serializer := startEventSerializer(cancel, testSpawnID, output)

	const producers = 32
	results := make(chan error, producers)
	for range producers {
		go func() {
			results <- serializer.emit(bridgewire.EventHeartbeat)
		}()
	}
	for range producers {
		if err := <-results; err != nil {
			t.Fatalf("emit() error = %v", err)
		}
	}
	serializer.close()

	events := decodeAllEvents(t, output.Bytes())
	if len(events) != producers {
		t.Fatalf("event count = %d, want %d", len(events), producers)
	}
	for index, event := range events {
		if event.Type != bridgewire.EventHeartbeat || event.Seq != uint64(index) {
			t.Fatalf("event %d = %#v", index, event)
		}
	}
}

func newTestLogger(output io.Writer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(output, nil)).With(
		"component", "bridge",
		"pid", os.Getpid(),
		"spawn_id", testSpawnID,
	)
}

func decodeEvent(t *testing.T, decoder *bridgewire.EventDecoder, timeout time.Duration) bridgewire.Event {
	t.Helper()
	result := make(chan struct {
		event bridgewire.Event
		err   error
	}, 1)
	go func() {
		event, err := decoder.Decode()
		result <- struct {
			event bridgewire.Event
			err   error
		}{event: event, err: err}
	}()
	select {
	case decoded := <-result:
		if decoded.err != nil {
			t.Fatalf("Decode() error = %v", decoded.err)
		}
		return decoded.event
	case <-time.After(timeout):
		t.Fatal("timed out waiting for protocol event")
		return bridgewire.Event{}
	}
}

func assertEvent(t *testing.T, event bridgewire.Event, eventType string, seq uint64) {
	t.Helper()
	if event.Type != eventType || event.SpawnID != testSpawnID || event.Seq != seq {
		t.Fatalf("event = %#v, want type %q seq %d", event, eventType, seq)
	}
}

func decodeAllEvents(t *testing.T, output []byte) []bridgewire.Event {
	t.Helper()
	decoder := bridgewire.NewEventDecoder(bytes.NewReader(output))
	var events []bridgewire.Event
	for {
		event, err := decoder.Decode()
		if errors.Is(err, io.EOF) {
			return events
		}
		if err != nil {
			t.Fatalf("Decode() error = %v", err)
		}
		events = append(events, event)
	}
}

func assertProtocolLines(t *testing.T, output []byte, spawnID string) {
	t.Helper()
	lines := bytes.Split(bytes.TrimSpace(output), []byte("\n"))
	for index, line := range lines {
		if len(line)+1 > bridgewire.MaxFrameSize {
			t.Fatalf("line %d exceeds frame limit", index)
		}
		var event bridgewire.Event
		if err := json.Unmarshal(line, &event); err != nil {
			t.Fatalf("line %d is not protocol JSON: %v: %q", index, err, line)
		}
		if event.SpawnID != spawnID || event.Seq != uint64(index) {
			t.Fatalf("event %d = %#v", index, event)
		}
	}
}

func assertStructuredLifecycleLogs(t *testing.T, output []byte) {
	t.Helper()
	for _, line := range bytes.Split(bytes.TrimSpace(output), []byte("\n")) {
		var record map[string]any
		if err := json.Unmarshal(line, &record); err != nil {
			t.Fatalf("log is not JSON: %v: %q", err, line)
		}
		for _, field := range []string{"time", "level", "component", "event", "pid", "spawn_id"} {
			if _, ok := record[field]; !ok {
				t.Fatalf("log missing %q: %#v", field, record)
			}
		}
	}
}

func assertLeaseReleased(t *testing.T, config Config) {
	t.Helper()
	runtime, err := openRuntime(context.Background(), config)
	if err != nil {
		t.Fatalf("openRuntime() after shutdown error = %v", err)
	}
	if err := runtime.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(config.DataDir, "bridge.sqlite3")); err != nil {
		t.Fatalf("stat database after shutdown: %v", err)
	}
}

type lockedBuffer struct {
	mu      sync.Mutex
	buffer  bytes.Buffer
	history bytes.Buffer
	ready   chan struct{}
}

func newLockedBuffer() *lockedBuffer {
	return &lockedBuffer{ready: make(chan struct{}, 1)}
}

func (buffer *lockedBuffer) Write(data []byte) (int, error) {
	buffer.mu.Lock()
	defer buffer.mu.Unlock()
	written, err := buffer.buffer.Write(data)
	_, _ = buffer.history.Write(data[:written])
	select {
	case buffer.ready <- struct{}{}:
	default:
	}
	return written, err
}

func (buffer *lockedBuffer) Read(data []byte) (int, error) {
	for {
		buffer.mu.Lock()
		read, err := buffer.buffer.Read(data)
		buffer.mu.Unlock()
		if read != 0 || err != io.EOF {
			return read, err
		}
		<-buffer.ready
	}
}

func (buffer *lockedBuffer) Bytes() []byte {
	buffer.mu.Lock()
	defer buffer.mu.Unlock()
	return append([]byte(nil), buffer.history.Bytes()...)
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("fixture write failure")
}

func TestReadControlRejectsDuplicateSpawnIdentity(t *testing.T) {
	frame := `{"type":"shutdown","spawn_id":"fedcba9876543210fedcba9876543210","spawn_id":"` + testSpawnID + `","reason":"maestro_stop"}` + "\n"
	result := readControl(bytes.NewBufferString(frame), testSpawnID)
	if !errors.Is(result.err, bridgewire.ErrInvalidFrame) || result.reason != "" {
		t.Fatalf("ambiguous command accepted: %+v", result)
	}
}
