package maestro

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"
)

const (
	readyTimeout     = 10 * time.Second
	heartbeatTimeout = 8 * time.Second
	restartWindow    = 60 * time.Second
	stableWindow     = 60 * time.Second
)

type monotonicClock interface {
	Now() time.Time
	After(time.Duration) <-chan time.Time
}

type realClock struct{}

func (realClock) Now() time.Time                                { return time.Now() }
func (realClock) After(duration time.Duration) <-chan time.Time { return time.After(duration) }

type supervisorSettings struct {
	gracefulTimeout  time.Duration
	readyTimeout     time.Duration
	heartbeatTimeout time.Duration
	restartWindow    time.Duration
	stableWindow     time.Duration
	backoff          []time.Duration
}

func defaultSupervisorSettings() supervisorSettings {
	return supervisorSettings{
		gracefulTimeout:  gracefulShutdownTimeout,
		readyTimeout:     readyTimeout,
		heartbeatTimeout: heartbeatTimeout,
		restartWindow:    restartWindow,
		stableWindow:     stableWindow,
		backoff:          defaultBackoff,
	}
}

type supervisorDependencies struct {
	clock   monotonicClock
	spawnID func() (string, error)
	start   func(Config, uint64, string) (*childRecord, error)
}

type classifiedFailure struct {
	reason    string
	permanent bool
	err       error
}

func (failure classifiedFailure) Error() string { return failure.err.Error() }
func (failure classifiedFailure) Unwrap() error { return failure.err }

func defaultSupervisorDependencies() supervisorDependencies {
	return supervisorDependencies{clock: realClock{}, spawnID: newSpawnID, start: startChild}
}

func runSupervisor(
	ctx context.Context,
	config Config,
	logger *slog.Logger,
	stderr *StderrSink,
	settings supervisorSettings,
	dependencies supervisorDependencies,
) error {
	maestroLogger := logger.With("pid", os.Getpid())
	maestroLogger.Info("Maestro starting", "event", "maestro_starting")
	if config.refresh == nil {
		config.refresh = newSourceRefresh(config, maestroLogger)
	}
	policy := newRestartPolicy(settings.restartWindow, settings.stableWindow, settings.backoff)
	generation := uint64(1)
	for {
		if ctx.Err() != nil {
			logStoppedWithoutChild(maestroLogger)
			return nil
		}
		child, spawnID, err := runGeneration(
			ctx, config, generation, logger, maestroLogger, stderr, settings, dependencies,
		)
		if result := canceledGenerationResult(ctx, err); result.done {
			return result.err
		}
		if config.refresh.advance(&config, child, err, maestroLogger) {
			generation++
			continue
		}
		if spawnID == "" {
			return err
		}
		failureReason := classifiedFailureReason(err)
		if child == nil {
			failureReason = "start_failure"
			logStartFailure(maestroLogger, generation, spawnID, err)
		}
		if permanentFailure(err) {
			return awaitConfigurationCorrection(ctx, maestroLogger, generation, err, failureReason)
		}
		now := dependencies.clock.Now()
		healthySince := time.Time{}
		failureAt := now
		if child != nil {
			healthySince, _ = child.healthTimes()
			failureAt = child.failureTime(now)
		}
		decision := policy.recordFailure(failureAt, healthySince)
		if ctx.Err() != nil {
			logStoppedWithoutChild(maestroLogger)
			return nil
		}
		if decision.exhausted {
			logRestartExhausted(maestroLogger, generation, err, failureReason, decision.history)
			<-ctx.Done()
			logStoppedWithoutChild(maestroLogger)
			return nil
		}
		logRestarting(maestroLogger, generation, err, failureReason, decision.backoff)
		select {
		case <-ctx.Done():
			logStoppedWithoutChild(maestroLogger)
			return nil
		case <-dependencies.clock.After(decision.backoff):
			generation++
		}
	}
}

func awaitConfigurationCorrection(
	ctx context.Context,
	logger *slog.Logger,
	generation uint64,
	err error,
	failureReason string,
) error {
	logRestartDeferred(logger, generation, err, failureReason)
	<-ctx.Done()
	logStoppedWithoutChild(logger)
	return nil
}

