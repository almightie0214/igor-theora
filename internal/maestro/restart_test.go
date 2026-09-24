package maestro

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRestartPolicyUsesBoundedBackoffAndExhaustsOnFourthFailure(t *testing.T) {
	base := time.Unix(1_700_000_000, 0)
	policy := newRestartPolicy(time.Minute, time.Minute, []time.Duration{
		250 * time.Millisecond,
		500 * time.Millisecond,
		time.Second,
	})

	for index, want := range []time.Duration{250 * time.Millisecond, 500 * time.Millisecond, time.Second} {
		decision := policy.recordFailure(base.Add(time.Duration(index)*time.Second), time.Time{})
		if decision.exhausted || decision.backoff != want {
			t.Fatalf("failure %d decision = %#v, want backoff %v", index+1, decision, want)
		}
	}
	decision := policy.recordFailure(base.Add(3*time.Second), time.Time{})
	if !decision.exhausted || decision.backoff != 0 || len(decision.history) != 4 {
		t.Fatalf("fourth failure decision = %#v, want exhausted with four-entry history", decision)
	}
}

func TestRestartPolicyKeepsFailureAtExactWindowBoundary(t *testing.T) {
	base := time.Unix(1_700_000_000, 0)
	policy := newRestartPolicy(time.Minute, time.Minute, defaultBackoff)
	policy.recordFailure(base, time.Time{})
	decision := policy.recordFailure(base.Add(time.Minute), time.Time{})
	if decision.backoff != 500*time.Millisecond || len(decision.history) != 2 {
		t.Fatalf("boundary decision = %#v, want both failures in window", decision)
	}
	decision = policy.recordFailure(base.Add(time.Minute+time.Nanosecond), time.Time{})
	if decision.backoff != 500*time.Millisecond || len(decision.history) != 2 {
		t.Fatalf("pruned decision = %#v, want oldest failure removed", decision)
	}
}

func TestRestartPolicyResetsAfterContinuousHealthyWindow(t *testing.T) {
	base := time.Unix(1_700_000_000, 0)
	policy := newRestartPolicy(time.Minute, time.Minute, defaultBackoff)
	for index := range 3 {
		policy.recordFailure(base.Add(time.Duration(index)*time.Second), time.Time{})
	}

	healthySince := base.Add(10 * time.Second)
	decision := policy.recordFailure(healthySince.Add(time.Minute), healthySince)
	if decision.exhausted || decision.backoff != 250*time.Millisecond || len(decision.history) != 1 {
		t.Fatalf("post-stability decision = %#v, want reset first backoff", decision)
	}
}

func TestStartFailuresConsumeRestartBudgetWithoutSpawningChild(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	clock := newImmediateClock(time.Unix(1_700_000_000, 0))
	calls := 0
	output := newSafeBuffer()
	dependencies := supervisorDependencies{
		clock: clock,
		spawnID: func() (string, error) {
			return strings.Repeat("a", 32), nil
		},
		start: func(Config, uint64, string) (*childRecord, error) {
			calls++
			return nil, errors.New("fixture executable load failure")
		},
	}

	result := make(chan error, 1)
	go func() {
		result <- runSupervisor(ctx, Config{}, testLogger(output), NewStderrSink(output), defaultSupervisorSettings(), dependencies)
	}()
	waitForLogEvent(t, output, "bridge_restart_exhausted")
	cancel()
	if err := awaitRunResult(t, result); err != nil {
		t.Fatalf("runSupervisor() error = %v, want exhausted-alive operator stop", err)
	}
	if calls != 4 {
		t.Fatalf("start attempts = %d, want initial plus three replacements", calls)
	}
	records := decodeLogLines(t, output.Bytes())
	restarting := findLogEvents(t, records, "bridge_restarting")
	if len(restarting) != 3 {
		t.Fatalf("restart records = %#v", records)
	}
	for _, record := range restarting {
		if record["reason"] != "start_failure" {
			t.Fatalf("restart record = %#v, want start_failure reason", record)
		}
	}
	exhausted := findLogEvent(t, records, "bridge_restart_exhausted")
	if exhausted["generation"] != float64(4) ||
		exhausted["reason"] != "restart_budget_exhausted" || exhausted["failure_reason"] != "start_failure" {
		t.Fatalf("exhausted record = %#v, want generation 4 start_failure", exhausted)
	}
}

