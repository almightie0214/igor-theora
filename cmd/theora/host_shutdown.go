package main

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

func (h *engineHost) shutdown(err error) (result error) {
	if h.signals != nil {
		h.signals.close()
	}
	for key, p := range h.projects {
		h.leave(key, p)
	}
	var closeErr error
	for key, p := range h.projects {
		closeErr = errors.Join(closeErr, <-p.left)
		delete(h.projects, key)
	}
	original := err
	closeErr = errors.Join(closeErr, h.quota.Close())
	defer func() { h.logShutdown(original, result, closeErr) }()
	if closeErr != nil {
		return closeErr
	}
	return err
}

func (h *engineHost) checkShutdownSignal() {
	if h.signals != nil {
		h.signals.control()
	}
}

func (h *engineHost) logProject(project, event string, err error) {
	level := slog.LevelInfo
	if err != nil {
		level = slog.LevelWarn
	}
	h.logger.Log(context.Background(), level, "host project", "project", project, "event", event, "error", err)
}

func (s *childSignals) logSignal(signal, action, path string) {
	if s.logger != nil {
		s.logger.Info("host signal", "signal", signal, "action", action, "path", path)
	}
}

func (h *engineHost) logShutdown(original, result, cleanup error) {
	cause := h.signals.cause()
	if cause == "" {
		cause = "error"
	}
	stopSeen := false
	if h.signals != nil {
		h.signals.mu.Lock()
		stopSeen = h.signals.stopSeen
		h.signals.mu.Unlock()
	}
	level := slog.LevelInfo
	if cleanup != nil {
		level = slog.LevelWarn
	}
	h.logger.Log(context.Background(), level, "host shutdown", "cause", cause, "error", original,
		"stop_seen", stopSeen, "result", shutdownResult(result), "cleanup_error", cleanup)
}

func shutdownResult(err error) string {
	if err == nil || errors.Is(err, context.Canceled) {
		return "stop"
	}
	return "failure"
}

func logChildExit(logger *slog.Logger, code int, elapsed time.Duration, action, stopReason string) {
	logger.Info("child exited", "code", code, "elapsed_ms", elapsed.Milliseconds(), "action", action, "stop_reason", stopReason)
}
