package bridge

import "log/slog"

// Run constructs the in-process module boundaries for one Bridge invocation.
// Process protocol and resource lifetimes are added by their owning milestones.
func Run(_ Config, logger *slog.Logger) error {
	_ = New()
	logger.Info("Bridge stopped", "event", "bridge_stopped")
	return nil
}
