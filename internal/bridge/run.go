package bridge

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"time"
)

const heartbeatInterval = 2 * time.Second

type runtimeOpener func(context.Context, Config) (*bridgeRuntime, error)

// Run serves one Bridge invocation until parent control or context cancellation.
// It closes input before returning so the control reader is always joined.
func Run(ctx context.Context, config Config, logger *slog.Logger, input io.ReadCloser, output io.Writer) error {
	return runWithIO(ctx, config, logger, input, output, heartbeatInterval)
}

func runWithIO(
	ctx context.Context,
	config Config,
	logger *slog.Logger,
	input io.ReadCloser,
	output io.Writer,
	interval time.Duration,
) error {
	return runLifecycle(ctx, config, logger, input, output, interval, openRuntime)
}

func runLifecycle(
	ctx context.Context,
	config Config,
	logger *slog.Logger,
	input io.ReadCloser,
	output io.Writer,
	interval time.Duration,
	open runtimeOpener,
) error {
	runtimeContext, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	serializer := startEventSerializer(cancel, config.SpawnID, output)
	defer serializer.close()
	events := newLifecycleEvents(serializer)
	control := startControlWatcher(input, config.SpawnID, events, cancel)
	defer func() {
		control.closeInput()
		<-control.done
	}()
	initialization := startInitialization(runtimeContext, config, open)

	select {
	case result := <-control.result:
		return settlePreReady(logger, events, cancel, initialization, result)
	case <-ctx.Done():
		events.requestStop()
		control.closeInput()
		return settlePreReady(logger, events, cancel, initialization, <-control.result)
	case initialized := <-initialization:
		if events.terminalRequested() {
			return settleInitialized(logger, events, cancel, initialized, <-control.result)
		}
		if result, ok := pollControl(control.result); ok {
			return settleInitialized(logger, events, cancel, initialized, result)
		}
		if ctx.Err() != nil {
			events.requestStop()
			control.closeInput()
			return settleInitialized(logger, events, cancel, initialized, <-control.result)
		}
		if initialized.err != nil {
			events.fail()
			return closeInitializedRuntime(initialized, false)
		}
		return serveReadyBridge(ctx, logger, events, cancel, initialized.runtime, control, interval)
	}
}

func pollControl(control <-chan controlResult) (controlResult, bool) {
	select {
	case result := <-control:
		return result, true
	default:
		return controlResult{}, false
	}
}

func settlePreReady(
	logger *slog.Logger,
	events *lifecycleEvents,
	cancel context.CancelFunc,
	initialization <-chan initializationResult,
	control controlResult,
) error {
	if control.err != nil {
		events.fail()
		cancel()
		return errors.Join(control.err, closeInitializedRuntime(<-initialization, false))
	}
	return stopInitializingBridge(logger, events, cancel, initialization, control.reason)
}

func settleInitialized(
	logger *slog.Logger,
	events *lifecycleEvents,
	cancel context.CancelFunc,
	initialized initializationResult,
	control controlResult,
) error {
	if control.err != nil {
		events.fail()
		cancel()
		return errors.Join(control.err, closeInitializedRuntime(initialized, false))
	}
	return stopInitializedBridge(logger, events, cancel, initialized, control.reason)
}

type initializationResult struct {
	runtime *bridgeRuntime
	err     error
}

func startInitialization(ctx context.Context, config Config, open runtimeOpener) <-chan initializationResult {
	result := make(chan initializationResult, 1)
	go func() {
		runtime, err := open(ctx, config)
		result <- initializationResult{runtime: runtime, err: err}
	}()
	return result
}

