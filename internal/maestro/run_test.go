package maestro

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRunSpawnsExactBridgeWithResolvedContract(t *testing.T) {
	binary := buildBridgeFixture(t, "exact bridge ; fixture")
	dataDir := filepath.Join(t.TempDir(), "complete")
	output := newSafeBuffer()
	err := Run(context.Background(), Config{BridgeBin: binary, DataDir: dataDir}, testLogger(output), NewStderrSink(output))
	if err == nil || !strings.Contains(err.Error(), "unexpected") {
		t.Fatalf("Run() error = %v, want unexpected child exit", err)
	}
	pidBytes, readErr := os.ReadFile(filepath.Join(dataDir, "fixture.pid"))
	if readErr != nil {
		t.Fatalf("read fixture pid: %v", readErr)
	}
	if _, parseErr := strconv.Atoi(string(pidBytes)); parseErr != nil {
		t.Fatalf("fixture pid = %q: %v", pidBytes, parseErr)
	}
	records := decodeLogLines(t, output.Bytes())
	spawned := findLogEvent(t, records, "bridge_spawned")
	ready := findLogEvent(t, records, "bridge_ready")
	findLogEvent(t, records, "bridge_heartbeat")
	findLogEvent(t, records, "bridge_health_failed")
	findLogEvent(t, records, "bridge_exited")
	if spawned["spawn_id"] != ready["spawn_id"] || !validTestSpawnID(spawned["spawn_id"]) {
		t.Fatalf("lifecycle spawn identities are invalid: spawned=%#v ready=%#v", spawned, ready)
	}
	if spawned["generation"] != float64(1) || spawned["pid"] != ready["pid"] {
		t.Fatalf("lifecycle identity changed: spawned=%#v ready=%#v", spawned, ready)
	}
	child := findLogEvent(t, records, "fixture_started")
	if child["spawn_id"] != spawned["spawn_id"] || child["component"] != "bridge" {
		t.Fatalf("child log = %#v, spawned = %#v", child, spawned)
	}
}

func TestStartChildConnectsWritableParentStdinToChild(t *testing.T) {
	binary := buildBridgeFixture(t, "bridge-fixture")
	dataDir := filepath.Join(t.TempDir(), "stdin-probe")
	child, err := startChild(Config{BridgeBin: binary, DataDir: dataDir}, 1, strings.Repeat("a", 32))
	if err != nil {
		t.Fatalf("startChild() error = %v", err)
	}
	settled := false
	t.Cleanup(func() {
		if settled {
			return
		}
		_ = child.process.Kill()
		_ = child.command.Wait()
		closeChildPipes(child)
	})
	if _, err := child.stdin.Write([]byte("x")); err != nil {
		t.Fatalf("write child stdin: %v", err)
	}
	waitForFile(t, filepath.Join(dataDir, "stdin.read"))
	if err := child.process.Kill(); err != nil {
		t.Fatalf("kill child: %v", err)
	}
	if err := child.command.Wait(); err == nil {
		t.Fatal("Wait() error = nil after kill")
	}
	closeChildPipes(child)
	settled = true
}

func TestRunCancellationKillsAndWaitsForExactChild(t *testing.T) {
	binary := buildBridgeFixture(t, "bridge-fixture")
	dataDir := filepath.Join(t.TempDir(), "hold")
	output := newSafeBuffer()
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		result <- Run(ctx, Config{BridgeBin: binary, DataDir: dataDir}, testLogger(output), NewStderrSink(output))
	}()
	waitForLogEvent(t, output, "bridge_ready")
	cancel()
	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("Run() error = %v, want graceful stop", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run() did not settle canceled child")
	}
	if err := os.Remove(binary); err != nil {
		t.Fatalf("remove waited child executable: %v", err)
	}
	findLogEvent(t, decodeLogLines(t, output.Bytes()), "bridge_exited")
}

