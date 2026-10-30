package agent

import (
	"errors"
	"time"
)

type Limits struct {
	NoProgressWindow  int
	CompactionPercent int
	RunTimeout        time.Duration
}

func limitsWithDefaults(l Limits) Limits {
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

func validateLimits(l Limits) error {
	if l.CompactionPercent < 50 || l.CompactionPercent > 95 {
		return errors.New("compaction percent must be between 50 and 95")
	}
	if l.NoProgressWindow < 1 {
		return errors.New("progress window must be positive")
	}
	if l.RunTimeout < 0 {
		return errors.New("run timeout must be positive")
	}
	return nil
}