func serveReadyBridge(
	ctx context.Context,
	logger *slog.Logger,
	events *lifecycleEvents,
	cancel context.CancelFunc,
	runtime *bridgeRuntime,
	control *controlWatcher,
	interval time.Duration,
) error {
	events.mu.Lock()
	events.prepareRestart = runtime.prepareRestart
	events.mu.Unlock()
	emitted, err := events.emitReady(ctx)
	if err != nil {
		return errors.Join(err, runtime.Close())
	}
	if !emitted {
		select {
		case result := <-control.result:
			return settleRunning(logger, events, cancel, runtime, result)
		case err := <-runtime.apiFailure():
			events.fail()
			cancel()
			return errors.Join(err, runtime.Close())
		case <-ctx.Done():
			control.closeInput()
			return settleRunning(logger, events, cancel, runtime, <-control.result)
		}
	}
	logger.Info("Bridge ready", "event", "bridge_ready")
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case result := <-control.result:
			return settleRunning(logger, events, cancel, runtime, result)
		case err := <-runtime.apiFailure():
			events.fail()
			cancel()
			return errors.Join(err, runtime.Close())
		case <-ctx.Done():
			events.requestStop()
			control.closeInput()
			return settleRunning(logger, events, cancel, runtime, <-control.result)
		case <-ticker.C:
			emitted, err := events.emitHeartbeat(ctx)
			if err != nil {
				return errors.Join(err, runtime.Close())
			}
			if emitted {
				logger.Info("Bridge heartbeat", "event", "bridge_heartbeat")
			}
		}
	}
}

func settleRunning(
	logger *slog.Logger,
	events *lifecycleEvents,
	cancel context.CancelFunc,
	runtime *bridgeRuntime,
	control controlResult,
) error {
	if control.err != nil {
		events.fail()
		cancel()
		return errors.Join(control.err, runtime.Close())
	}
	return stopRunningBridge(logger, events, cancel, runtime, control.reason)
}

func stopInitializingBridge(
	logger *slog.Logger,
	events *lifecycleEvents,
	cancel context.CancelFunc,
	initialization <-chan initializationResult,
	reason string,
) error {
	stoppingErr := beginStopping(logger, events, reason)
	cancel()
	initialized := <-initialization
	return finishStopping(logger, events, reason, stoppingErr, closeInitializedRuntime(initialized, true))
}

func stopInitializedBridge(
	logger *slog.Logger,
	events *lifecycleEvents,
	cancel context.CancelFunc,
	initialized initializationResult,
	reason string,
) error {
	stoppingErr := beginStopping(logger, events, reason)
	cancel()
	return finishStopping(logger, events, reason, stoppingErr, closeInitializedRuntime(initialized, true))
}

func stopRunningBridge(
	logger *slog.Logger,
	events *lifecycleEvents,
	cancel context.CancelFunc,
	runtime *bridgeRuntime,
	reason string,
) error {
	stoppingErr := beginStopping(logger, events, reason)
	cancel()
	return finishStopping(logger, events, reason, stoppingErr, runtime.Close())
}

func beginStopping(logger *slog.Logger, events *lifecycleEvents, reason string) error {
	logger.Info("Bridge stopping", "event", "bridge_stopping", "reason", reason)
	return events.emitStopping()
}

func finishStopping(
	logger *slog.Logger,
	events *lifecycleEvents,
	reason string,
	prior ...error,
) error {
	stoppedErr := events.emitStopped()
	logger.Info("Bridge stopped", "event", "bridge_stopped", "reason", reason)
	return errors.Join(append(prior, stoppedErr)...)
}

func closeInitializedRuntime(initialized initializationResult, graceful bool) error {
	return closeRuntime(initialized.runtime, initialized.err, graceful)
}

func closeRuntime(runtime *bridgeRuntime, prior error, graceful bool) error {
	if graceful {
		prior = withoutCancellation(prior)
	}
	if runtime == nil {
		return prior
	}
	return errors.Join(prior, runtime.Close())
}

func withoutCancellation(err error) error {
	if err == nil || err == context.Canceled {
		return nil
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		causes := joined.Unwrap()
		kept := make([]error, 0, len(causes))
		for _, cause := range causes {
			if cause = withoutCancellation(cause); cause != nil {
				kept = append(kept, cause)
			}
		}
		return errors.Join(kept...)
	}
	if cause := errors.Unwrap(err); cause != nil && withoutCancellation(cause) == nil {
		return nil
	}
	return err
}
