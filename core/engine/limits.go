package engine

import (
	"fmt"
	"time"
)

type Limits struct {
	SharedPaths                                 []string
	MaxParallelTasks, MaxAttempts, MaxFixRounds int
	MaxTotalTokens, NoProgressWindow            int
	CompactionPercent                           int
	MaxRunDuration, RunTimeout, HumanWait       time.Duration
	ProviderBackoffInitial, ProviderBackoffMax  time.Duration
}

func validateLimits(l Limits) error {
	if l.CompactionPercent < 50 || l.CompactionPercent > 95 {
		return fmt.Errorf("engine CompactionPercent must be from 50 to 95")
	}
	settings := []struct {
		name  string
		value int64
	}{
		{"MaxParallelTasks", int64(l.MaxParallelTasks)}, {"MaxAttempts", int64(l.MaxAttempts)},
		{"MaxFixRounds", int64(l.MaxFixRounds)}, {"MaxTotalTokens", int64(l.MaxTotalTokens)},
		{"NoProgressWindow", int64(l.NoProgressWindow)},
		{"MaxRunDuration", int64(l.MaxRunDuration)}, {"RunTimeout", int64(l.RunTimeout)},
		{"HumanWait", int64(l.HumanWait)},
		{"ProviderBackoffInitial", int64(l.ProviderBackoffInitial)}, {"ProviderBackoffMax", int64(l.ProviderBackoffMax)},
	}
	for _, setting := range settings {
		if setting.value <= 0 {
			return fmt.Errorf("engine limit %s must be positive", setting.name)
		}
	}
	if l.ProviderBackoffMax < l.ProviderBackoffInitial {
		return fmt.Errorf("engine ProviderBackoffMax must be at least ProviderBackoffInitial")
	}
	return nil
}
