package maestro

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestOperatorDecisionSurvivesProtocolCollectedByCancellation(t *testing.T) {
	parent, cancel := context.WithCancelCause(context.Background())
	ctx, arbitration := newGenerationCancellation(parent)
	defer arbitration.close()
	cause := nonComparableCause{parts: []string{"operator", "first"}}
	cancel(cause)
	if !arbitration.operatorStop() {
		t.Fatal("operator source was not claimed")
	}
	protocol := make(chan protocolResult, 1)
	protocol <- protocolResult{err: errSpawnIDMismatch}
	// Force the cancellation handler; do not let select choose the protocol branch.
	got := observeCancellation(ctx, protocol, make(chan error), observationHooks{}, childObservation{})
	got.resolveDecision(arbitration)
	if !got.operatorStop || got.outcome == nil || got.outcome.Error() != cause.Error() {
		t.Fatalf("observation = %#v, want operator route", got)
	}
	if !errors.Is(got.protocol.err, errSpawnIDMismatch) {
		t.Fatalf("protocol evidence lost: %#v", got)
	}
}

func TestGenerationDecisionIsIndependentOfDeliveryBranch(t *testing.T) {
	for _, first := range []cancellationSource{cancellationOperator, cancellationProtocol, cancellationLog, cancellationExit, cancellationHealth} {
		for _, delivery := range []string{"protocol", "stderr", "wait", "cancellation"} {
			t.Run(fmt.Sprintf("source-%d/%s", first, delivery), func(t *testing.T) {
				child, ctx, arbitration, cancel := newDecisionFixture(t)
				cause := errors.New("first decision")
				if first == cancellationOperator {
					cancel(nonComparableCause{parts: []string{"operator", "first"}})
					arbitration.snapshot()
				} else if first == cancellationHealth {
					arbitration.claimHealthTimeout(child, child.started.Add(time.Second))
				} else {
					arbitration.recordOutcome(child, first, cause)
				}
				_, want := arbitration.snapshot()
				cancel(nonComparableCause{parts: []string{"later", "operator"}})
				// These later producers may finish and publish in any order.
				arbitration.recordOutcome(child, cancellationProtocol, errSpawnIDMismatch)
				arbitration.recordOutcome(child, cancellationExit, unexpectedExit(nil))
				got := deliverDecision(ctx, arbitration, delivery)
				if got.outcome.Error() != want.Error() || got.operatorStop != (first == cancellationOperator) {
					t.Fatalf("observation = %#v, want source %d / %v", got, first, want)
				}
			})
		}
	}
}

// Background context and exactly one ready channel force each select branch.
func deliverDecision(ctx context.Context, arbitration *generationCancellation, delivery string) childObservation {
	protocol := make(chan protocolResult, 1)
	logs := make(chan error, 1)
	wait := make(chan error, 1)
	selectedContext := context.Background()
	switch delivery {
	case "protocol":
		protocol <- protocolResult{err: errSpawnIDMismatch}
	case "stderr":
		logs <- errors.New("later stderr error")
	case "wait":
		wait <- nil
	case "cancellation":
		selectedContext = ctx
	}
	return awaitFirstOutcomeWithCancellation(selectedContext, arbitration, protocol, logs, wait)
}

func newDecisionFixture(t *testing.T) (*childRecord, context.Context, *generationCancellation, context.CancelCauseFunc) {
	t.Helper()
	parent, cancel := context.WithCancelCause(context.Background())
	ctx, arbitration := newGenerationCancellationWithAfterFunc(parent, func(context.Context, func()) func() bool {
		return func() bool { return true }
	})
	t.Cleanup(arbitration.close)
	t.Cleanup(func() { cancel(context.Canceled) })
	base := time.Unix(1_700_000_000, 0)
	child := &childRecord{started: base, clock: newImmediateClock(base), healthUpdated: make(chan struct{}, 1), cancellation: arbitration}
	child.beginHealth(time.Second, time.Second)
	return child, ctx, arbitration, cancel
}

