package maestro

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/bridgewire"
)

func TestRunGracefullyStopsHealthyBridgeWithMatchingCommand(t *testing.T) {
	binary := buildBridgeFixture(t, "bridge-fixture")
	dataDir := filepath.Join(t.TempDir(), "graceful")
	output := newSafeBuffer()
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		result <- runWithGracefulTimeout(ctx, Config{BridgeBin: binary, DataDir: dataDir}, testLogger(output), NewStderrSink(output), time.Second)
	}()
	waitForLogEvent(t, output, "bridge_ready")
	cancel()
	if err := awaitRunResult(t, result); err != nil {
		t.Fatalf("Run() error = %v, want graceful stop", err)
	}
	command := assertShutdownCommand(t, dataDir)
	records := decodeLogLines(t, output.Bytes())
	spawned := findLogEvent(t, records, "bridge_spawned")
	if command.SpawnID != spawned["spawn_id"] {
		t.Fatalf("shutdown spawn identity = %q, spawned = %#v", command.SpawnID, spawned)
	}
	findLogEvent(t, records, "bridge_stopping")
	findLogEvent(t, records, "bridge_stopped")
	findLogEvent(t, records, "bridge_exited")
	if len(findLogEvents(t, records, "maestro_stopping")) != 1 || len(findLogEvents(t, records, "maestro_stopped")) != 1 {
		t.Fatalf("maestro stop logs are not idempotent: %#v", records)
	}
	if err := os.Remove(binary); err != nil {
		t.Fatalf("remove waited child executable: %v", err)
	}
}

func TestRunGracefullyStopsBridgeBeforeReady(t *testing.T) {
	binary := buildBridgeFixture(t, "bridge-fixture")
	dataDir := filepath.Join(t.TempDir(), "pre-ready-graceful")
	output := newSafeBuffer()
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		result <- runWithGracefulTimeout(ctx, Config{BridgeBin: binary, DataDir: dataDir}, testLogger(output), NewStderrSink(output), time.Second)
	}()
	waitForFile(t, filepath.Join(dataDir, "fixture.pid"))
	cancel()
	if err := awaitRunResult(t, result); err != nil {
		t.Fatalf("Run() error = %v, want graceful pre-ready stop", err)
	}
	assertShutdownCommand(t, dataDir)
	records := decodeLogLines(t, output.Bytes())
	for _, record := range records {
		if record["event"] == "bridge_ready" {
			t.Fatalf("pre-ready stop emitted ready: %#v", records)
		}
	}
	findLogEvent(t, records, "bridge_stopping")
	findLogEvent(t, records, "bridge_stopped")
}

func TestGracefulDeadlineIncludesBlockedCommandWriteAndForceStopsExactChild(t *testing.T) {
	binary := buildBridgeFixture(t, "bridge-fixture")
	dataDir := filepath.Join(t.TempDir(), "hold")
	child, err := startChild(Config{BridgeBin: binary, DataDir: dataDir}, 1, strings.Repeat("a", 32))
	if err != nil {
		t.Fatalf("startChild() error = %v", err)
	}
	originalInput := child.stdin
	blockedInput := newBlockingWriteCloser()
	child.stdin = blockedInput
	_ = originalInput.Close()
	output := newSafeBuffer()
	logger := testLogger(output).With("pid", child.pid, "spawn_id", child.spawnID, "generation", child.generation)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	started := time.Now()
	if err := superviseChildWithTimeout(ctx, child, logger, testLogger(output), NewStderrSink(output), 50*time.Millisecond); err != nil {
		t.Fatalf("superviseChild() error = %v, want successful force settlement", err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("blocked shutdown write delayed force stop for %v", elapsed)
	}
	if blockedInput.writeCount() != 1 {
		t.Fatalf("shutdown writes = %d, want exactly one", blockedInput.writeCount())
	}
	if !blockedInput.wasClosed() {
		t.Fatal("blocked command writer was not closed and joined")
	}
	if err := os.Remove(binary); err != nil {
		t.Fatalf("remove force-stopped child executable: %v", err)
	}
}

func TestCleanTerminalExitSuppressesOnlyLocallyClosedCommandWrite(t *testing.T) {
	blockedInput := newBlockingWriteCloser()
	stdout, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatalf("open stdout sink: %v", err)
	}
	stderr, err := os.Open(os.DevNull)
	if err != nil {
		_ = stdout.Close()
		t.Fatalf("open stderr sink: %v", err)
	}
	child := &childRecord{
		spawnID: strings.Repeat("a", 32),
		stdin:   blockedInput,
		stdout:  stdout,
		stderr:  stderr,
	}
	protocolState := newProtocolSettlement()
	protocolDone := make(chan protocolResult, 1)
	logDone := make(chan error, 1)
	waitDone := make(chan error, 1)
	result := make(chan error, 1)
	logger := testLogger(io.Discard)
	go func() {
		result <- stopChild(
			child,
			logger,
			logger,
			protocolState,
			protocolDone,
			logDone,
			waitDone,
			childObservation{outcome: context.Canceled},
			time.Second,
		)
	}()
	<-blockedInput.started
	protocolDone <- protocolState.complete(protocolResult{terminal: true})
	logDone <- nil
	waitDone <- nil
	if err := awaitRunResult(t, result); err != nil {
		t.Fatalf("stopChild() error = %v, want benign local-close race", err)
	}
}

