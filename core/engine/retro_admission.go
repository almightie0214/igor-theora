package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) retroAdmission(ctx context.Context, r config.Retro) (*RetroTrigger, []store.Run, error) {
	_, err := os.Stat(filepath.Join(e.retroDir(), "run-now"))
	manual := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}
	history, runs, err := RetroHistory(ctx, e.deps.Store)
	if err != nil {
		return nil, nil, err
	}
	if manual {
		return &RetroTrigger{Trigger: "now"}, runs, nil
	}
	if r == (config.Retro{}) {
		r = config.Retro{Every: "1d", At: "09:00"}
	}
	due, _, slot := retroPlan(e.deps.Clock.Now(), history, r.Every, r.At, time.Local)
	if !due {
		return nil, runs, nil
	}
	return &RetroTrigger{Trigger: "schedule", Slot: slot}, runs, nil
}
