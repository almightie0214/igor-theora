package maestro

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"
)

const gracefulShutdownTimeout = 5 * time.Second

// Run supervises Bridge generations until operator stop or an internal fatal error.
func Run(ctx context.Context, config Config, logger *slog.Logger, stderr *StderrSink) error {
	dependencies := defaultSupervisorDependencies()
	if err := validateSupervisorDependencies(dependencies); err != nil {
		return err
	}
	return runSupervisor(ctx, config, logger, stderr, defaultSupervisorSettings(), dependencies)
}

func runWithGracefulTimeout(
	ctx context.Context,
	config Config,
	logger *slog.Logger,
	stderr *StderrSink,
	gracefulTimeout time.Duration,
) error {
	maestroLogger := logger.With("pid", os.Getpid())
	maestroLogger.Info("Maestro starting", "event", "maestro_starting")
	spawnID, err := newSpawnID()
	if err != nil {
		return err
	}
	child, err := startChild(config, 1, spawnID)
	if err != nil {
		return err
	}
	childLogger := logger.With(
		"pid", child.pid,
		"spawn_id", child.spawnID,
		"generation", child.generation,
	)
	childLogger.Info("Bridge spawned", "event", "bridge_spawned")
	return superviseChildWithTimeout(ctx, child, childLogger, maestroLogger, stderr, gracefulTimeout)
}

func settleSupervisionObservation(
	child *childRecord,
	logger *slog.Logger,
	maestroLogger *slog.Logger,
	protocolState *protocolSettlement,
	protocolDone <-chan protocolResult,
	logDone <-chan error,
	waitDone <-chan error,
	observation childObservation,
	gracefulTimeout time.Duration,
) error {
	if observation.operatorStop {
		return stopChild(child, logger, maestroLogger, protocolState, protocolDone, logDone, waitDone, observation, gracefulTimeout)
	}
	return settleObservedChild(child, logger, protocolState, protocolDone, logDone, waitDone, observation)
}

func settleChild(
	ctx context.Context,
	child *childRecord,
	logger *slog.Logger,
	protocolState *protocolSettlement,
	protocolDone <-chan protocolResult,
	logDone <-chan error,
	waitDone <-chan error,
) error {
	observation := awaitFirstOutcome(ctx, protocolDone, logDone, waitDone)
	return settleObservedChild(child, logger, protocolState, protocolDone, logDone, waitDone, observation)
}

func settleObservedChild(
	child *childRecord,
	logger *slog.Logger,
	protocolState *protocolSettlement,
	protocolDone <-chan protocolResult,
	logDone <-chan error,
	waitDone <-chan error,
	observation childObservation,
) error {
	_ = child.stdin.Close()
	if !observation.waited {
		collectReadyWait(&observation, waitDone)
	}
	killResult := killNotAttempted
	var killErr error
	if !observation.waited {
		protocolState.startKill()
		killResult, killErr = killExactChild(child, logger)
		observation.waitErr = <-waitDone
		observation.waited = true
	}
	exitedByExpectedSignal := killResult == killDelivered && waitConfirmsForceKill(child)
	waitErr := waitSettlementError(
		observation.waitErr,
		observation.waitRepresented,
		exitedByExpectedSignal,
	)
	joinChildReaders(&observation, protocolDone, logDone)
	closeChildPipes(child)

	suppressSettlementEOF := killResult == killDelivered && observation.protocol.afterKill
	protocolErr := protocolSettlementError(observation.protocol, suppressSettlementEOF)
	if protocolErr != nil {
		logChildFailure(logger, protocolErr, "observe bridge protocol", "invalid_protocol")
	}
	if observation.failureReason != "" {
		logChildFailure(logger, observation.outcome, observation.failureOperation, observation.failureReason)
	}
	logger.Info("Bridge exited", "event", "bridge_exited")
	joinedProtocolErr := additionalSettlementError(protocolErr, observation.outcome)
	logErr := additionalSettlementError(observation.logErr, observation.outcome)
	result := errors.Join(observation.outcome, joinedProtocolErr, logErr, killErr, waitErr)
	if result != nil {
		reason := observation.failureReason
		if reason == "" && protocolErr != nil {
			reason = "invalid_protocol"
		}
		return classifiedFailure{reason: reason, err: result}
	}
	return nil
}

