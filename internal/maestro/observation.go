package maestro

import (
	"context"
	"log/slog"
	"time"
)

func superviseChildWithTimeout(
	ctx context.Context,
	child *childRecord,
	logger *slog.Logger,
	maestroLogger *slog.Logger,
	stderr *StderrSink,
	gracefulTimeout time.Duration,
) error {
	return superviseChildWithCancellation(
		ctx, nil, child, logger, maestroLogger, stderr, gracefulTimeout,
	)
}

func superviseChildWithCancellation(
	ctx context.Context,
	cancellation *generationCancellation,
	child *childRecord,
	logger *slog.Logger,
	maestroLogger *slog.Logger,
	stderr *StderrSink,
	gracefulTimeout time.Duration,
) error {
	child.cancellation = cancellation
	protocolState := newProtocolSettlement()
	protocolDone := make(chan protocolResult, 1)
	logDone := make(chan error, 1)
	waitDone := make(chan error, 1)
	go func() {
		protocolDone <- observeProtocol(child.stdout, child, logger, protocolState)
	}()
	go func() {
		err := drainChildLogs(child.stderr, stderr, logger, child)
		if cancellation != nil && err != nil {
			cancellation.recordOutcome(child, cancellationLog, err)
		}
		logDone <- err
	}()
	go func() {
		err := child.command.Wait()
		if cancellation != nil {
			cancellation.recordOutcome(child, cancellationExit, unexpectedExit(err))
		}
		waitDone <- err
	}()
	observation := awaitFirstOutcomeWithCancellation(
		ctx, cancellation, protocolDone, logDone, waitDone,
	)
	return settleSupervisionObservation(
		child,
		logger,
		maestroLogger,
		protocolState,
		protocolDone,
		logDone,
		waitDone,
		observation,
		gracefulTimeout,
	)
}

// All channel branches converge here. Producer decisions are authoritative;
// protocol, stderr and Wait payloads remain available for lossless settlement.
func (observation *childObservation) resolveDecision(cancellation *generationCancellation) {
	if cancellation == nil {
		return
	}
	source, cause := cancellation.snapshot()
	if source == cancellationPending || source == cancellationClosed {
		return
	}
	observation.outcome = cause
	observation.operatorStop = source == cancellationOperator
	observation.waitRepresented = source == cancellationExit
	observation.failureReason = ""
	observation.failureOperation = ""
	switch source {
	case cancellationExit:
		observation.failureReason = "unexpected_exit"
		observation.failureOperation = "wait for bridge child"
	case cancellationLog:
		observation.failureReason = "log_io_failure"
		observation.failureOperation = "observe bridge stderr"
	}
}
