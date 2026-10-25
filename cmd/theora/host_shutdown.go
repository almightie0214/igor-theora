package main

import (
	"context"
	"errors"

	"github.com/almightie0214/igor-theora/core/engine"
)

func (h *engineHost) shutdown(err error) error {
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
	var switching *engine.ErrRestartInto
	if errors.As(err, &switching) && h.signals != nil {
		// close cancels the inner context even without an external shutdown request.
		h.signals.control()
		switch h.signals.cause() {
		case "stop", "interrupt":
			err = context.Canceled
		}
	}
	if h.replace.project("").Pending() && (!errors.As(err, &switching) || h.signals.isHalted()) {
		closeErr = errors.Join(closeErr, clearCandidateBinary(h.binary))
	}
	closeErr = errors.Join(closeErr, h.quota.Close())
	if closeErr != nil {
		h.logger.Warn("host shutdown failed", "cause", err, "error", closeErr)
		return closeErr
	}
	if h.signals.isHalted() && errors.Is(err, context.Canceled) {
		return &engine.ErrRestartInto{}
	}
	return err
}