type childObservation struct {
	outcome          error
	operatorStop     bool
	protocol         protocolResult
	logErr           error
	waitErr          error
	failureOperation string
	failureReason    string
	protocolRead     bool
	logRead          bool
	waited           bool
	waitRepresented  bool
}

func awaitFirstOutcome(
	ctx context.Context,
	protocolDone <-chan protocolResult,
	logDone <-chan error,
	waitDone <-chan error,
) childObservation {
	return awaitFirstOutcomeWithCancellation(ctx, nil, protocolDone, logDone, waitDone)
}

func awaitFirstOutcomeWithCancellation(
	ctx context.Context,
	cancellation *generationCancellation,
	protocolDone <-chan protocolResult,
	logDone <-chan error,
	waitDone <-chan error,
) childObservation {
	return awaitFirstOutcomeWithObservedHooks(
		ctx, protocolDone, logDone, waitDone, nil, nil, cancellation,
	)
}

func awaitFirstOutcomeWithWaitObserved(
	ctx context.Context,
	protocolDone <-chan protocolResult,
	logDone <-chan error,
	waitDone <-chan error,
	waitObserved func(),
) childObservation {
	return awaitFirstOutcomeWithObservedHooks(ctx, protocolDone, logDone, waitDone, nil, waitObserved, nil)
}

func awaitFirstOutcomeWithObservedHooks(
	ctx context.Context,
	protocolDone <-chan protocolResult,
	logDone <-chan error,
	waitDone <-chan error,
	terminalObserved func(),
	waitObserved func(),
	cancellation *generationCancellation,
) (observation childObservation) {
	defer func() { observation.resolveDecision(cancellation) }()
	hooks := observationHooks{terminal: terminalObserved, wait: waitObserved}
	for {
		select {
		case result := <-protocolDone:
			recordProtocol(&observation, result)
			if result.err != nil {
				observation.outcome = result.err
				return observation
			}
			hooks.observeTerminal(&observation)
		case <-ctx.Done():
			return observeCancellation(
				ctx, protocolDone, waitDone, hooks, observation,
			)
		case err := <-logDone:
			observation.logErr = err
			observation.logRead = true
			if protocolErr := collectReadyProtocolFailure(&observation, protocolDone); protocolErr != nil {
				observation.outcome = protocolErr
				return observation
			}
			hooks.observeTerminal(&observation)
			if err != nil {
				observation.outcome = err
				observation.failureOperation = "observe bridge stderr"
				observation.failureReason = "log_io_failure"
				return observation
			}
		case err := <-waitDone:
			recordObservedWait(&observation, err, hooks.wait)
			if protocolErr := collectReadyProtocolFailure(&observation, protocolDone); protocolErr != nil {
				observation.outcome = protocolErr
				return observation
			}
			hooks.observeTerminal(&observation)
			representUnexpectedWait(&observation)
			return observation
		}
	}
}

func observeCancellation(
	ctx context.Context,
	protocolDone <-chan protocolResult,
	waitDone <-chan error,
	hooks observationHooks,
	observation childObservation,
) childObservation {
	if err := collectReadyProtocolFailure(&observation, protocolDone); err != nil {
		observation.outcome = err
		return observation
	}
	hooks.observeTerminal(&observation)
	if collectReadyObservedWait(&observation, waitDone, hooks.wait) {
		representUnexpectedWait(&observation)
		return observation
	}
	observation.outcome = context.Cause(ctx)
	observation.operatorStop = true
	return observation
}

type observationHooks struct {
	terminal         func()
	wait             func()
	terminalObserved bool
}