func TestSupervisorExhaustsBoundedGenerationsForHealthFailures(t *testing.T) {
	binary := buildBridgeFixture(t, "bridge-fixture")
	for _, test := range []struct {
		mode             string
		reason           string
		readyTimeout     time.Duration
		heartbeatTimeout time.Duration
	}{
		{mode: "no-ready", reason: "startup_timeout", readyTimeout: 20 * time.Millisecond, heartbeatTimeout: time.Second},
		{mode: "no-heartbeat", reason: "heartbeat_timeout", readyTimeout: 2 * time.Second, heartbeatTimeout: 20 * time.Millisecond},
		{mode: "mismatch", reason: "invalid_protocol", readyTimeout: 2 * time.Second, heartbeatTimeout: time.Second},
		{mode: "exit-two", reason: "invalid_protocol", readyTimeout: 2 * time.Second, heartbeatTimeout: time.Second},
	} {
		t.Run(test.mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			output := newSafeBuffer()
			dataDir := filepath.Join(t.TempDir(), test.mode)
			settings := defaultSupervisorSettings()
			settings.gracefulTimeout = 20 * time.Millisecond
			settings.readyTimeout = test.readyTimeout
			settings.heartbeatTimeout = test.heartbeatTimeout
			settings.backoff = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
			result := make(chan error, 1)
			go func() {
				result <- runSupervisor(
					ctx,
					Config{BridgeBin: binary, DataDir: dataDir},
					testLogger(output),
					NewStderrSink(output),
					settings,
					defaultSupervisorDependencies(),
				)
			}()
			waitForLogEvent(t, output, "bridge_restart_exhausted")
			cancel()
			if err := awaitRunResult(t, result); err != nil {
				t.Fatalf("runSupervisor() error = %v, want exhausted-alive operator stop", err)
			}
			records := decodeLogLines(t, output.Bytes())
			spawned := findLogEvents(t, records, "bridge_spawned")
			if len(spawned) != 4 {
				t.Fatalf("spawned generations = %d, want 4: %#v", len(spawned), records)
			}
			for index, record := range spawned {
				if record["generation"] != float64(index+1) {
					t.Fatalf("spawn record %d = %#v", index, record)
				}
			}
			restarting := findLogEvents(t, records, "bridge_restarting")
			if len(restarting) != 3 || countLogReason(restarting, test.reason) != 3 {
				t.Fatalf("restart records = %#v, want three %s failures", restarting, test.reason)
			}
			exhausted := findLogEvent(t, records, "bridge_restart_exhausted")
			if exhausted["generation"] != float64(4) || exhausted["failure_reason"] != test.reason {
				t.Fatalf("exhausted record = %#v, want generation 4 %s", exhausted, test.reason)
			}
		})
	}
}

func TestOperatorCancelCauseUsesGracefulStop(t *testing.T) {
	binary := buildBridgeFixture(t, "bridge-fixture")
	dataDir := filepath.Join(t.TempDir(), "graceful")
	output := newSafeBuffer()
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(errors.New("test cleanup"))
	result := make(chan error, 1)
	go func() {
		result <- runSupervisor(
			ctx,
			Config{BridgeBin: binary, DataDir: dataDir},
			testLogger(output),
			NewStderrSink(output),
			defaultSupervisorSettings(),
			defaultSupervisorDependencies(),
		)
	}()
	waitForLogEvent(t, output, "bridge_ready")
	cancel(nonComparableCause{parts: []string{"operator", "requested stop"}})
	if err := awaitRunResult(t, result); err != nil {
		t.Fatalf("runSupervisor() error = %v, want graceful operator stop", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "shutdown.command")); err != nil {
		t.Fatalf("graceful shutdown command receipt: %v", err)
	}
	records := decodeLogLines(t, output.Bytes())
	findLogEvent(t, records, "maestro_stopping")
	findLogEvent(t, records, "maestro_stopped")
}

