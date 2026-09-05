package maestro

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
)

// Run starts one Bridge generation and settles it without replacement.
// Restart, health deadlines, and graceful command policy are later milestones.
func Run(ctx context.Context, config Config, logger *slog.Logger, stderr *StderrSink) error {
	logger.Info("Maestro starting", "event", "maestro_starting", "pid", os.Getpid())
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
	return superviseChild(ctx, child, childLogger, stderr)
}

func superviseChild(ctx context.Context, child *childRecord, logger *slog.Logger, stderr *StderrSink) error {
	protocolState := newProtocolSettlement()
	protocolDone := make(chan protocolResult, 1)
	logDone := make(chan error, 1)
	waitDone := make(chan error, 1)
	go func() {
		protocolDone <- observeProtocol(child.stdout, child, logger, protocolState)
	}()
	go func() { logDone <- drainChildLogs(child.stderr, stderr, logger, child) }()
	go func() { waitDone <- child.command.Wait() }()
	return settleChild(ctx, child, logger, protocolState, protocolDone, logDone, waitDone)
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
	return errors.Join(observation.outcome, joinedProtocolErr, logErr, killErr, waitErr)
}

type childObservation struct {
	outcome          error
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
	observation := childObservation{}
	for {
		if err := collectReadyProtocolFailure(&observation, protocolDone); err != nil {
			observation.outcome = err
			return observation
		}
		select {
		case result := <-protocolDone:
			recordProtocol(&observation, result)
			if result.err != nil {
				observation.outcome = result.err
				return observation
			}
		case <-ctx.Done():
			if err := collectReadyProtocolFailure(&observation, protocolDone); err != nil {
				observation.outcome = err
				return observation
			}
			observation.outcome = ctx.Err()
			return observation
		case err := <-logDone:
			observation.logErr = err
			observation.logRead = true
			if protocolErr := collectReadyProtocolFailure(&observation, protocolDone); protocolErr != nil {
				observation.outcome = protocolErr
				return observation
			}
			if err != nil {
				observation.outcome = err
				observation.failureOperation = "observe bridge stderr"
				observation.failureReason = "log_io_failure"
				return observation
			}
		case err := <-waitDone:
			observation.waitErr = err
			observation.waited = true
			if protocolErr := collectReadyProtocolFailure(&observation, protocolDone); protocolErr != nil {
				observation.outcome = protocolErr
				return observation
			}
			observation.waitRepresented = true
			observation.outcome = unexpectedExit(err)
			observation.failureOperation = "wait for bridge child"
			observation.failureReason = "unexpected_exit"
			return observation
		}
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
