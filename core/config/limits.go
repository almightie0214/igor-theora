package config

import (
	"encoding/json"
	"fmt"
	"math"
	"time"
)

func ValidateGoalLimits(depth int, budget float64) error {
	if depth < 0 {
		return fmt.Errorf("max_split_depth must be nonnegative (0 = unlimited)")
	}
	if budget < 0 || math.IsNaN(budget) || math.IsInf(budget, 0) {
		return fmt.Errorf("goal_budget_usd must be finite and nonnegative (0 = unlimited)")
	}
	return nil
}

type GoalLimitsUpdate struct {
	MaxSplitDepth *int     `json:"max_split_depth"`
	GoalBudgetUSD *float64 `json:"goal_budget_usd"`
}

func (g GoalLimitsUpdate) Validate() error {
	var depth int
	var budget float64
	if g.MaxSplitDepth != nil {
		depth = *g.MaxSplitDepth
	}
	if g.GoalBudgetUSD != nil {
		budget = *g.GoalBudgetUSD
	}
	return ValidateGoalLimits(depth, budget)
}

func SaveLimits(path string, maxParallel, compactionPercent int, idle, humanWait string, goals GoalLimitsUpdate, revision *string) error {
	if err := goals.Validate(); err != nil {
		return err
	}
	if maxParallel < 1 || maxParallel > 16 {
		return fmt.Errorf("max_parallel_tasks must be an integer from 1 to 16")
	}
	if err := validateCompactionPercent(compactionPercent); err != nil {
		return err
	}
	duration, err := time.ParseDuration(idle)
	if err != nil || duration <= 0 {
		return fmt.Errorf("tools.run_idle_timeout must be a positive duration")
	}
	duration, err = time.ParseDuration(humanWait)
	if err != nil || duration <= 0 {
		return fmt.Errorf("limits.human_wait must be a positive duration")
	}
	wait, err := json.Marshal(humanWait)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(idle)
	if err != nil {
		return err
	}
	changes := map[string]map[string]json.RawMessage{
		"limits": {
			"max_parallel_tasks": json.RawMessage(fmt.Sprint(maxParallel)),
			"compaction_percent": json.RawMessage(fmt.Sprint(compactionPercent)),
			"human_wait":         wait,
		},
		"tools": {"run_idle_timeout": raw},
	}
	if goals.MaxSplitDepth != nil {
		changes["limits"]["max_split_depth"] = json.RawMessage(fmt.Sprint(*goals.MaxSplitDepth))
	}
	if goals.GoalBudgetUSD != nil {
		changes["limits"]["goal_budget_usd"] = json.RawMessage(fmt.Sprint(*goals.GoalBudgetUSD))
	}
	return saveKeys(path, changes, revision)
}

func validateCompactionPercent(percent int) error {
	if percent < 50 || percent > 95 {
		return fmt.Errorf("limits.compaction_percent must be an integer from 50 to 95")
	}
	return nil
}

func saveKeys(path string, changes map[string]map[string]json.RawMessage, revision *string) error {
	rolesMu.Lock()
	defer rolesMu.Unlock()
	data, err := readConfigBytes(path)
	if err != nil {
		return err
	}
	if revision != nil && rolesRevision(data) != *revision {
		return ErrConfigChanged
	}
	fields, err := configFields(data)
	if err != nil {
		return err
	}
	for object, members := range changes {
		fields[object], err = replaceConfigMembers(fields[object], members)
		if err != nil {
			return fmt.Errorf("%s: %w", object, err)
		}
	}
	next, err := writeConfig(path, rawConfig(fields))
	if err == nil && revision != nil {
		*revision = next
	}
	return err
}
