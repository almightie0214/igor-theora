package config

import (
	"math"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigGoalLimits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	for _, tc := range []struct {
		raw    string
		depth  int
		budget float64
	}{
		{`{}`, 0, 0},
		{`{"limits":{"max_split_depth":0,"goal_budget_usd":0}}`, 0, 0},
		{`{"limits":{"max_split_depth":3,"goal_budget_usd":12.5}}`, 3, 12.5},
	} {
		cfg, err := Parse(path, []byte(tc.raw))
		if err != nil || cfg.Limits.MaxSplitDepth != tc.depth || cfg.Limits.GoalBudgetUSD != tc.budget {
			t.Fatalf("parse %s: limits=%+v error=%v", tc.raw, cfg.Limits, err)
		}
		if len(cfg.Ignored.Home) != 0 {
			t.Fatalf("guardrail settings ignored: %v", cfg.Ignored.Home)
		}
	}
	for _, raw := range []string{`{"max_split_depth":-1}`, `{"max_split_depth":1.5}`, `{"goal_budget_usd":-1}`, `{"goal_budget_usd":1e999}`} {
		if _, err := Parse(path, []byte(`{"limits":`+raw+`}`)); err == nil {
			t.Fatalf("accepted invalid limits %s", raw)
		}
	}
}

func TestGoalLimitsRejectNonFiniteBudget(t *testing.T) {
	for _, budget := range []float64{-1, math.NaN(), math.Inf(1), math.Inf(-1)} {
		cfg := Default(t.TempDir(), t.TempDir())
		cfg.Limits.GoalBudgetUSD = budget
		if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), "goal_budget_usd") {
			t.Fatalf("accepted budget %v: %v", budget, err)
		}
		goals := GoalLimitsUpdate{GoalBudgetUSD: new(budget)}
		if err := SaveLimits(filepath.Join(t.TempDir(), "theora.json"), 2, 50, "30m", "20m", goals, nil); err == nil {
			t.Fatalf("saved invalid budget %v", budget)
		}
	}
}