func TestUnexpectedExitRestartsAfterSettlementWithNewIdentity(t *testing.T) {
	binary := buildBridgeFixture(t, "bridge-fixture")
	dataDir := filepath.Join(t.TempDir(), "restart-once")
	output := newSafeBuffer()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	settings := defaultSupervisorSettings()
	settings.backoff = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	result := make(chan error, 1)
	go func() {
		result <- runSupervisor(
			ctx,
			Config{BridgeBin: binary, DataDir: dataDir},
			testLogger(output),
			NewStderrSink(output),
			settings,
			defaultSupervisorDependencies(),
		)
	}()
	waitForLogEventCount(t, output, "bridge_ready", 2)
	cancel()
	if err := awaitRunResult(t, result); err != nil {
		t.Fatalf("runSupervisor() error = %v, want operator stop after replacement", err)
	}
	records := decodeLogLines(t, output.Bytes())
	spawned := findLogEvents(t, records, "bridge_spawned")
	if len(spawned) != 2 {
		t.Fatalf("spawned records = %#v, want two generations", spawned)
	}
	if spawned[0]["generation"] != float64(1) || spawned[1]["generation"] != float64(2) {
		t.Fatalf("generation records = %#v", spawned)
	}
	if spawned[0]["spawn_id"] == spawned[1]["spawn_id"] {
		t.Fatalf("replacement reused spawn identity: %#v", spawned)
	}
	if runs, err := os.ReadFile(filepath.Join(dataDir, "fixture.runs")); err != nil || string(runs) != "2" {
		t.Fatalf("fixture runs = %q, err = %v; want 2", runs, err)
	}
}

func TestNonComparableOperatorCausePreservesOperatorCancellationSource(t *testing.T) {
	operatorContext, cancelOperator := context.WithCancelCause(context.Background())
	healthContext, cancellation := newGenerationCancellation(operatorContext)
	cancelOperator(nonComparableCause{parts: []string{"operator", "stop"}})

	observation := awaitFirstOutcomeWithCancellation(
		healthContext, cancellation, make(chan protocolResult), make(chan error), make(chan error),
	)
	if observation.outcome == nil || !observation.operatorStop {
		t.Fatalf("observation = %#v, want operator cancellation source", observation)
	}
}

func TestInternalTimeoutSourceIsNotReclassifiedByRelatedOperatorCause(t *testing.T) {
	operatorContext, cancelOperator := context.WithCancelCause(context.Background())
	healthContext, cancellation := newGenerationCancellation(operatorContext)
	cancellation.cancelForHealth(errStartupTimeout)
	cancelOperator(fmt.Errorf("later operator stop: %w", errStartupTimeout))

	observation := awaitFirstOutcomeWithCancellation(
		healthContext, cancellation, make(chan protocolResult), make(chan error), make(chan error),
	)
	if !errors.Is(observation.outcome, errStartupTimeout) || observation.operatorStop {
		t.Fatalf("observation = %#v, want internal startup timeout source", observation)
	}
}

func TestObservedOperatorCancellationWinsBeforeHealthPublication(t *testing.T) {
	operatorContext, cancelOperator := context.WithCancelCause(context.Background())
	_, cancellation := newGenerationCancellation(operatorContext)
	cancelOperator(nonComparableCause{parts: []string{"operator", "first"}})
	cancellation.cancelForHealth(errStartupTimeout)

	if !cancellation.operatorStop() {
		t.Fatal("health publication replaced an already observable operator cancellation")
	}
}

func TestInternalCanceledCauseDoesNotUseOperatorStopRoute(t *testing.T) {
	binary := buildBridgeFixture(t, "bridge-fixture")
	child, err := startChild(
		Config{BridgeBin: binary, DataDir: filepath.Join(t.TempDir(), "internal-cancel")},
		1,
		strings.Repeat("a", 32),
	)
	if err != nil {
		t.Fatalf("startChild() error = %v", err)
	}
	output := newSafeBuffer()
	logger := testLogger(output).With("pid", child.pid, "spawn_id", child.spawnID, "generation", child.generation)
	internalContext, cancellation := newGenerationCancellation(context.Background())
	defer cancellation.close()
	cancellation.cancelForHealth(context.Canceled)

	_ = superviseChildWithCancellation(
		internalContext, cancellation, child, logger, testLogger(output), NewStderrSink(output), time.Second,
	)
	for _, record := range decodeLogLines(t, output.Bytes()) {
		if record["event"] == "maestro_stopping" || record["event"] == "maestro_stopped" {
			t.Fatalf("internal cancellation used operator stop route: %#v", record)
		}
	}
	if child.command.ProcessState == nil {
		t.Fatal("internally canceled child has no Wait receipt")
	}
}