func TestCancelStopsOnlyTheOwnedExactChild(t *testing.T) {
	binary := buildBridgeFixture(t, "bridge-fixture")
	peerData := filepath.Join(t.TempDir(), "hold-peer")
	peer := exec.Command(binary, "--data-dir", peerData, "--spawn-id", strings.Repeat("a", 32))
	if err := peer.Start(); err != nil {
		t.Fatalf("start peer fixture: %v", err)
	}
	t.Cleanup(func() {
		_ = peer.Process.Kill()
		_ = peer.Wait()
	})
	peerAlive := filepath.Join(peerData, "peer.alive")
	waitForFile(t, peerAlive)

	output := newSafeBuffer()
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		result <- Run(ctx, Config{BridgeBin: binary, DataDir: filepath.Join(t.TempDir(), "hold")}, testLogger(output), NewStderrSink(output))
	}()
	waitForLogEvent(t, output, "bridge_ready")
	cancel()
	if err := <-result; err != nil {
		t.Fatalf("Run() error = %v, want graceful stop", err)
	}
	before, err := os.ReadFile(peerAlive)
	if err != nil {
		t.Fatalf("read peer heartbeat: %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	after, err := os.ReadFile(peerAlive)
	if err != nil || bytes.Equal(before, after) {
		t.Fatalf("peer did not survive another child's settlement: before=%q after=%q err=%v", before, after, err)
	}
}

func TestRunRejectsProtocolHealthFailuresAndSettlesChild(t *testing.T) {
	binary := buildBridgeFixture(t, "bridge-fixture")
	for _, mode := range []string{"mismatch", "regression", "malformed", "unknown-version", "missing-field", "early-eof", "oversized"} {
		t.Run(mode, func(t *testing.T) {
			output := newSafeBuffer()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			err := Run(ctx, Config{BridgeBin: binary, DataDir: filepath.Join(t.TempDir(), mode)}, testLogger(output), NewStderrSink(output))
			if err == nil || errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("Run() error = %v, want protocol failure", err)
			}
			records := decodeLogLines(t, output.Bytes())
			failure := findLogEvent(t, records, "bridge_health_failed")
			if failure["reason"] != "invalid_protocol" {
				t.Fatalf("health failure = %#v", failure)
			}
			findLogEvent(t, records, "bridge_exited")
		})
	}
}

func TestAwaitFirstOutcomePrioritizesReadyProtocolFailureOverCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	protocolDone := make(chan protocolResult, 1)
	protocolDone <- protocolResult{err: errUnexpectedEOF}
	observation := awaitFirstOutcome(ctx, protocolDone, make(chan error), make(chan error))
	if !observation.protocolRead || !errors.Is(observation.outcome, errUnexpectedEOF) {
		t.Fatalf("observation = %#v, want pre-settlement protocol failure", observation)
	}
}

func TestAwaitFirstOutcomeDoesNotReclassifyObservedWaitAsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	protocolDone := make(chan protocolResult, 1)
	protocolDone <- protocolResult{terminal: true}
	waitDone := make(chan error, 1)
	waitDone <- nil

	observation := awaitFirstOutcomeWithWaitObserved(
		ctx,
		protocolDone,
		make(chan error),
		waitDone,
		cancel,
	)
	if !observation.protocolRead || !observation.protocol.terminal {
		t.Fatalf("observation = %#v, want terminal protocol evidence", observation)
	}
	if !observation.waited || !observation.waitRepresented {
		t.Fatalf("observation = %#v, want represented Wait evidence", observation)
	}
	if errors.Is(observation.outcome, context.Canceled) ||
		observation.outcome == nil || !strings.Contains(observation.outcome.Error(), "status 0") {
		t.Fatalf("observation outcome = %v, want unexpected status 0", observation.outcome)
	}
	if observation.failureReason != "unexpected_exit" {
		t.Fatalf("failure reason = %q, want unexpected_exit", observation.failureReason)
	}
}

func TestTerminalProtocolObservedBeforeCancellationPreservesNaturalExit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	protocolDone := make(chan protocolResult, 1)
	protocolDone <- protocolResult{terminal: true}
	waitDone := make(chan error, 1)
	terminalObserved := make(chan struct{})
	releaseObservation := make(chan struct{})
	result := make(chan childObservation, 1)
	go func() {
		result <- awaitFirstOutcomeWithObservedHooks(
			ctx,
			protocolDone,
			make(chan error),
			waitDone,
			func() {
				cancel()
				close(terminalObserved)
				<-releaseObservation
			},
			nil,
		)
	}()
	<-terminalObserved
	waitDone <- nil
	close(releaseObservation)
	observation := <-result
	if !observation.protocolRead || !observation.protocol.terminal ||
		!observation.waited || !observation.waitRepresented {
		t.Fatalf("observation = %#v, want terminal protocol and represented Wait", observation)
	}
	if errors.Is(observation.outcome, context.Canceled) ||
		observation.outcome == nil || !strings.Contains(observation.outcome.Error(), "status 0") {
		t.Fatalf("observation outcome = %v, want unexpected status 0", observation.outcome)
	}

	input := &writeCountingCloser{}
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
		stdin:   input,
		stdout:  stdout,
		stderr:  stderr,
	}
	logger := testLogger(io.Discard)
	logDone := make(chan error, 1)
	logDone <- nil
	err = settleSupervisionObservation(
		child,
		logger,
		logger,
		newProtocolSettlement(),
		make(chan protocolResult),
		logDone,
		make(chan error),
		observation,
		time.Second,
	)
	if err == nil || !strings.Contains(err.Error(), "status 0") {
		t.Fatalf("settlement error = %v, want unexpected status 0", err)
	}
	if input.writes != 0 {
		t.Fatalf("post-exit shutdown writes = %d, want none", input.writes)
	}
}

