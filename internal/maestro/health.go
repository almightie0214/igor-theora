package maestro

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

var (
	errStartupTimeout   = errors.New("bridge startup timed out")
	errHeartbeatTimeout = errors.New("bridge heartbeat timed out")
)

func superviseChildWithHealth(
	ctx context.Context,
	child *childRecord,
	logger *slog.Logger,
	maestroLogger *slog.Logger,
	stderr *StderrSink,
	gracefulTimeout time.Duration,
	startupTimeout time.Duration,
	heartbeatTimeout time.Duration,
	clock monotonicClock,
) error {
	healthContext, cancellation := newGenerationCancellation(ctx)
	child.beginHealth(startupTimeout, heartbeatTimeout)
	healthDone := make(chan struct{})
	go func() {
		defer close(healthDone)
		watchChildHealth(healthContext, cancellation, child, clock)
	}()
	settlementErr := superviseChildWithCancellation(
		healthContext, cancellation, child, logger, maestroLogger, stderr, gracefulTimeout,
	)
	cancellation.close()
	<-healthDone
	healthErr := cancellation.healthFailure()
	if cancellation.operatorStop() {
		return settlementErr
	}
	if healthErr != nil {
		reason := "heartbeat_timeout"
		operation := "monitor bridge heartbeat"
		if errors.Is(healthErr, errStartupTimeout) {
			reason = "startup_timeout"
			operation = "wait for bridge readiness"
		}
		logChildFailure(logger, healthErr, operation, reason)
		return classifiedFailure{reason: reason, err: errors.Join(healthErr, settlementErr)}
	}
	return settlementErr
}

func watchChildHealth(
	ctx context.Context,
	cancellation *generationCancellation,
	child *childRecord,
	clock monotonicClock,
) error {
	for {
		deadline := child.healthDeadline()
		now := clock.Now()
		if timeoutErr := cancellation.claimHealthTimeout(child, now); timeoutErr != nil {
			return timeoutErr
		}
		select {
		case <-ctx.Done():
			return cancellation.healthFailure()
		case <-child.healthUpdated:
		case observed := <-clock.After(deadline.Sub(now)):
			if timeoutErr := cancellation.claimHealthTimeout(child, observed); timeoutErr != nil {
				return timeoutErr
			}
		}
	}
}

func (child *childRecord) beginHealth(startupTimeout, heartbeatTimeout time.Duration) {
	child.heartbeatMu.Lock()
	child.healthMonitoring = true
	child.startupTimeout = startupTimeout
	child.heartbeatTimeout = heartbeatTimeout
	child.heartbeatMu.Unlock()
}

func (child *childRecord) recordHeartbeat(observed time.Time) bool {
	if child.cancellation != nil {
		return child.cancellation.recordHeartbeat(child, observed)
	}
	return child.updateHeartbeat(observed)
}

func (child *childRecord) updateHeartbeat(observed time.Time) bool {
	child.heartbeatMu.Lock()
	if child.claimHealthTimeoutLocked(observed) != nil {
		child.heartbeatMu.Unlock()
		return false
	}
	if child.healthySince.IsZero() {
		child.healthySince = observed
	}
	child.lastHeartbeat = observed
	updated := child.healthUpdated
	child.heartbeatMu.Unlock()
	if updated != nil {
		select {
		case updated <- struct{}{}:
		default:
		}
	}
	return true
}

func (child *childRecord) claimHealthTimeout(observed time.Time) error {
	child.heartbeatMu.Lock()
	defer child.heartbeatMu.Unlock()
	return child.claimHealthTimeoutLocked(observed)
}

func (child *childRecord) claimHealthTimeoutLocked(observed time.Time) error {
	if child.healthFailure != nil {
		return child.healthFailure
	}
	if !child.healthMonitoring || observed.Before(child.healthDeadlineLocked()) {
		return nil
	}
	if child.lastHeartbeat.IsZero() {
		child.healthFailure = errStartupTimeout
	} else {
		child.healthFailure = errHeartbeatTimeout
	}
	child.failureAt = child.healthDeadlineLocked()
	return child.healthFailure
}

func (child *childRecord) healthDeadlineLocked() time.Time {
	if child.lastHeartbeat.IsZero() {
		return child.started.Add(child.startupTimeout)
	}
	return child.lastHeartbeat.Add(child.heartbeatTimeout)
}

func (child *childRecord) healthDeadline() time.Time {
	child.heartbeatMu.Lock()
	defer child.heartbeatMu.Unlock()
	return child.healthDeadlineLocked()
}

func (child *childRecord) healthTimes() (time.Time, time.Time) {
	child.heartbeatMu.Lock()
	defer child.heartbeatMu.Unlock()
	return child.healthySince, child.lastHeartbeat
}

func (child *childRecord) recordFailure(observed time.Time) {
	child.heartbeatMu.Lock()
	if child.failureAt.IsZero() {
		child.failureAt = observed
	}
	child.heartbeatMu.Unlock()
}

func (child *childRecord) failureTime(fallback time.Time) time.Time {
	child.heartbeatMu.Lock()
	defer child.heartbeatMu.Unlock()
	if child.failureAt.IsZero() {
		return fallback
	}
	return child.failureAt
}
