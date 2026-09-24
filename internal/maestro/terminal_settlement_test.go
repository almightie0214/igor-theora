package maestro

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTerminalFirstCancellationForceStopsOwnedChild(t *testing.T) {
	fixture := startTerminalChildFixture(t, "terminal-hold", false)
	observation := fixture.observeCancellationAfterTerminal(t)
	if !errors.Is(observation.outcome, context.Canceled) ||
		!observation.protocolRead || !observation.protocol.terminal || observation.waited {
		t.Fatalf("observation = %#v, want cancellation with terminal evidence and pending Wait", observation)
	}

	started := time.Now()
	if err := fixture.settle(observation, 50*time.Millisecond); err != nil {
		t.Fatalf("settlement error = %v, want bounded force settlement", err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("terminal-first settlement took %v", elapsed)
	}
	if !waitConfirmsForceKill(fixture.child) {
		t.Fatal("Wait evidence does not confirm exact-child force stop")
	}
	if fixture.child.command.ProcessState == nil {
		t.Fatal("owned child has no Wait receipt")
	}
	fixture.settled = true
}

func TestAdjudicatedTerminalBeforeDelayedPublishPreventsShutdownWrite(t *testing.T) {
	fixture := startTerminalChildFixtureWithDelayedProtocol(t, "terminal-release", true)
	<-fixture.protocolAdjudicated

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	observation := awaitFirstOutcome(ctx, fixture.protocolDone, fixture.logDone, fixture.waitDone)
	if observation.protocolRead {
		t.Fatalf("observation = %#v, want terminal publish still pending", observation)
	}

	settled := make(chan error, 1)
	go func() { settled <- fixture.settle(observation, time.Second) }()
	<-fixture.protocolState.stopStartedDone
	fixture.releaseProtocolPublish()
	if err := os.WriteFile(filepath.Join(fixture.dataDir, "release"), nil, 0o600); err != nil {
		t.Fatalf("release child: %v", err)
	}
	if err := <-settled; err == nil || !strings.Contains(err.Error(), "status 0") {
		t.Fatalf("settlement error = %v, want unexpected natural status 0", err)
	}
	if fixture.input.writes != 0 {
		t.Fatalf("post-terminal shutdown writes = %d, want none", fixture.input.writes)
	}
	fixture.settled = true
}

func TestTerminalFirstNaturalExitRemainsUnexpectedWithoutShutdownWrite(t *testing.T) {
	fixture := startTerminalChildFixture(t, "terminal-release", true)
	observation := fixture.observeCancellationAfterTerminal(t)
	if err := os.WriteFile(filepath.Join(fixture.dataDir, "release"), nil, 0o600); err != nil {
		t.Fatalf("release child: %v", err)
	}

	err := fixture.settle(observation, time.Second)
	if err == nil || !strings.Contains(err.Error(), "status 0") {
		t.Fatalf("settlement error = %v, want unexpected natural status 0", err)
	}
	if fixture.input.writes != 0 {
		t.Fatalf("post-terminal shutdown writes = %d, want none", fixture.input.writes)
	}
	if fixture.child.command.ProcessState == nil {
		t.Fatal("owned child has no Wait receipt")
	}
	fixture.settled = true
}

func TestTerminalProtocolObservedBeforeCancellationPreservesNaturalExit(t *testing.T) {
	observation := observeTerminalThenNaturalWait()
	assertNaturalTerminalWait(t, observation)

	child, input := childWithCountingInput(t)
	logger := testLogger(io.Discard)
	logDone := make(chan error, 1)
	logDone <- nil
	err := settleSupervisionObservation(
		child, logger, logger, newProtocolSettlement(), make(chan protocolResult),
		logDone, make(chan error), observation, time.Second,
	)
	if err == nil || !strings.Contains(err.Error(), "status 0") {
		t.Fatalf("settlement error = %v, want unexpected status 0", err)
	}
	if input.writes != 0 {
		t.Fatalf("post-exit shutdown writes = %d, want none", input.writes)
	}
}

func TestObservedTerminalExitSettlesWithoutPostExitShutdownWrite(t *testing.T) {
	child, input := childWithCountingInput(t)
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
	err := settleSupervisionObservation(
		child, logger, logger, newProtocolSettlement(), make(chan protocolResult),
		logDone, make(chan error), observation, time.Second,
	)
	if err == nil || !strings.Contains(err.Error(), "status 0") {
		t.Fatalf("settlement error = %v, want unexpected status 0", err)
	}
	if input.writes != 0 {
		t.Fatalf("post-exit shutdown writes = %d, want none", input.writes)
	}
}

func TestKillFailureAfterWaitIsAnExitRaceNotSettlementFailure(t *testing.T) {
	binary := buildBridgeFixture(t, "bridge-fixture")
	dataDir := filepath.Join(t.TempDir(), "natural-nonzero")
	child, err := startChild(
		Config{BridgeBin: binary, DataDir: dataDir},
		1,
		strings.Repeat("a", 32),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer closeChildPipes(child)
	waitForFile(t, filepath.Join(dataDir, "natural-exit.ready"))
	if err := child.command.Wait(); err == nil {
		t.Fatal("fixture exit was reported successful")
	}
	output := newSafeBuffer()
	if err := settleKillFailure(child, testLogger(output), errors.New("TerminateProcess: Access is denied")); err != nil {
		t.Fatalf("settleKillFailure() error = %v, want observed exit race", err)
	}
	records := decodeLogLines(t, output.Bytes())
	findLogEvent(t, records, "bridge_kill_race_settled")
	for _, record := range records {
		if record["event"] == "bridge_health_failed" && record["reason"] == "settlement_failure" {
			t.Fatalf("kill race became settlement failure: %#v", records)
		}
	}
}

type terminalChildFixture struct {
	child               *childRecord
	logger              *slog.Logger
	protocolState       *protocolSettlement
	protocolDone        chan protocolResult
	logDone             chan error
	waitDone            chan error
	dataDir             string
	input               *writeCountingCloser
	protocolAdjudicated chan struct{}
	publishProtocol     chan struct{}
	publishOnce         sync.Once
	settled             bool
}

func startTerminalChildFixture(t *testing.T, mode string, countWrites bool) *terminalChildFixture {
	t.Helper()
	return startTerminalChildFixtureWithPublishGate(t, mode, countWrites, false)
}

func startTerminalChildFixtureWithDelayedProtocol(t *testing.T, mode string, countWrites bool) *terminalChildFixture {
	t.Helper()
	return startTerminalChildFixtureWithPublishGate(t, mode, countWrites, true)
}

func startTerminalChildFixtureWithPublishGate(
	t *testing.T,
	mode string,
	countWrites bool,
	delayPublish bool,
) *terminalChildFixture {
	t.Helper()
	binary := buildBridgeFixture(t, "bridge-fixture")
	dataDir := filepath.Join(t.TempDir(), mode)
	child, err := startChild(
		Config{BridgeBin: binary, DataDir: dataDir},
		1,
		strings.Repeat("a", 32),
	)
	if err != nil {
		t.Fatalf("startChild() error = %v", err)
	}
	fixture := &terminalChildFixture{
		child: child, logger: testLogger(io.Discard), protocolState: newProtocolSettlement(), dataDir: dataDir,
		protocolDone: make(chan protocolResult, 1), logDone: make(chan error, 1), waitDone: make(chan error, 1),
	}
	if countWrites {
		fixture.input = &writeCountingCloser{Writer: child.stdin}
		child.stdin = fixture.input
	}
	if delayPublish {
		fixture.protocolAdjudicated = make(chan struct{})
		fixture.publishProtocol = make(chan struct{})
	}
	t.Cleanup(func() {
		if fixture.settled {
			return
		}
		fixture.releaseProtocolPublish()
		_ = child.process.Kill()
		if child.command.ProcessState == nil {
			<-fixture.waitDone
		}
		closeChildPipes(child)
	})
	go func() {
		result := observeProtocol(child.stdout, child, fixture.logger, fixture.protocolState)
		if delayPublish {
			close(fixture.protocolAdjudicated)
			<-fixture.publishProtocol
		}
		fixture.protocolDone <- result
	}()
	go func() {
		fixture.logDone <- drainChildLogs(child.stderr, NewStderrSink(io.Discard), fixture.logger, child)
	}()
	go func() { fixture.waitDone <- child.command.Wait() }()
	return fixture
}

func (fixture *terminalChildFixture) releaseProtocolPublish() {
	if fixture.publishProtocol != nil {
		fixture.publishOnce.Do(func() { close(fixture.publishProtocol) })
	}
}

func (fixture *terminalChildFixture) observeCancellationAfterTerminal(t *testing.T) childObservation {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	terminalObserved := make(chan struct{})
	result := make(chan childObservation, 1)
	go func() {
		result <- awaitFirstOutcomeWithObservedHooks(
			ctx, fixture.protocolDone, fixture.logDone, fixture.waitDone,
			func() { cancel(); close(terminalObserved) }, nil, nil,
		)
	}()
	select {
	case <-terminalObserved:
	case <-time.After(5 * time.Second):
		t.Fatal("did not observe terminal protocol from owned child")
	}
	select {
	case observation := <-result:
		return observation
	case <-time.After(time.Second):
		t.Fatal("operator cancellation was ignored while Wait remained pending")
		return childObservation{}
	}
}

func (fixture *terminalChildFixture) settle(observation childObservation, timeout time.Duration) error {
	return settleSupervisionObservation(
		fixture.child, fixture.logger, fixture.logger, fixture.protocolState,
		fixture.protocolDone, fixture.logDone, fixture.waitDone, observation, timeout,
	)
}

func observeTerminalThenNaturalWait() childObservation {
	ctx, cancel := context.WithCancel(context.Background())
	protocolDone := make(chan protocolResult, 1)
	protocolDone <- protocolResult{terminal: true}
	waitDone := make(chan error, 1)
	terminalObserved := make(chan struct{})
	releaseObservation := make(chan struct{})
	result := make(chan childObservation, 1)
	go func() {
		result <- awaitFirstOutcomeWithObservedHooks(
			ctx, protocolDone, make(chan error), waitDone,
			func() { cancel(); close(terminalObserved); <-releaseObservation }, nil, nil,
		)
	}()
	<-terminalObserved
	waitDone <- nil
	close(releaseObservation)
	return <-result
}

func assertNaturalTerminalWait(t *testing.T, observation childObservation) {
	t.Helper()
	if !observation.protocolRead || !observation.protocol.terminal ||
		!observation.waited || !observation.waitRepresented {
		t.Fatalf("observation = %#v, want terminal protocol and represented Wait", observation)
	}
	if errors.Is(observation.outcome, context.Canceled) ||
		observation.outcome == nil || !strings.Contains(observation.outcome.Error(), "status 0") {
		t.Fatalf("observation outcome = %v, want unexpected status 0", observation.outcome)
	}
}

func childWithCountingInput(t *testing.T) (*childRecord, *writeCountingCloser) {
	t.Helper()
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
	return &childRecord{
		spawnID: strings.Repeat("a", 32), stdin: input, stdout: stdout, stderr: stderr,
	}, input
}

type writeCountingCloser struct {
	io.Writer
	writes int
}

func (writer *writeCountingCloser) Write(data []byte) (int, error) {
	writer.writes++
	if writer.Writer != nil {
		return writer.Writer.Write(data)
	}
	return len(data), nil
}

func (writer *writeCountingCloser) Close() error {
	if closer, ok := writer.Writer.(io.Closer); ok {
		return closer.Close()
	}
	return nil
}
