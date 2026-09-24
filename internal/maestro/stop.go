package maestro

import (
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/internal/bridgewire"
)

func stopChild(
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
	attempt := newCommandAttempt()
	terminalBeforeStop := protocolState.startStop()
	if terminalBeforeStop || observation.waited {
		attempt.complete(nil)
		attempt.publish()
	} else {
		go func() {
			attempt.complete(writeShutdownCommand(child))
			attempt.publish()
		}()
	}
	return stopChildWithCommandAttempt(
		child,
		logger,
		maestroLogger,
		protocolState,
		protocolDone,
		logDone,
		waitDone,
		observation,
		gracefulTimeout,
		attempt,
	)
}

func stopChildWithCommandAttempt(
	child *childRecord,
	logger *slog.Logger,
	maestroLogger *slog.Logger,
	protocolState *protocolSettlement,
	protocolDone <-chan protocolResult,
	logDone <-chan error,
	waitDone <-chan error,
	observation childObservation,
	gracefulTimeout time.Duration,
	attempt *commandAttempt,
) error {
	maestroLogger.Info("Maestro stopping", "event", "maestro_stopping")
	receipt := awaitStopReceipt(child, logger, protocolState, waitDone, observation, gracefulTimeout, attempt)
	joinChildReaders(&receipt.observation, protocolDone, logDone)
	closeChildPipes(child)

	expectedKill := receipt.killResult == killDelivered && waitConfirmsForceKill(child)
	terminalAfterStop := receipt.observation.protocol.terminal && receipt.observation.protocol.afterStop
	waitErr := stoppedWaitError(receipt.observation.waitErr, terminalAfterStop, expectedKill)
	protocolErr := protocolSettlementError(receipt.observation.protocol, expectedKill && receipt.observation.protocol.afterKill)
	if protocolErr != nil {
		logChildFailure(logger, protocolErr, "observe bridge protocol", "invalid_protocol")
	}
	benignCommandRace := receipt.commandInterrupted && commandWriteWasInterrupted(receipt.commandErr) &&
		((receipt.observation.protocol.terminal && receipt.observation.waitErr == nil) || expectedKill)
	if benignCommandRace {
		receipt.commandErr = nil
	}
	if receipt.commandErr != nil {
		receipt.commandErr = fmt.Errorf("send bridge shutdown command: %w", receipt.commandErr)
		logChildFailure(logger, receipt.commandErr, "send bridge shutdown command", "control_write_failure")
	}
	logger.Info("Bridge exited", "event", "bridge_exited")
	maestroLogger.Info("Maestro stopped", "event", "maestro_stopped")
	return errors.Join(protocolErr, receipt.observation.logErr, receipt.commandErr, receipt.killErr, waitErr)
}

type stopReceipt struct {
	observation        childObservation
	commandErr         error
	killErr            error
	killResult         killDisposition
	commandInterrupted bool
}

type commandAttempt struct {
	mu        sync.Mutex
	err       error
	completed bool
	done      chan struct{}
}

func newCommandAttempt() *commandAttempt {
	return &commandAttempt{done: make(chan struct{})}
}

func (attempt *commandAttempt) complete(err error) {
	attempt.mu.Lock()
	attempt.err = err
	attempt.completed = true
	attempt.mu.Unlock()
}

func (attempt *commandAttempt) publish() {
	close(attempt.done)
}

func (attempt *commandAttempt) result() (error, bool) {
	attempt.mu.Lock()
	defer attempt.mu.Unlock()
	return attempt.err, attempt.completed
}

func awaitStopReceipt(
	child *childRecord,
	logger *slog.Logger,
	protocolState *protocolSettlement,
	waitDone <-chan error,
	observation childObservation,
	gracefulTimeout time.Duration,
	attempt *commandAttempt,
) stopReceipt {
	deadline := time.NewTimer(gracefulTimeout)
	defer deadline.Stop()
	receipt := stopReceipt{observation: observation}
	commandDone := attempt.done
	commandJoined := false
	for !receipt.observation.waited {
		select {
		case <-commandDone:
			receipt.commandErr, _ = attempt.result()
			commandJoined = true
			commandDone = nil
		case receipt.observation.waitErr = <-waitDone:
			receipt.observation.waited = true
			receipt.commandErr, receipt.commandInterrupted = commandResultAtBoundary(attempt)
		case <-deadline.C:
			receipt.commandErr, receipt.commandInterrupted = commandResultAtBoundary(attempt)
			collectReadyWait(&receipt.observation, waitDone)
			if !receipt.observation.waited {
				protocolState.startKill()
				receipt.killResult, receipt.killErr = killExactChild(child)
				_ = child.stdin.Close()
				receipt.observation.waitErr = <-waitDone
				receipt.observation.waited = true
				logChildFailure(logger, errGracefulTimeout, "stop bridge child", "graceful_timeout")
			}
		}
	}
	receipt.killErr = settleKillFailure(child, logger, receipt.killErr)
	_ = child.stdin.Close()
	if !commandJoined {
		<-attempt.done
		receipt.commandErr, _ = attempt.result()
	}
	return receipt
}

func commandResultAtBoundary(attempt *commandAttempt) (error, bool) {
	err, completed := attempt.result()
	return err, !completed
}

func stoppedWaitError(err error, terminal, expectedKill bool) error {
	if expectedKill || (terminal && err == nil) {
		return nil
	}
	return unexpectedExit(err)
}

func writeShutdownCommand(child *childRecord) error {
	return bridgewire.EncodeCommand(child.stdin, bridgewire.Command{

		Type:    bridgewire.CommandShutdown,
		SpawnID: child.spawnID,
		Reason:  bridgewire.ReasonMaestroStop,
	})
}

var errGracefulTimeout = errors.New("bridge graceful shutdown timed out")
