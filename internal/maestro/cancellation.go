package maestro

import (
	"context"
	"sync"
	"time"
)

type cancellationSource uint8

const (
	cancellationPending cancellationSource = iota
	cancellationOperator
	cancellationHealth
	cancellationProtocol
	cancellationLog
	cancellationExit
	cancellationClosed
)

type contextAfterFunc func(context.Context, func()) func() bool

// generationCancellation owns the first decision for one child. Producers
// arbitrate before publishing; consumers never infer ordering from readiness.
// Lock order is generation mu, then child heartbeatMu. Cause is only payload.
type generationCancellation struct {
	mu              sync.Mutex
	source          cancellationSource
	cause           error
	notified        bool
	operatorContext context.Context
	cancel          context.CancelCauseFunc
	stop            func() bool
}

func newGenerationCancellation(operatorContext context.Context) (context.Context, *generationCancellation) {
	return newGenerationCancellationWithAfterFunc(operatorContext, context.AfterFunc)
}

func newGenerationCancellationWithAfterFunc(operatorContext context.Context, afterFunc contextAfterFunc) (context.Context, *generationCancellation) {
	ctx, cancel := context.WithCancelCause(context.WithoutCancel(operatorContext))
	cancellation := &generationCancellation{operatorContext: operatorContext, cancel: cancel}
	cancellation.stop = afterFunc(operatorContext, func() { cancellation.snapshot() })
	cancellation.snapshot()
	return ctx, cancellation
}

// chooseLocked is the only decision writer. Observable parent cancellation is
// claimed synchronously even when its AfterFunc callback has not run yet.
func (cancellation *generationCancellation) chooseLocked(source cancellationSource, cause error) {
	if cancellation.source != cancellationPending {
		return
	}
	if source == cancellationPending && cancellation.operatorContext.Err() != nil {
		cancellation.source = cancellationOperator
		cancellation.cause = context.Cause(cancellation.operatorContext)
		return
	}
	cancellation.source = source
	cancellation.cause = cause
}

func (cancellation *generationCancellation) snapshot() (cancellationSource, error) {
	cancellation.mu.Lock()
	cancellation.chooseLocked(cancellationPending, nil)
	source, cause := cancellation.source, cancellation.cause
	cancellation.mu.Unlock()
	cancellation.publish(source, cause)
	return source, cause
}

func (cancellation *generationCancellation) publish(source cancellationSource, cause error) {
	cancellation.mu.Lock()
	notify := source != cancellationPending && !cancellation.notified
	if notify {
		cancellation.notified = true
	}
	cancellation.mu.Unlock()
	if notify {
		cancellation.cancel(cause)
	}
}

func (cancellation *generationCancellation) cancelForHealth(cause error) {
	cancellation.mu.Lock()
	cancellation.chooseLocked(cancellationPending, nil)
	cancellation.chooseLocked(cancellationHealth, cause)
	source, result := cancellation.source, cancellation.cause
	cancellation.mu.Unlock()
	cancellation.publish(source, result)
}

// recordOutcome checks the monotonic deadline at the producer boundary, so a
// delayed timer cannot let an overdue EOF/Wait freeze a different failure.
// A terminal result (pending, nil) checks health but does not claim process exit.
func (cancellation *generationCancellation) recordOutcome(child *childRecord, source cancellationSource, cause error) {
	cancellation.mu.Lock()
	cancellation.chooseLocked(cancellationPending, nil)
	if cancellation.source == cancellationPending {
		observed := child.now()
		if timeout := child.claimHealthTimeout(observed); timeout != nil {
			cancellation.chooseLocked(cancellationHealth, timeout)
		} else {
			cancellation.chooseLocked(source, cause)
			if cause != nil {
				child.recordFailure(observed)
			}
		}
	}
	source, cause = cancellation.source, cancellation.cause
	cancellation.mu.Unlock()
	cancellation.publish(source, cause)
}

func (cancellation *generationCancellation) claimHealthTimeout(child *childRecord, observed time.Time) error {
	cancellation.mu.Lock()
	cancellation.chooseLocked(cancellationPending, nil)
	if cancellation.source == cancellationPending {
		if cause := child.claimHealthTimeout(observed); cause != nil {
			cancellation.chooseLocked(cancellationHealth, cause)
		}
	}
	source, cause := cancellation.source, cancellation.cause
	cancellation.mu.Unlock()
	cancellation.publish(source, cause)
	if source == cancellationHealth {
		return cause
	}
	return nil
}

func (cancellation *generationCancellation) recordHeartbeat(child *childRecord, observed time.Time) bool {
	cancellation.mu.Lock()
	cancellation.chooseLocked(cancellationPending, nil)
	accepted := false
	if cancellation.source == cancellationPending {
		accepted = child.updateHeartbeat(observed)
		if !accepted {
			cancellation.chooseLocked(cancellationHealth, child.claimHealthTimeout(observed))
		}
	}
	source, cause := cancellation.source, cancellation.cause
	cancellation.mu.Unlock()
	cancellation.publish(source, cause)
	return accepted
}

func (cancellation *generationCancellation) close() {
	if cancellation.stop != nil {
		cancellation.stop()
	}
	cancellation.mu.Lock()
	cancellation.chooseLocked(cancellationPending, nil)
	cancellation.chooseLocked(cancellationClosed, context.Canceled)
	source, cause := cancellation.source, cancellation.cause
	cancellation.mu.Unlock()
	cancellation.publish(source, cause)
}

func (cancellation *generationCancellation) operatorStop() bool {
	source, _ := cancellation.snapshot()
	return source == cancellationOperator
}

func (cancellation *generationCancellation) healthFailure() error {
	source, cause := cancellation.snapshot()
	if source == cancellationHealth {
		return cause
	}
	return nil
}
