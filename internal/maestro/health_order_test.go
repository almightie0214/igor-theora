package maestro

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLateHealthSettlesOwnedChildBeforeWatcherResumes(t *testing.T) {
	binary := buildBridgeFixture(t, "bridge-fixture")
	for _, mode := range []string{"late-ready", "late-heartbeat"} {
		t.Run(mode, func(t *testing.T) { assertLateOwnedChild(t, binary, mode) })
	}
}

func TestOperatorBeforeProtocolFailureStillSendsOwnedShutdown(t *testing.T) {
	binary := buildBridgeFixture(t, "bridge-fixture")
	dataDir := filepath.Join(t.TempDir(), "operator-protocol")
	output := newSafeBuffer()
	ctx, cancel := context.WithCancelCause(context.Background())
	result := make(chan error, 1)
	joined := false
	t.Cleanup(func() {
		cancel(context.Canceled)
		if !joined {
			_ = awaitRunResult(t, result)
		}
	})
	go func() {
		result <- runSupervisor(ctx, Config{BridgeBin: binary, DataDir: dataDir}, testLogger(output),
			NewStderrSink(output), defaultSupervisorSettings(), defaultSupervisorDependencies())
	}()
	waitForFile(t, filepath.Join(dataDir, "fixture.pid"))
	cancel(nonComparableCause{parts: []string{"operator", "first"}})
	if err := os.WriteFile(filepath.Join(dataDir, "release"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	err := awaitRunResult(t, result)
	joined = true
	if err == nil || !strings.Contains(err.Error(), "decode bridge event") {
		t.Fatalf("result = %v, want independent protocol failure preserved", err)
	}
	receipt, readErr := os.ReadFile(filepath.Join(dataDir, "shutdown.command"))
	if readErr != nil {
		t.Fatal(readErr)
	}
	var command map[string]any
	if err := json.Unmarshal(receipt, &command); err != nil {
		t.Fatal(err)
	}
	records := decodeLogLines(t, output.Bytes())
	spawned := findLogEvent(t, records, "bridge_spawned")
	if command["spawn_id"] != spawned["spawn_id"] || command["type"] != "shutdown" {
		t.Fatalf("shutdown receipt = %s, spawned = %#v", receipt, spawned)
	}
	findLogEvent(t, records, "maestro_stopping")
	findLogEvent(t, records, "bridge_exited")
}

func assertLateOwnedChild(t *testing.T, binary, mode string) {
	t.Helper()
	dataDir := filepath.Join(t.TempDir(), mode)
	child, err := startChild(Config{BridgeBin: binary, DataDir: dataDir}, 1, strings.Repeat("a", 32))
	if err != nil {
		t.Fatal(err)
	}
	base := time.Unix(1_700_000_000, 0)
	clock := newPausedWatcherClock(base)
	child.clock, child.started = clock, base
	ctx, cancel := context.WithCancel(context.Background())
	output := newSafeBuffer()
	result := make(chan error, 1)
	joined := false
	t.Cleanup(func() {
		clock.resume()
		cancel()
		if !joined {
			_ = awaitRunResult(t, result)
		}
	})
	go func() {
		logger := testLogger(output)
		result <- superviseChildWithHealth(ctx, child, logger, logger, NewStderrSink(output),
			50*time.Millisecond, time.Second, time.Second, clock)
	}()
	<-clock.paused
	waitForFile(t, filepath.Join(dataDir, "fixture.pid"))
	if mode == "late-heartbeat" {
		waitForLogEvent(t, output, "bridge_ready")
	}
	clock.advance(base.Add(30 * time.Second))
	if err := os.WriteFile(filepath.Join(dataDir, "release"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// Wait and pipe settlement complete while the health watcher is still paused.
	waitForLogEvent(t, output, "bridge_exited")
	clock.resume()
	err = awaitRunResult(t, result)
	joined = true
	assertLateChildResult(t, child, mode, base.Add(time.Second), err)
}

func assertLateChildResult(t *testing.T, child *childRecord, mode string, deadline time.Time, err error) {
	t.Helper()
	want, reason := errStartupTimeout, "startup_timeout"
	if mode == "late-heartbeat" {
		want, reason = errHeartbeatTimeout, "heartbeat_timeout"
	}
	if !errors.Is(err, want) || classifiedFailureReason(err) != reason {
		t.Fatalf("result = %v (%s), want %s", err, classifiedFailureReason(err), reason)
	}
	if !child.failureTime(time.Time{}).Equal(deadline) || child.command.ProcessState == nil {
		t.Fatalf("failure time = %v, Wait = %v", child.failureTime(time.Time{}), child.command.ProcessState)
	}
	if _, err := child.stdout.Read(make([]byte, 1)); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("stdout not closed after join: %v", err)
	}
	if _, err := child.stderr.Read(make([]byte, 1)); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("stderr not closed after join: %v", err)
	}
}

// Pause at timer installation, after the watcher's initial health check. The
// test can then advance monotonic time and run the other producers first.
type pausedWatcherClock struct {
	mu        sync.Mutex
	now       time.Time
	paused    chan struct{}
	released  chan struct{}
	once      sync.Once
	installed sync.Once
}

func newPausedWatcherClock(now time.Time) *pausedWatcherClock {
	return &pausedWatcherClock{now: now, paused: make(chan struct{}), released: make(chan struct{})}
}

func (clock *pausedWatcherClock) Now() time.Time {
	clock.mu.Lock()
	defer clock.mu.Unlock()
	return clock.now
}

func (clock *pausedWatcherClock) After(time.Duration) <-chan time.Time {
	clock.installed.Do(func() { close(clock.paused) })
	<-clock.released
	return make(chan time.Time)
}

func (clock *pausedWatcherClock) advance(now time.Time) {
	clock.mu.Lock()
	clock.now = now
	clock.mu.Unlock()
}

func (clock *pausedWatcherClock) resume() {
	clock.once.Do(func() { close(clock.released) })
}