func TestFailureDecisionPrecedesDelayedPublicationAndOperator(t *testing.T) {
	for _, source := range []cancellationSource{cancellationProtocol, cancellationLog, cancellationExit} {
		t.Run(fmt.Sprint(source), func(t *testing.T) {
			child, ctx, arbitration, cancel := newDecisionFixture(t)
			publish := arbitration.cancel
			decided, release, joined := make(chan struct{}), make(chan struct{}), make(chan struct{})
			arbitration.cancel = func(cause error) { close(decided); <-release; publish(cause) }
			go func() {
				defer close(joined)
				arbitration.recordOutcome(child, source, errSpawnIDMismatch)
			}()
			<-decided
			cancel(nonComparableCause{parts: []string{"later", "operator"}})
			got := deliverDecision(ctx, arbitration, "wait")
			close(release)
			<-joined
			if got.operatorStop || !errors.Is(got.outcome, errSpawnIDMismatch) {
				t.Fatalf("observation = %#v, want failure decided before publication", got)
			}
			if !child.failureTime(time.Time{}).Equal(child.started) {
				t.Fatal("publication changed failure instant")
			}
		})
	}
}

func TestLateHealthDecisionSurvivesCloseBeforeWatcher(t *testing.T) {
	for _, heartbeat := range []bool{false, true} {
		t.Run(map[bool]string{false: "startup", true: "heartbeat"}[heartbeat], func(t *testing.T) {
			base := time.Unix(1_700_000_000, 0)
			child := &childRecord{started: base, healthUpdated: make(chan struct{}, 1)}
			child.beginHealth(time.Second, time.Second)
			if heartbeat {
				child.recordHeartbeat(base)
			}
			ctx, arbitration := newGenerationCancellation(context.Background())
			child.cancellation = arbitration
			deadline := base.Add(time.Second)
			if child.recordHeartbeat(deadline) {
				t.Fatal("late health update was accepted")
			}
			// No watcher has run. Simulate reader/Wait settlement completing first.
			arbitration.recordOutcome(child, cancellationPending, nil)
			arbitration.recordOutcome(child, cancellationProtocol, errUnexpectedEOF)
			arbitration.recordOutcome(child, cancellationExit, unexpectedExit(nil))
			arbitration.close()
			got := watchChildHealth(ctx, arbitration, child, newImmediateClock(deadline))
			want := errStartupTimeout
			if heartbeat {
				want = errHeartbeatTimeout
			}
			if !errors.Is(got, want) || !child.failureTime(time.Time{}).Equal(deadline) {
				t.Fatalf("timeout = %v, instant = %v; want %v at %v", got, child.failureTime(time.Time{}), want, deadline)
			}
		})
	}
}

func TestOverdueFailureUsesDeadlineBeforeStableReset(t *testing.T) {
	child, _, arbitration, cancel := newDecisionFixture(t)
	child.recordHeartbeat(child.started)
	deadline := child.started.Add(time.Second)
	child.recordHeartbeat(child.started.Add(2 * time.Minute))
	cancel(fmt.Errorf("later operator: %w", errHeartbeatTimeout))
	if arbitration.operatorStop() || !errors.Is(arbitration.healthFailure(), errHeartbeatTimeout) {
		t.Fatal("later operator replaced late-heartbeat decision")
	}
	policy := newRestartPolicy(time.Minute, time.Minute, defaultBackoff)
	policy.recordFailure(child.started, time.Time{})
	since, _ := child.healthTimes()
	decision := policy.recordFailure(child.failureTime(time.Time{}), since)
	if len(decision.history) != 2 || !decision.history[1].Equal(deadline) {
		t.Fatalf("delayed observation reset or shifted failure history: %#v", decision)
	}
}

func TestTerminalKeepsOperatorAvailableUntilActualWaitDecision(t *testing.T) {
	child, ctx, arbitration, cancel := newDecisionFixture(t)
	arbitration.recordOutcome(child, cancellationPending, nil)
	if source, _ := arbitration.snapshot(); source != cancellationPending {
		t.Fatalf("terminal claimed process exit: %d", source)
	}
	cancel(nonComparableCause{parts: []string{"operator", "after terminal"}})
	arbitration.recordOutcome(child, cancellationExit, unexpectedExit(nil))
	got := deliverDecision(ctx, arbitration, "wait")
	if !got.operatorStop || !got.waited {
		t.Fatalf("Wait-pending operator stop lost: %#v", got)
	}
}