type generationResult struct {
	err  error
	done bool
}

func canceledGenerationResult(ctx context.Context, err error) generationResult {
	if ctx.Err() == nil {
		return generationResult{}
	}
	if err == nil {
		return generationResult{done: true}
	}
	var failure classifiedFailure
	if !errors.As(err, &failure) {
		return generationResult{err: err, done: true}
	}
	return generationResult{}
}

func runGeneration(
	ctx context.Context,
	config Config,
	generation uint64,
	logger *slog.Logger,
	maestroLogger *slog.Logger,
	stderr *StderrSink,
	settings supervisorSettings,
	dependencies supervisorDependencies,
) (*childRecord, string, error) {
	spawnID, err := dependencies.spawnID()
	if err != nil {
		return nil, "", err
	}
	child, err := dependencies.start(config, generation, spawnID)
	if err != nil {
		return nil, spawnID, err
	}
	child.clock = dependencies.clock
	child.started = dependencies.clock.Now()
	err = superviseRefreshGeneration(ctx, config.refresh, child, logger, maestroLogger, stderr, settings, dependencies.clock)
	return child, spawnID, err
}

func superviseGeneration(
	ctx context.Context,
	child *childRecord,
	logger *slog.Logger,
	maestroLogger *slog.Logger,
	stderr *StderrSink,
	settings supervisorSettings,
	clock monotonicClock,
) error {
	childLogger := logger.With(
		"pid", child.pid,
		"spawn_id", child.spawnID,
		"generation", child.generation,
	)
	childLogger.Info("Bridge spawned", "event", "bridge_spawned")
	return superviseChildWithHealth(
		ctx, child, childLogger, maestroLogger, stderr,
		settings.gracefulTimeout, settings.readyTimeout, settings.heartbeatTimeout, clock,
	)
}

func logRestarting(
	logger *slog.Logger,
	generation uint64,
	err error,
	failureReason string,
	backoff time.Duration,
) {
	logger.Error("Bridge restarting",
		"event", "bridge_restarting",
		"error", err.Error(),
		"operation", "restart bridge child",
		"reason", failureReason,
		"generation", generation,
		"backoff", backoff.String(),
	)
}

func logStartFailure(logger *slog.Logger, generation uint64, spawnID string, err error) {
	logger.Error("Bridge health failed",
		"event", "bridge_health_failed",
		"error", err.Error(),
		"operation", "start bridge process",
		"reason", "start_failure",
		"generation", generation,
		"spawn_id", spawnID,
	)
}

func logRestartExhausted(
	logger *slog.Logger,
	generation uint64,
	err error,
	failureReason string,
	history []time.Time,
) {
	logger.Error("Bridge restart exhausted",
		"event", "bridge_restart_exhausted",
		"error", err.Error(),
		"operation", "restart bridge child",
		"reason", "restart_budget_exhausted",
		"failure_reason", failureReason,
		"generation", generation,
		"restart_history", history,
	)
}

func logRestartDeferred(logger *slog.Logger, generation uint64, err error, failureReason string) {
	logger.Error("Bridge restart deferred",
		"event", "bridge_restart_deferred",
		"error", err.Error(),
		"operation", "restart bridge child",
		"reason", failureReason,
		"generation", generation,
		"configuration_owner", "bridge_configuration",
		"reevaluate_after", "configuration_change_and_maestro_restart",
	)
}

func classifiedFailureReason(err error) string {
	var failure classifiedFailure
	if errors.As(err, &failure) && failure.reason != "" {
		return failure.reason
	}
	return "child_failure"
}

func permanentFailure(err error) bool {
	var failure classifiedFailure
	return errors.As(err, &failure) && failure.permanent
}

func logStoppedWithoutChild(logger *slog.Logger) {
	logger.Info("Maestro stopping", "event", "maestro_stopping")
	logger.Info("Maestro stopped", "event", "maestro_stopped")
}

func validateSupervisorDependencies(dependencies supervisorDependencies) error {
	if dependencies.clock == nil || dependencies.spawnID == nil || dependencies.start == nil {
		return fmt.Errorf("supervisor dependencies are incomplete")
	}
	return nil
}