func TestObservedTerminalExitSettlesWithoutPostExitShutdownWrite(t *testing.T) {
	input := &writeCountingCloser{}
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
		stdin:   input,
		stdout:  stdout,
		stderr:  stderr,
	}
	logger := testLogger(io.Discard)
	observation := childObservation{
		outcome:          unexpectedExit(nil),
		protocol:         protocolResult{terminal: true},
		protocolRead:     true,
		waited:           true,
		waitRepresented:  true,
		failureOperation: "wait for bridge child",
		failureReason:    "unexpected_exit",
	}
	logDone := make(chan error, 1)
	logDone <- nil

	err = settleSupervisionObservation(
		child,
		logger,
		logger,
		newProtocolSettlement(),
		make(chan protocolResult),
		logDone,
		make(chan error),
		observation,
		time.Second,
	)
	if err == nil || !strings.Contains(err.Error(), "status 0") {
		t.Fatalf("settlement error = %v, want unexpected status 0", err)
	}
	if input.writes != 0 {
		t.Fatalf("post-exit shutdown writes = %d, want none", input.writes)
	}
}

type writeCountingCloser struct {
	writes int
}

func (writer *writeCountingCloser) Write(data []byte) (int, error) {
	writer.writes++
	return len(data), nil
}

func (writer *writeCountingCloser) Close() error {
	return nil
}

func TestSettlePreservesEOFAdjudicatedBeforeKillButDeliveredAfter(t *testing.T) {
	binary := buildBridgeFixture(t, "bridge-fixture")
	child, err := startChild(
		Config{BridgeBin: binary, DataDir: filepath.Join(t.TempDir(), "early-eof")},
		1,
		strings.Repeat("a", 32),
	)
	if err != nil {
		t.Fatalf("startChild() error = %v", err)
	}
	defer closeChildPipes(child)
	output := newSafeBuffer()
	logger := testLogger(output).With(
		"pid", child.pid,
		"spawn_id", child.spawnID,
		"generation", child.generation,
	)
	protocolState := newProtocolSettlement()
	protocolDone := make(chan protocolResult, 1)
	logDone := make(chan error, 1)
	waitDone := make(chan error, 1)
	adjudicated := make(chan struct{})
	deliver := make(chan struct{})
	go func() {
		result := observeProtocol(child.stdout, child, logger, protocolState)
		close(adjudicated)
		<-deliver
		protocolDone <- result
	}()
	go func() { logDone <- drainChildLogs(child.stderr, NewStderrSink(output), logger, child) }()
	go func() { waitDone <- child.command.Wait() }()

	<-adjudicated
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	settled := make(chan error, 1)
	go func() {
		settled <- settleChild(ctx, child, logger, protocolState, protocolDone, logDone, waitDone)
	}()
	select {
	case <-protocolState.killStartedDone:
		close(deliver)
	case <-time.After(time.Second):
		t.Fatal("settlement did not start exact-child kill")
	}
	select {
	case err := <-settled:
		if !errors.Is(err, errUnexpectedEOF) {
			t.Fatalf("settleChild() error = %v, want pre-kill unexpected EOF", err)
		}
	case <-time.After(time.Second):
		t.Fatal("settlement did not join delayed protocol result")
	}
	failures := findLogEvents(t, decodeLogLines(t, output.Bytes()), "bridge_health_failed")
	if countLogReason(failures, "invalid_protocol") != 1 {
		t.Fatalf("health failures = %#v, want one invalid_protocol", failures)
	}
}

