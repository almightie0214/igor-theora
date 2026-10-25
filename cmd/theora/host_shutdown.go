package main

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/almightie0214/igor-theora/core/engine"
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
	var restart *engine.ErrRestartInto
	switching := errors.As(err, &restart)
	if switching {
		h.checkShutdownSignal()
		switch h.signals.cause() {
		case "stop", "interrupt":
			err = context.Canceled
		}
	}
	pending := h.replace.project("").Pending()
	candidate, candidateErr := h.shutdownCandidate(err, pending)
	closeErr = errors.Join(closeErr, candidateErr, h.quota.Close())
	defer func() { h.logShutdown(original, result, closeErr, switching, pending, candidate) }()
	if closeErr != nil {
		return closeErr
	}
	if h.signals.isHalted() && errors.Is(err, context.Canceled) {
		return &engine.ErrRestartInto{}
	}
	return err
}

func (h *engineHost) shutdownCandidate(err error, pending bool) (string, error) {
	if !pending {
		return "not_pending", nil
	}
	var restart *engine.ErrRestartInto
	if errors.As(err, &restart) && !h.signals.isHalted() {
		return "kept", nil
	}
	if err := clearCandidateBinary(h.binary); err != nil {
		return "failed", err
	}
	return "removed", nil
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

func (r *hostReplace) logPending() {
	if r.logger != nil {
		r.logger.Info("switch pending", "head", r.head, "source", r.source, "since", r.since)
	}
}

func switchVerdict(safe bool, err error) string {
	if err != nil {
		return "error: " + err.Error()
	}
	if safe {
		return "safe"
	}
	return "unsafe"
}

func (r *hostReplace) logCheck(head string, forced bool, projects, verdicts []string, ready bool, err error) {
	if r.logger == nil {
		return
	}
	r.logger.Info("switch check", "head", head, "forced", forced, "projects", projects, "verdicts", verdicts, "ready", ready, "error", err)
	if ready {
		r.logger.Info("switch decided", "head", head, "forced", forced, "projects", projects)
	}
}

func (h *engineHost) logShutdown(original, result, cleanup error, switching, pending bool, candidate string) {
	cause := h.signals.cause()
	if cause == "" {
		cause = "error"
		if switching {
			cause = "switch"
		}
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
		"halted", h.signals.isHalted(), "stop_seen", stopSeen, "pending", pending, "switching", switching,
		"candidate", candidate, "result", shutdownResult(result), "cleanup_error", cleanup)
}

func shutdownResult(err error) string {
	var restart *engine.ErrRestartInto
	if errors.As(err, &restart) {
		return "restart"
	}
	if err == nil || errors.Is(err, context.Canceled) {
		return "stop"
	}
	return "failure"
}

func logChildExit(logger *slog.Logger, code int, elapsed time.Duration, action, stopReason string) {
	logger.Info("child exited", "code", code, "elapsed_ms", elapsed.Milliseconds(), "action", action, "stop_reason", stopReason)
}
