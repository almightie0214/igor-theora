package config

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func checkConfigRunIdleTimeout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	for _, tc := range []struct {
		data string
		want time.Duration
	}{
		{`{}`, 30 * time.Minute},
		{`{"tools":{"run_idle_timeout":"1ns"}}`, time.Nanosecond},
		{`{"tools":{"run_idle_timeout":"45m"}}`, 45 * time.Minute},
	} {
		cfg, err := Parse(path, []byte(tc.data))
		if err != nil || time.Duration(cfg.Tools.RunIdleTimeout) != tc.want || len(cfg.Unknown) != 0 {
			t.Fatalf("%s: tools=%+v unknown=%v err=%v", tc.data, cfg.Tools, cfg.Unknown, err)
		}
	}
}

func checkConfigUnknownKeys(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".theora", "config", "theora.json")
	for _, tc := range []struct {
		name, data string
		paths      []string
		values     func(*Config)
	}{
		{"nested containers", `{
 "PROJECT":{"BRANCH":"topic","typo":null},
 "roles":{"implementer":[{"provider":"codex","model":"custom","effort":"low","old_window":1048576,"Fallback":null}]},
 "models":{"shown":["codex:custom"],"capabilities":{"codex:custom":{"context_tokens":1234,"old_window":null,"service_tiers":[{"id":"priority","name":"Fast","description":"extra","typo":1}]}}},
 "assistant":{"mode":"sandbox","detect_threshold":0.8,"unknown":1},
 "judge":{"provider":"typesafe","model":"custom-judge","typo":null},
 "Unknown":null,"zzz":true
}`, []string{"PROJECT.typo", "Unknown", "assistant.unknown", "judge.typo", "models.capabilities.codex:custom.old_window", "models.capabilities.codex:custom.service_tiers[0].typo", "roles.implementer[0].Fallback", "roles.implementer[0].old_window", "zzz"}, func(c *Config) {
			c.Project.Branch = "topic"
			role := Role{Provider: "codex", Model: "custom", Effort: "low"}
			c.Roles.Implementer, c.Roles.Maestro = role, role
			c.Models = Models{Shown: []string{"codex:custom"}, Capabilities: map[string]ModelCapability{"codex:custom": {ContextTokens: 1234, ServiceTiers: []ModelServiceTier{{ID: "priority", Name: "Fast", Description: "extra"}}}}}
			c.Assistant = &Assistant{Mode: "sandbox", DetectThreshold: 0.8}
			c.Judge = &Judge{Provider: "typesafe", Model: "custom-judge", MonthlyUSDCap: DefaultJudgeMonthlyUSDCap}
		}},
		{"unknown null payload", `{"ignored":{"known":null},"limits":{"no_progress_window":7,"typo":null}}`, []string{"ignored", "limits.typo"}, func(c *Config) {
			c.Limits.NoProgressWindow = 7
		}},
		{"duplicate objects", `{"limits":{"max_fix_rounds":5,"typo":1},"limits":{"no_progress_window":7}}`, []string{"limits.typo"}, func(c *Config) {
			c.Limits.MaxFixRounds = 5
			c.Limits.NoProgressWindow = 7
		}},
		{"case folded order", `{"limits":{"no_progress_window":7,"NO_PROGRESS_WINDOW":9,"typo":1}}`, []string{"limits.typo"}, func(c *Config) {
			c.Limits.NoProgressWindow = 9
		}},
		{"removed keys", `{"gate":null,"project":{"release_branch":"old"},"limits":{"land_gate":false,"dirty_poll_interval":"0s","dirty_wait_limit":null,"max_input_chars":1,"tick_interval":"0s"},"roles":{"babysitter":null,"designer":[]}}`, []string{"gate", "limits.dirty_poll_interval", "limits.dirty_wait_limit", "limits.land_gate", "limits.max_input_chars", "limits.tick_interval", "project.release_branch", "roles.babysitter", "roles.designer"}, func(c *Config) {}},
		{"removed run limits", `{"limits":{"max_total_tokens":0,"max_run_duration":null,"no_progress_window":5}}`, []string{"limits.max_run_duration", "limits.max_total_tokens"}, func(c *Config) {
			c.Limits.NoProgressWindow = 5
		}},
		{"removed attempt limit", `{"limits":{"max_attempts":7,"max_fix_rounds":5,"no_progress_window":6}}`, []string{"limits.max_attempts"}, func(c *Config) {
			c.Limits.MaxFixRounds, c.Limits.NoProgressWindow = 5, 6
		}},
		{"removed attempt limit null", `{"limits":{"max_attempts":null,"max_fix_rounds":5,"no_progress_window":6}}`, []string{"limits.max_attempts"}, func(c *Config) {
			c.Limits.MaxFixRounds, c.Limits.NoProgressWindow = 5, 6
		}},
		{"removed tool keys", `{"tools":{"run_allow":[["go"]],"run_timeout":"-1s","run_idle_timeout":"45m"}}`, []string{"tools.run_allow", "tools.run_timeout"}, func(c *Config) {
			c.Tools.RunIdleTimeout = Duration(45 * time.Minute)
		}},
		{"project path", `{"project":{"path":"/elsewhere/project"}}`, []string{"project.path"}, func(c *Config) {}},
		{"project path null", `{"project":{"path":null}}`, []string{"project.path"}, func(c *Config) {}},
		{"role list window", `{"roles":{"implementer":[{"provider":"codex","model":"custom","effort":"high","context_tokens":1048576}]}}`, []string{"roles.implementer[0].context_tokens"}, func(c *Config) {
			role := Role{Provider: "codex", Model: "custom", Effort: "high"}
			c.Roles.Implementer, c.Roles.Maestro = role, role
		}},
		{"role object window", `{"roles":{"implementer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high","context_tokens":-1}}}`, []string{"roles.implementer.context_tokens"}, func(c *Config) {
			role := Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"}
			c.Roles.Implementer, c.Roles.Maestro = role, role
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse(path, []byte(tc.data))
			want := Default(root, DefaultRoles(root))
			tc.values(&want)
			want.Unknown = tc.paths
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("Parse = %+v, %v; want %+v", got, err, want)
			}
		})
	}
}