func TestRunPreservesAndLogsMalformedProtocolWhenChildExitsImmediately(t *testing.T) {
	binary := buildBridgeFixture(t, "bridge-fixture")
	for range 10 {
		output := newSafeBuffer()
		err := Run(context.Background(), Config{BridgeBin: binary, DataDir: filepath.Join(t.TempDir(), "malformed-exit")}, testLogger(output), NewStderrSink(output))
		if err == nil || !strings.Contains(err.Error(), "invalid bridge protocol frame") {
			t.Fatalf("Run() error = %v, want malformed protocol evidence", err)
		}
		failures := findLogEvents(t, decodeLogLines(t, output.Bytes()), "bridge_health_failed")
		if countLogReason(failures, "invalid_protocol") != 1 {
			t.Fatalf("health failures = %#v, want one invalid_protocol", failures)
		}
	}
}

func TestSettleChildDrainsWrittenProtocolAndLogsAfterWaitReceipt(t *testing.T) {
	binary := buildBridgeFixture(t, "bridge-fixture")
	child, err := startChild(
		Config{BridgeBin: binary, DataDir: filepath.Join(t.TempDir(), "malformed-exit")},
		1,
		strings.Repeat("a", 32),
	)
	if err != nil {
		t.Fatalf("startChild() error = %v", err)
	}
	defer closeChildPipes(child)

	waitErr := child.command.Wait()
	if waitErr == nil {
		t.Fatal("Wait() error = nil, want fixture exit 7")
	}
	output := newSafeBuffer()
	logger := testLogger(output).With(
		"pid", child.pid,
		"spawn_id", child.spawnID,
		"generation", child.generation,
	)
	settled, waitDone, releaseReaders := settleWithDelayedReaders(child, logger, output, waitErr)
	deadline := time.Now().Add(time.Second)
	for len(waitDone) != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if len(waitDone) != 0 {
		t.Fatal("settlement did not consume the ready Wait receipt")
	}
	close(releaseReaders)

	select {
	case err := <-settled:
		if err == nil || !strings.Contains(err.Error(), "invalid bridge protocol frame") {
			t.Fatalf("settleChild() error = %v, want malformed protocol evidence", err)
		}
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 7 {
			t.Fatalf("settleChild() error = %v, want natural exit status 7 evidence", err)
		}
	case <-time.After(time.Second):
		t.Fatal("settleChild() did not join delayed readers")
	}
	records := decodeLogLines(t, output.Bytes())
	if countLogReason(findLogEvents(t, records, "bridge_health_failed"), "invalid_protocol") != 1 {
		t.Fatalf("records = %#v, want one invalid_protocol failure", records)
	}
	findLogEvent(t, records, "fixture_started")
	findLogEvent(t, records, "bridge_exited")
}

func settleWithDelayedReaders(
	child *childRecord,
	logger *slog.Logger,
	output *safeBuffer,
	waitErr error,
) (<-chan error, chan error, chan struct{}) {
	protocolState := newProtocolSettlement()
	protocolDone := make(chan protocolResult, 1)
	logDone := make(chan error, 1)
	waitDone := make(chan error, 1)
	releaseReaders := make(chan struct{})
	go func() {
		<-releaseReaders
		protocolDone <- observeProtocol(child.stdout, child, logger, protocolState)
	}()
	go func() {
		<-releaseReaders
		logDone <- drainChildLogs(child.stderr, NewStderrSink(output), logger, child)
	}()
	waitDone <- waitErr
	settled := make(chan error, 1)
	go func() {
		settled <- settleChild(context.Background(), child, logger, protocolState, protocolDone, logDone, waitDone)
	}()
	return settled, waitDone, releaseReaders
}

func TestAwaitFirstOutcomeKeepsWaitEvidenceSeparateWhenProtocolWinsRace(t *testing.T) {
	protocolDone := make(chan protocolResult, 1)
	protocolDone <- protocolResult{err: errUnexpectedEOF}
	waitDone := make(chan error, 1)
	waitErr := errors.New("fixture exited 7")
	waitDone <- waitErr
	observation := awaitFirstOutcome(context.Background(), protocolDone, make(chan error), waitDone)
	if !errors.Is(observation.outcome, errUnexpectedEOF) || observation.waitRepresented {
		t.Fatalf("observation = %#v, want protocol outcome with separate Wait evidence", observation)
	}
	if err := waitSettlementError(waitErr, observation.waitRepresented, false); !errors.Is(err, waitErr) {
		t.Fatalf("waitSettlementError() = %v, want natural exit evidence", err)
	}
}

