package agent

import (
	"errors"
	"time"
)

type Limits struct {
	MaxTotalTokens, NoProgressWindow int
	MaxRunDuration, RunTimeout       time.Duration
	CompactionPercent                int
}

// The engine passes remaining budgets on continuation; zero must not grant a fresh budget.
func limitsWithDefaults(l Limits, continued bool) Limits {
	if l.MaxTotalTokens == 0 && !continued {
		l.MaxTotalTokens = 1000000
	}
	if l.MaxRunDuration == 0 && !continued {
		l.MaxRunDuration = 2 * time.Hour
	}
	if l.CompactionPercent == 0 {
		l.CompactionPercent = 50
	}
	if l.NoProgressWindow == 0 {
		l.NoProgressWindow = 4
	}
	if l.RunTimeout == 0 {
		l.RunTimeout = 15 * time.Minute
	}
	return l
}

func validateLimits(l Limits, continued bool) error {
	if l.CompactionPercent < 50 || l.CompactionPercent > 95 {
		return errors.New("compaction percent must be between 50 and 95")
	}
	if (l.MaxTotalTokens < 1 && !continued) || l.NoProgressWindow < 1 {
		return errors.New("token and progress limits must be positive")
	}
	if (l.MaxRunDuration < 0 && !continued) || l.RunTimeout < 0 {
		return errors.New("run durations must be positive")
	}
	return nil
}
