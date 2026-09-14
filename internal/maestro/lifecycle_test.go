package maestro

import (
	"context"
	"log/slog"
	"os"
	"time"
)

// runWithGracefulTimeout is the one-generation lifecycle seam used by process
// fixtures. Production Run always uses the restart-capable supervisor.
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

func awaitFirstOutcome(
	ctx context.Context,
	protocolDone <-chan protocolResult,
	logDone <-chan error,
	waitDone <-chan error,
) childObservation {
	return awaitFirstOutcomeWithCancellation(ctx, nil, protocolDone, logDone, waitDone)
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