func TestWaitSettlementPreservesNaturalExitWithoutConfirmedSignal(t *testing.T) {
	exitErr := errors.New("fixture exited 7")
	if err := waitSettlementError(exitErr, false, false); !errors.Is(err, exitErr) {
		t.Fatalf("waitSettlementError() = %v, want natural exit evidence", err)
	}
	if err := waitSettlementError(nil, false, false); err == nil || !strings.Contains(err.Error(), "status 0") {
		t.Fatalf("waitSettlementError() = %v, want natural status 0 evidence", err)
	}
	if err := waitSettlementError(exitErr, false, true); err != nil {
		t.Fatalf("waitSettlementError() = %v, want delivered kill suppression", err)
	}
}

func TestKillRequestCannotEraseNaturalNonzeroWaitEvidence(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix permits signaling an exited child before Wait; Windows does not expose that race")
	}
	binary := buildBridgeFixture(t, "bridge-fixture")
	dataDir := filepath.Join(t.TempDir(), "natural-nonzero")
	child, err := startChild(
		Config{BridgeBin: binary, DataDir: dataDir},
		1,
		strings.Repeat("a", 32),
	)
	if err != nil {
		t.Fatalf("startChild() error = %v", err)
	}
	defer closeChildPipes(child)
	waitForFile(t, filepath.Join(dataDir, "natural-exit.ready"))
	time.Sleep(100 * time.Millisecond)

	disposition, killErr := killExactChild(child, testLogger(io.Discard))
	if killErr != nil {
		t.Fatalf("killExactChild() error = %v", killErr)
	}
	if disposition != killDelivered {
		t.Fatalf("killExactChild() disposition = %v, want delivered signal request", disposition)
	}
	waitErr := child.command.Wait()
	var exitErr *exec.ExitError
	if !errors.As(waitErr, &exitErr) || exitErr.ExitCode() != 7 {
		t.Fatalf("Wait() error = %v, want natural exit status 7", waitErr)
	}
	confirmedKill := disposition == killDelivered && waitConfirmsForceKill(child)
	if confirmedKill {
		t.Fatal("natural exit was misclassified as signal termination")
	}
	if err := waitSettlementError(waitErr, false, confirmedKill); !errors.Is(err, waitErr) {
		t.Fatalf("waitSettlementError() = %v, want natural Wait evidence", err)
	}
}

func TestRunClassifiesChildLogSinkFailureSeparatelyFromProtocol(t *testing.T) {
	binary := buildBridgeFixture(t, "bridge-fixture")
	output := newSafeBuffer()
	err := Run(context.Background(), Config{BridgeBin: binary, DataDir: filepath.Join(t.TempDir(), "hold")}, testLogger(output), NewStderrSink(failingLogWriter{}))
	if err == nil || !strings.Contains(err.Error(), "pass through bridge stderr") {
		t.Fatalf("Run() error = %v, want child log sink failure", err)
	}
	failure := findLogEvent(t, decodeLogLines(t, output.Bytes()), "bridge_health_failed")
	if failure["reason"] != "log_io_failure" {
		t.Fatalf("health failure = %#v", failure)
	}
}

func TestRunDrainsProtocolAndChildLogsConcurrently(t *testing.T) {
	binary := buildBridgeFixture(t, "bridge-fixture")
	output := newSafeBuffer()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := Run(ctx, Config{BridgeBin: binary, DataDir: filepath.Join(t.TempDir(), "flood")}, testLogger(output), NewStderrSink(output))
	if err == nil || errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Run() error = %v, want unexpected child exit without deadlock", err)
	}
	records := decodeLogLines(t, output.Bytes())
	var heartbeats, childLogs int
	for _, record := range records {
		switch record["event"] {
		case "bridge_heartbeat":
			heartbeats++
		case "fixture_flood":
			childLogs++
		}
	}
	if heartbeats != 2000 || childLogs != 2000 {
		t.Fatalf("drained heartbeats = %d, child logs = %d; want 2000 each", heartbeats, childLogs)
	}
}

func TestRunAcceptsStrictlyIncreasingNonContiguousSequence(t *testing.T) {
	binary := buildBridgeFixture(t, "bridge-fixture")
	output := newSafeBuffer()
	err := Run(context.Background(), Config{BridgeBin: binary, DataDir: filepath.Join(t.TempDir(), "sparse")}, testLogger(output), NewStderrSink(output))
	if err == nil || strings.Contains(err.Error(), errSequenceInvalid.Error()) {
		t.Fatalf("Run() error = %v, want only unexpected child exit", err)
	}
	findLogEvent(t, decodeLogLines(t, output.Bytes()), "bridge_heartbeat")
}