func TestForceStopPreservesCommandFailureCompletedBeforeDeadline(t *testing.T) {
	binary := buildBridgeFixture(t, "bridge-fixture")
	dataDir := filepath.Join(t.TempDir(), "hold")
	child, err := startChild(Config{BridgeBin: binary, DataDir: dataDir}, 1, strings.Repeat("a", 32))
	if err != nil {
		t.Fatalf("startChild() error = %v", err)
	}
	originalInput := child.stdin
	writeErr := io.ErrShortWrite
	failingInput := newFailingWriteCloser(writeErr)
	child.stdin = failingInput
	_ = originalInput.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result := make(chan error, 1)
	go func() {
		logger := testLogger(io.Discard)
		result <- superviseChildWithTimeout(ctx, child, logger, logger, NewStderrSink(io.Discard), 100*time.Millisecond)
	}()
	<-failingInput.completed
	if err := awaitRunResult(t, result); !errors.Is(err, writeErr) {
		t.Fatalf("superviseChild() error = %v, want completed command error", err)
	}
	if err := os.Remove(binary); err != nil {
		t.Fatalf("remove force-stopped child executable: %v", err)
	}
}

func TestForceStopPreservesPipeFailureAdjudicatedBeforeBoundary(t *testing.T) {
	binary := buildBridgeFixture(t, "bridge-fixture")
	dataDir := filepath.Join(t.TempDir(), "hold")
	child, err := startChild(Config{BridgeBin: binary, DataDir: dataDir}, 1, strings.Repeat("a", 32))
	if err != nil {
		t.Fatalf("startChild() error = %v", err)
	}
	output := newSafeBuffer()
	logger := testLogger(output).With("pid", child.pid, "spawn_id", child.spawnID, "generation", child.generation)
	protocolState := newProtocolSettlement()
	protocolDone := make(chan protocolResult, 1)
	logDone := make(chan error, 1)
	waitDone := make(chan error, 1)
	go func() { protocolDone <- observeProtocol(child.stdout, child, logger, protocolState) }()
	go func() { logDone <- drainChildLogs(child.stderr, NewStderrSink(output), logger, child) }()
	go func() { waitDone <- child.command.Wait() }()
	waitForLogEvent(t, output, "bridge_ready")

	writeErr := interruptedCommandErrorForTest()
	attempt := newCommandAttempt()
	adjudicated := make(chan struct{})
	publish := make(chan struct{})
	go func() {
		attempt.complete(writeErr)
		close(adjudicated)
		<-publish
		attempt.publish()
	}()
	<-adjudicated

	result := make(chan error, 1)
	go func() {
		result <- stopChildWithCommandAttempt(
			child,
			logger,
			testLogger(output),
			protocolState,
			protocolDone,
			logDone,
			waitDone,
			childObservation{outcome: context.Canceled},
			50*time.Millisecond,
			attempt,
		)
	}()
	select {
	case <-protocolState.killStartedDone:
		close(publish)
	case <-time.After(time.Second):
		t.Fatal("stop did not reach force-kill boundary")
	}
	if err := awaitRunResult(t, result); !errors.Is(err, writeErr) {
		t.Fatalf("stopChild() error = %v, want adjudicated pipe error", err)
	}
	failures := findLogEvents(t, decodeLogLines(t, output.Bytes()), "bridge_health_failed")
	if countLogReason(failures, "control_write_failure") != 1 {
		t.Fatalf("health failures = %#v, want one control_write_failure", failures)
	}
	if err := os.Remove(binary); err != nil {
		t.Fatalf("remove force-stopped child executable: %v", err)
	}
}