type nonComparableCause struct {
	parts []string
}

func (cause nonComparableCause) Error() string {
	return strings.Join(cause.parts, " ")
}

func TestHealthUpdateIsOrderedAgainstExistingDeadline(t *testing.T) {
	base := time.Unix(1_700_000_000, 0)
	for _, test := range []struct {
		name     string
		observed time.Time
		accepted bool
	}{
		{name: "before", observed: base.Add(10*time.Second - time.Nanosecond), accepted: true},
		{name: "exact", observed: base.Add(10 * time.Second), accepted: false},
		{name: "after", observed: base.Add(10*time.Second + time.Nanosecond), accepted: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			child := &childRecord{started: base, healthUpdated: make(chan struct{}, 1)}
			child.beginHealth(10*time.Second, 8*time.Second)
			if accepted := child.recordHeartbeat(test.observed); accepted != test.accepted {
				t.Fatalf("recordHeartbeat(%v) = %v, want %v", test.observed, accepted, test.accepted)
			}
			claimAt := base.Add(10 * time.Second)
			if !test.accepted {
				claimAt = test.observed
			}
			timeoutErr := child.claimHealthTimeout(claimAt)
			if test.accepted && timeoutErr != nil {
				t.Fatalf("pre-deadline update did not extend deadline: %v", timeoutErr)
			}
			if !test.accepted && !errors.Is(timeoutErr, errStartupTimeout) {
				t.Fatalf("late update timeout = %v, want startup timeout", timeoutErr)
			}
		})
	}
}

func TestHealthTimeoutClaimPrecedesDelayedCausePublication(t *testing.T) {
	operatorContext, cancelOperator := context.WithCancelCause(context.Background())
	_, cancellation := newGenerationCancellation(operatorContext)
	defer cancellation.close()
	base := time.Unix(1_700_000_000, 0)
	child := &childRecord{started: base, healthUpdated: make(chan struct{}, 1)}
	child.beginHealth(time.Second, time.Second)
	originalCancel := cancellation.cancel
	claimed := make(chan struct{})
	release := make(chan struct{})
	cancellation.cancel = func(cause error) {
		close(claimed)
		<-release
		originalCancel(cause)
	}
	result := make(chan error, 1)
	go func() { result <- cancellation.claimHealthTimeout(child, base.Add(time.Second)) }()
	<-claimed
	cancelOperator(errors.New("operator after timeout decision"))
	close(release)
	if err := <-result; !errors.Is(err, errStartupTimeout) {
		t.Fatalf("health claim = %v, want startup timeout", err)
	}
	if cancellation.operatorStop() {
		t.Fatal("operator cancellation replaced claimed health timeout")
	}
	if got := child.failureTime(time.Time{}); !got.Equal(base.Add(time.Second)) {
		t.Fatalf("failure instant = %v, want timeout decision instant", got)
	}
}

func TestCanceledParentWinsWhenCallbackPublicationIsDelayed(t *testing.T) {
	operatorContext, cancelOperator := context.WithCancelCause(context.Background())
	callback := make(chan func(), 1)
	healthContext, cancellation := newGenerationCancellationWithAfterFunc(
		operatorContext,
		func(_ context.Context, function func()) func() bool {
			callback <- function
			return func() bool { return true }
		},
	)
	defer cancellation.close()
	cause := nonComparableCause{parts: []string{"operator", "before child outcome"}}
	cancelOperator(cause)
	waitDone := make(chan error, 1)
	waitDone <- nil
	observation := awaitFirstOutcomeWithCancellation(
		healthContext, cancellation, make(chan protocolResult), make(chan error), waitDone,
	)
	if !observation.operatorStop || observation.outcome == nil || observation.outcome.Error() != cause.Error() {
		t.Fatalf("observation = %#v, want synchronous operator arbitration", observation)
	}
	select {
	case <-callback:
	default:
		t.Fatal("operator callback was not registered")
	}
}

