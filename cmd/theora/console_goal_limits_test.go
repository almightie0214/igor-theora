package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
)

func TestLimitsGoalGuardrails(t *testing.T) {
	testHome(t)
	dir, _, c, h := writeConsoleWake(t, "127.0.0.1:1234")
	path := settingsFileIn("theora.json")
	wakes := 0
	c.wakeEngine = func(string, string) { wakes++ }
	base := `{"human_wait":"20m","max_parallel_tasks":4,"compaction_percent":80,"run_idle_timeout":"30m"`
	for _, tc := range []struct {
		fields string
		depth  int
		budget float64
	}{
		{`,"max_split_depth":3,"goal_budget_usd":12.5`, 3, 12.5},
		{"", 3, 12.5},
		{`,"max_split_depth":0,"goal_budget_usd":0`, 0, 0},
	} {
		out := consolePost(h, "/settings/limits", base+tc.fields+"}")
		if out.Code != 200 {
			t.Fatalf("save %s: %d %s", tc.fields, out.Code, out.Body)
		}
		settings, err := consoleSettings(dir)
		if err != nil {
			t.Fatal(err)
		}
		limits := settings["limits"].(consoleRow)
		if limits["max_split_depth"] != tc.depth || limits["goal_budget_usd"] != tc.budget {
			t.Fatalf("limits = %#v", limits)
		}
		if tc.fields != "" {
			var response map[string]any
			if err := json.Unmarshal(out.Body.Bytes(), &response); err != nil || response["max_split_depth"] != float64(tc.depth) || response["goal_budget_usd"] != tc.budget {
				t.Fatalf("response = %s, %v", out.Body, err)
			}
		}
	}
	before := readFileString(t, path)
	for _, fields := range []string{`,"max_split_depth":-1`, `,"max_split_depth":1.5`, `,"goal_budget_usd":-0.01`, `,"goal_budget_usd":1e999`} {
		out := consolePost(h, "/settings/limits", base+fields+"}")
		if out.Code != 400 || readFileString(t, path) != before || wakes != 3 {
			t.Fatalf("invalid %s: %d %s wakes=%d", fields, out.Code, out.Body, wakes)
		}
	}
}

func TestRunGoalLimitsConfig(t *testing.T) {
	cfg := config.Default(t.TempDir(), "")
	cfg.Limits.MaxSplitDepth, cfg.Limits.GoalBudgetUSD = 4, 25.5
	got := engineLimits(cfg)
	if got.MaxSplitDepth != 4 || got.GoalBudgetUSD != 25.5 {
		t.Fatalf("engine limits = %+v", got)
	}
	data, err := json.Marshal(cfg)
	if err != nil || !strings.Contains(string(data), `"max_split_depth":4`) || !strings.Contains(string(data), `"goal_budget_usd":25.5`) {
		t.Fatalf("config = %s, %v", data, err)
	}
}