func (hooks *observationHooks) observeTerminal(observation *childObservation) {
	if hooks.terminalObserved || !observation.protocolRead ||
		!observation.protocol.terminal || observation.protocol.err != nil {
		return
	}
	hooks.terminalObserved = true
	if hooks.terminal != nil {
		hooks.terminal()
	}
}

func recordObservedWait(observation *childObservation, err error, observed func()) {
	observation.waitErr = err
	observation.waited = true
	if observed != nil {
		observed()
	}
}

func representUnexpectedWait(observation *childObservation) {
	observation.waitRepresented = true
	observation.outcome = unexpectedExit(observation.waitErr)
	observation.failureOperation = "wait for bridge child"
	observation.failureReason = "unexpected_exit"
}

func collectReadyObservedWait(
	observation *childObservation,
	waitDone <-chan error,
	observed func(),
) bool {
	select {
	case err := <-waitDone:
		recordObservedWait(observation, err, observed)
		return true
	default:
		return false
	}
}

func collectReadyProtocolFailure(observation *childObservation, protocolDone <-chan protocolResult) error {
	if collectReadyProtocol(observation, protocolDone) {
		return observation.protocol.err
	}
	return nil
}

func collectReadyProtocol(observation *childObservation, protocolDone <-chan protocolResult) bool {
	if observation.protocolRead {
		return false
	}
	select {
	case result := <-protocolDone:
		recordProtocol(observation, result)
		return true
	default:
		return false
	}
}

func recordProtocol(observation *childObservation, result protocolResult) {
	observation.protocol = result
	observation.protocolRead = true
}

func collectReadyWait(observation *childObservation, waitDone <-chan error) {
	select {
	case err := <-waitDone:
		observation.waitErr = err
		observation.waited = true
	default:
	}
}

func joinChildReaders(
	observation *childObservation,
	protocolDone <-chan protocolResult,
	logDone <-chan error,
) {
	if !observation.protocolRead {
		recordProtocol(observation, <-protocolDone)
	}
	if !observation.logRead {
		observation.logErr = <-logDone
		observation.logRead = true
	}
}

func unexpectedExit(err error) error {
	if err == nil {
		return errors.New("bridge exited unexpectedly with status 0")
	}
	return fmt.Errorf("bridge exited unexpectedly: %w", err)
}

func waitSettlementError(err error, represented, exitedByExpectedSignal bool) error {
	if represented || exitedByExpectedSignal {
		return nil
	}
	return unexpectedExit(err)
}

type killDisposition uint8

const (
	killNotAttempted killDisposition = iota
	killDelivered
	killProcessDone
)

func killExactChild(child *childRecord, logger *slog.Logger) (killDisposition, error) {
	err := child.process.Kill()
	if err == nil {
		return killDelivered, nil
	}
	if errors.Is(err, os.ErrProcessDone) {
		return killProcessDone, nil
	}
	logger.Error("Bridge kill failed",
		"event", "bridge_health_failed",
		"error", err.Error(),
		"operation", "kill exact bridge child",
		"reason", "settlement_failure",
	)
	return killNotAttempted, fmt.Errorf("kill exact bridge child: %w", err)
}

func logChildFailure(logger *slog.Logger, err error, operation, reason string) {
	logger.Error("Bridge health failed",
		"event", "bridge_health_failed",
		"error", err.Error(),
		"operation", operation,
		"reason", reason,
	)
}

func protocolSettlementError(protocol protocolResult, suppressEOF bool) error {
	if protocol.err == nil || protocol.terminal {
		return nil
	}
	if suppressEOF && errors.Is(protocol.err, errUnexpectedEOF) {
		return nil
	}
	return protocol.err
}

func additionalSettlementError(err, outcome error) error {
	if err == nil || errors.Is(outcome, err) || err.Error() == outcomeError(outcome) {
		return nil
	}
	return err
}

func outcomeError(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