func TestRunAcceptsPreReadyTerminalLifecycle(t *testing.T) {
	binary := buildBridgeFixture(t, "bridge-fixture")
	output := newSafeBuffer()
	err := Run(context.Background(), Config{BridgeBin: binary, DataDir: filepath.Join(t.TempDir(), "terminal")}, testLogger(output), NewStderrSink(output))
	if err == nil || strings.Contains(err.Error(), errLifecycleInvalid.Error()) {
		t.Fatalf("Run() error = %v, want only unexpected child exit", err)
	}
	records := decodeLogLines(t, output.Bytes())
	findLogEvent(t, records, "bridge_stopping")
	findLogEvent(t, records, "bridge_stopped")
}

func TestRunReencodesInvalidChildLogsWithBoundedExcerpt(t *testing.T) {
	binary := buildBridgeFixture(t, "bridge-fixture")
	for _, mode := range []string{"invalidlog", "oversizedlog"} {
		t.Run(mode, func(t *testing.T) {
			output := newSafeBuffer()
			_ = Run(context.Background(), Config{BridgeBin: binary, DataDir: filepath.Join(t.TempDir(), mode)}, testLogger(output), NewStderrSink(output))
			records := decodeLogLines(t, output.Bytes())
			diagnostic := findLogEvent(t, records, "bridge_log_invalid")
			excerpt, ok := diagnostic["excerpt"].(string)
			if !ok || len(excerpt) > 1024 {
				t.Fatalf("diagnostic excerpt is not bounded: %#v", diagnostic)
			}
			if diagnostic["reason"] == "" {
				t.Fatalf("diagnostic reason missing: %#v", diagnostic)
			}
		})
	}
}

func buildBridgeFixture(t *testing.T, name string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binary := filepath.Join(t.TempDir(), name)
	command := exec.Command("go", "build", "-o", binary, "./testdata/bridgefixture")
	command.Dir = "."
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("build bridge fixture: %v\n%s", err, output)
	}
	return binary
}

func testLogger(output io.Writer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(output, nil)).With("component", "maestro")
}

type safeBuffer struct {
	bytes.Buffer
	lock chan struct{}
}

func newSafeBuffer() *safeBuffer {
	buffer := &safeBuffer{lock: make(chan struct{}, 1)}
	buffer.lock <- struct{}{}
	return buffer
}

func (buffer *safeBuffer) Write(data []byte) (int, error) {
	<-buffer.lock
	defer func() { buffer.lock <- struct{}{} }()
	return buffer.Buffer.Write(data)
}

func (buffer *safeBuffer) Bytes() []byte {
	<-buffer.lock
	defer func() { buffer.lock <- struct{}{} }()
	return bytes.Clone(buffer.Buffer.Bytes())
}

func waitForFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("file was not created: %s", path)
}

func waitForLogEvent(t *testing.T, output *safeBuffer, event string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if bytes.Contains(output.Bytes(), []byte(`"event":"`+event+`"`)) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("did not observe %s in %s", event, output.Bytes())
}

func decodeLogLines(t *testing.T, output []byte) []map[string]any {
	t.Helper()
	lines := bytes.Split(bytes.TrimSpace(output), []byte{'\n'})
	records := make([]map[string]any, 0, len(lines))
	for _, line := range lines {
		var record map[string]any
		if err := json.Unmarshal(line, &record); err != nil {
			t.Fatalf("stderr line is not JSON: %v: %q", err, line)
		}
		records = append(records, record)
	}
	return records
}

func findLogEvent(t *testing.T, records []map[string]any, event string) map[string]any {
	t.Helper()
	matches := findLogEvents(t, records, event)
	return matches[0]
}

func findLogEvents(t *testing.T, records []map[string]any, event string) []map[string]any {
	t.Helper()
	var matches []map[string]any
	for _, record := range records {
		if record["event"] == event {
			matches = append(matches, record)
		}
	}
	if len(matches) == 0 {
		t.Fatalf("event %q not found in %d records", event, len(records))
	}
	return matches
}

func countLogReason(records []map[string]any, reason string) int {
	count := 0
	for _, record := range records {
		if record["reason"] == reason {
			count++
		}
	}
	return count
}

type failingLogWriter struct{}

func (failingLogWriter) Write([]byte) (int, error) {
	return 0, errors.New("fixture log sink failed")
}

func validTestSpawnID(value any) bool {
	spawnID, ok := value.(string)
	if !ok || len(spawnID) != 32 {
		return false
	}
	for _, character := range spawnID {
		if !strings.ContainsRune("0123456789abcdef", character) {
			return false
		}
	}
	return true
}
