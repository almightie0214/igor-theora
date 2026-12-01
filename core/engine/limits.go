package engine

import (
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
)

type Limits struct {
	MaxSplitDepth                              int
	GoalBudgetUSD                              float64
	SharedPaths                                []string
	MaxParallelTasks                           int
	NoProgressWindow                           int
	CompactionPercent                          int
	RunTimeout, HumanWait                      time.Duration
	ProviderBackoffInitial, ProviderBackoffMax time.Duration
}

func validateLimits(l Limits) error {
	if err := config.ValidateGoalLimits(l.MaxSplitDepth, l.GoalBudgetUSD); err != nil {
		return err
	}
	if l.CompactionPercent < 50 || l.CompactionPercent > 95 {
		return fmt.Errorf("engine CompactionPercent must be from 50 to 95")
	}
	settings := []struct {
		name  string
		value int64
	}{
		{"MaxParallelTasks", int64(l.MaxParallelTasks)},
		{"NoProgressWindow", int64(l.NoProgressWindow)},
		{"RunTimeout", int64(l.RunTimeout)},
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