func TestRepeatedCancellationSendsOneShutdownCommand(t *testing.T) {
	binary := buildBridgeFixture(t, "bridge-fixture")
	dataDir := filepath.Join(t.TempDir(), "graceful")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		result <- runWithGracefulTimeout(ctx, Config{BridgeBin: binary, DataDir: dataDir}, testLogger(io.Discard), NewStderrSink(io.Discard), time.Second)
	}()
	waitForFile(t, filepath.Join(dataDir, "fixture.pid"))
	for range 10 {
		cancel()
	}
	if err := awaitRunResult(t, result); err != nil {
		t.Fatalf("Run() error = %v, want idempotent graceful stop", err)
	}
	assertShutdownCommand(t, dataDir)
}

func TestStopExitRacePreservesNaturalNonzeroWaitEvidence(t *testing.T) {
	binary := buildBridgeFixture(t, "bridge-fixture")
	dataDir := filepath.Join(t.TempDir(), "stop-exit")
	output := newSafeBuffer()
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		result <- runWithGracefulTimeout(ctx, Config{BridgeBin: binary, DataDir: dataDir}, testLogger(output), NewStderrSink(output), time.Second)
	}()
	waitForLogEvent(t, output, "bridge_ready")
	cancel()
	err := awaitRunResult(t, result)
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 7 {
		t.Fatalf("Run() error = %v, want natural exit status 7 evidence", err)
	}
	assertShutdownCommand(t, dataDir)
}

func awaitRunResult(t *testing.T, result <-chan error) error {
	t.Helper()
	select {
	case err := <-result:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("supervisor did not settle child")
		return nil
	}
}

func assertShutdownCommand(t *testing.T, dataDir string) bridgewire.Command {
	t.Helper()
	contents, err := os.ReadFile(filepath.Join(dataDir, "shutdown.command"))
	if err != nil {
		t.Fatalf("read shutdown command: %v", err)
	}
	var command bridgewire.Command
	if err := json.Unmarshal(contents, &command); err != nil {
		t.Fatalf("decode shutdown command: %v", err)
	}
	if command.Version != bridgewire.Version || command.Type != bridgewire.CommandShutdown ||
		command.Reason != bridgewire.ReasonMaestroStop || !bridgewire.ValidSpawnID(command.SpawnID) {
		t.Fatalf("shutdown command = %#v", command)
	}
	return command
}

type blockingWriteCloser struct {
	started chan struct{}
	closed  chan struct{}
	once    sync.Once
	mu      sync.Mutex
	writes  int
}

func newBlockingWriteCloser() *blockingWriteCloser {
	return &blockingWriteCloser{started: make(chan struct{}), closed: make(chan struct{})}
}

func (writer *blockingWriteCloser) Write(data []byte) (int, error) {
	writer.mu.Lock()
	writer.writes++
	if writer.writes == 1 {
		close(writer.started)
	}
	writer.mu.Unlock()
	<-writer.closed
	return 0, os.ErrClosed
}

func (writer *blockingWriteCloser) Close() error {
	writer.once.Do(func() { close(writer.closed) })
	return nil
}

func (writer *blockingWriteCloser) writeCount() int {
	writer.mu.Lock()
	defer writer.mu.Unlock()
	return writer.writes
}

func (writer *blockingWriteCloser) wasClosed() bool {
	select {
	case <-writer.closed:
		return true
	default:
		return false
	}
}

type failingWriteCloser struct {
	err       error
	completed chan struct{}
}

func newFailingWriteCloser(err error) *failingWriteCloser {
	return &failingWriteCloser{err: err, completed: make(chan struct{})}
}

func (writer *failingWriteCloser) Write([]byte) (int, error) {
	close(writer.completed)
	return 0, writer.err
}

func (writer *failingWriteCloser) Close() error {
	return nil
}
