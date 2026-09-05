package bridge

import (
	"context"
	"log/slog"
)

// Run initializes and settles resources for one Bridge invocation.
// The control protocol will hold this lifetime open in its owning milestone.
func Run(ctx context.Context, config Config, logger *slog.Logger) error {
	runtime, err := openRuntime(ctx, config)
	if err != nil {
		return err
	}
	if err := runtime.Close(); err != nil {
		return err
	}
	logger.Info("Bridge stopped", "event", "bridge_stopped")
	return nil
}