func checkSaveLimitsDropsUnknownKeys(t *testing.T) {
	text := `{
 "project":{"branch":"m\u0061in","removed":null},
 "roles":{"implementer":[{"provider":"codex","model":"custom","effort":"high","removed":1}]},
 "models":{"capabilities":{"codex:custom":{"context_tokens":123456789,"removed":null}}},
 "judge":{"provider":"typesafe","model":"j","monthly_usd_cap":1.2300e+2,"removed":null},
 "limits":{"max_parallel_tasks":2,"no_progress_window":7,"removed":true},
 "tools":{"run_allow":[["go"]],"run_timeout":"15m","run_idle_timeout":"45m"},
 "removed":null
}`
	path, _, _ := rolesFile(t, text)
	if err := SaveLimits(path, 4, 50, "45m", "20m", nil, nil); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte(`"removed"`)) || bytes.Contains(data, []byte(`"run_allow"`)) || bytes.Contains(data, []byte(`"run_timeout"`)) || !bytes.Contains(data, []byte(`"run_idle_timeout":"45m"`)) || !bytes.Contains(data, []byte(`"m\u0061in"`)) || !bytes.Contains(data, []byte(`1.2300e+2`)) {
		t.Fatalf("saved = %s, %v", data, err)
	}
	cfg, err := Parse(path, assistantData(t, path))
	if err != nil || len(cfg.Unknown) != 0 || cfg.Limits.MaxParallelTasks != 4 || cfg.Limits.NoProgressWindow != 7 || cfg.Roles.Implementer.Model != "custom" || cfg.Models.Capabilities["codex:custom"].ContextTokens != 123456789 {
		t.Fatal(cfg, err)
	}
}