func TestHealthTimeoutsUseInjectedMonotonicClockWithoutSleeping(t *testing.T) {
	base := time.Unix(1_700_000_000, 0)
	for _, test := range []struct {
		name      string
		heartbeat bool
		want      error
	}{
		{name: "startup", want: errStartupTimeout},
		{name: "heartbeat", heartbeat: true, want: errHeartbeatTimeout},
	} {
		t.Run(test.name, func(t *testing.T) {
			clock := newImmediateClock(base)
			child := &childRecord{started: base, healthUpdated: make(chan struct{}, 1)}
			child.beginHealth(10*time.Second, 8*time.Second)
			if test.heartbeat {
				child.recordHeartbeat(base)
			}
			healthContext, cancellation := newGenerationCancellation(context.Background())
			defer cancellation.close()
			err := watchChildHealth(healthContext, cancellation, child, clock)
			if !errors.Is(err, test.want) {
				t.Fatalf("watchChildHealth() error = %v, want %v", err, test.want)
			}
		})
	}
}

func TestStartupTimeoutSettlesAndWaitsForOwnedChild(t *testing.T) {
	assertHealthTimeoutSettlesChild(t, "no-ready", 30*time.Millisecond, time.Second, errStartupTimeout)
}

func TestHeartbeatTimeoutSettlesAndWaitsForOwnedChild(t *testing.T) {
	assertHealthTimeoutSettlesChild(t, "no-heartbeat", time.Second, 30*time.Millisecond, errHeartbeatTimeout)
}

func waitForLogEventCount(t *testing.T, output *safeBuffer, event string, count int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	needle := []byte(`"event":"` + event + `"`)
	for time.Now().Before(deadline) {
		if bytes.Count(output.Bytes(), needle) >= count {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("did not observe %d %s events in %s", count, event, output.Bytes())
}

func assertHealthTimeoutSettlesChild(
	t *testing.T,
	mode string,
	readyTimeout time.Duration,
	heartbeatTimeout time.Duration,
	want error,
) {
	t.Helper()
	binary := buildBridgeFixture(t, "bridge-fixture")
	child, err := startChild(
		Config{BridgeBin: binary, DataDir: filepath.Join(t.TempDir(), mode)},
		1,
		strings.Repeat("a", 32),
	)
	if err != nil {
		t.Fatalf("startChild() error = %v", err)
	}
	settled := false
	t.Cleanup(func() {
		if settled {
			return
		}
		_ = child.process.Kill()
		if child.command.ProcessState == nil {
			_ = child.command.Wait()
		}
		closeChildPipes(child)
	})
	output := newSafeBuffer()
	logger := testLogger(output).With("pid", child.pid, "spawn_id", child.spawnID, "generation", child.generation)
	err = superviseChildWithHealth(
		context.Background(), child, logger, testLogger(output), NewStderrSink(output),
		gracefulShutdownTimeout, readyTimeout, heartbeatTimeout, realClock{},
	)
	if !errors.Is(err, want) {
		t.Fatalf("superviseChildWithHealth() error = %v, want %v", err, want)
	}
	reason := "heartbeat_timeout"
	if errors.Is(want, errStartupTimeout) {
		reason = "startup_timeout"
	}
	if classifiedFailureReason(err) != reason {
		t.Fatalf("classified failure = %q, want %q", classifiedFailureReason(err), reason)
	}
	failures := findLogEvents(t, decodeLogLines(t, output.Bytes()), "bridge_health_failed")
	if countLogReason(failures, reason) != 1 {
		t.Fatalf("health failures = %#v, want one %s", failures, reason)
	}
	for _, record := range decodeLogLines(t, output.Bytes()) {
		if record["event"] == "maestro_stopping" || record["event"] == "maestro_stopped" {
			t.Fatalf("health timeout logged operator stop: %#v", record)
		}
	}
	if child.command.ProcessState == nil {
		t.Fatal("timed-out owned child has no Wait receipt")
	}
	settled = true
}

type immediateClock struct {
	mu  sync.Mutex
	now time.Time
}

func newImmediateClock(now time.Time) *immediateClock {
	return &immediateClock{now: now}
}

func (clock *immediateClock) Now() time.Time {
	clock.mu.Lock()
	defer clock.mu.Unlock()
	return clock.now
}

func (clock *immediateClock) After(duration time.Duration) <-chan time.Time {
	clock.mu.Lock()
	clock.now = clock.now.Add(duration)
	now := clock.now
	clock.mu.Unlock()
	result := make(chan time.Time, 1)
	result <- now
	return result
}
