package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestConfigParsing(t *testing.T) {
	configHome(t)
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"ParseMatchesLoad", checkParseMatchesLoad},
		{"ProjectPathLocation", checkProjectPathLocation},
		{"ConfigMissingKeysAndInvalidValues", checkConfigMissingKeysAndInvalidValues},
		{"RunIdleTimeout", checkConfigRunIdleTimeout},
		{"HumanWait", checkConfigHumanWait},
		{"RemovedProjectKey", checkRemovedProjectKey},
		{"RemovedRoleKey", checkRemovedRoleKey},
		{"ParseGate", checkParseGate},
		{"ParseGateIgnoredKeys", checkParseGateIgnoredKeys},
		{"UnknownKeysIgnored", checkConfigUnknownKeysIgnored},
		{"JudgeSettings", checkJudgeConfig},
		{"RetrievalSettings", checkRetrievalConfig},
		{"JudgeMonthlyCap", checkJudgeMonthlyCap},
		{"SaveJudge", checkJudgeSave},
		{"SaveJudgeChanged", checkJudgeSaveChanged},
		{"SaveJudgeKeyCase", checkJudgeKeyCase},
		{"SaveJudgeRejected", checkJudgeSaveRejected},
		{"SaveJudgeCap", checkJudgeCapSave},
		{"SaveJudgeCapRejected", checkJudgeCapRejected},
		{"SharedSettings", checkConfigSharedSettings},
		{"SharedSettingsKeyCase", checkConfigSharedSettingsKeyCase},
		{"SharedSettingsDuplicates", checkConfigSharedSettingsDuplicates},
		{"SharedSettingsAbsent", checkConfigSharedSettingsAbsent},
		{"SharedSettingsErrors", checkConfigSharedSettingsErrors},
	} {
		t.Run(tc.name, tc.run)
	}
}

func checkJudgeConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	for _, provider := range append([]string{"typesafe", "google"}, Providers...) {
		data, err := json.Marshal(map[string]any{"judge": Judge{Provider: provider, Model: "chosen"}})
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := Parse(path, data)
		if slices.Contains(CLIProviders, provider) {
			if err == nil || !strings.Contains(err.Error(), "judge.provider") {
				t.Fatalf("CLI judge %s accepted: %v", provider, err)
			}
			continue
		}
		if err != nil || cfg.Judge == nil || cfg.Judge.Provider != provider || cfg.Judge.Model != "chosen" {
			t.Fatalf("provider %s: judge=%+v err=%v", provider, cfg.Judge, err)
		}
	}
	for _, data := range []string{
		`{"judge":{"provider":"unknown","model":"chosen"}}`,
		`{"judge":{"provider":"codex","model":" "}}`,
		`{"judge":{"provider":"codex"}}`,
		`{"judge":{"provider":"codex","model":"chosen","url":"http://localhost"}}`,
		`{"judge":{"provider":"google","model":"gemini-decision-1","url":"http://localhost"}}`,
		`{"judge":{"provider":"typesafe","model":"chosen","url":"file:///judge"}}`,
	} {
		if _, err := Parse(path, []byte(data)); err == nil {
			t.Fatalf("accepted %s", data)
		}
	}
	for _, tc := range []struct {
		name string
		j    *Judge
		id   string
		jev  bool
	}{
		{"default", nil, "typesafe:jev-preview", true},
		{"jev", &Judge{Provider: "typesafe", Model: "jev-preview", MonthlyUSDCap: .01}, "typesafe:jev-preview", true},
		{"local", &Judge{Provider: "typesafe", Model: "laya", URL: "http://localhost/v1/systemone", MonthlyUSDCap: .01}, "local:laya", false},
		{"chat", &Judge{Provider: "codex", Model: "luna", MonthlyUSDCap: .01}, "codex:luna", false},
		{"google", &Judge{Provider: "google", Model: "gemini-decision-1", MonthlyUSDCap: .01}, "google:gemini-decision-1", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.j.ModelID() != tc.id || tc.j.IsJev() != tc.jev {
				t.Fatalf("model=%s jev=%v", tc.j.ModelID(), tc.j.IsJev())
			}
			wantCap := tc.j != nil && tc.jev
			if tc.j.Capped(1000000) != wantCap {
				t.Fatalf("cap=%v want=%v", tc.j.Capped(1000000), wantCap)
			}
		})
	}
}

func checkJudgeSave(t *testing.T) {
	for _, initial := range []string{`{}`, `{"judge":{"provider":"typesafe","model":"jev-preview","monthly_usd_cap":0}}`, `{"judge":{"provider":"typesafe","model":"jev-preview","usd_per_million_input":0.12300,"monthly_usd_cap":4.50},"cache":{"chat_minutes":12}}`} {
		path := filepath.Join(t.TempDir(), "theora.json")
		writeSettingsFile(t, path, initial)
		revision := rolesRevision([]byte(initial))
		for _, next := range []Judge{
			{Provider: "typesafe", Model: "laya", URL: "http://localhost:8080/v1/systemone"},
			{Provider: "codex", Model: "luna"},
			{Provider: "google", Model: "gemini-decision-1"},
			{Provider: "typesafe", Model: "jev-preview"},
		} {
			before := rawFields(t, readSettingsFile(t, path))
			var err error
			var changed bool
			revision, changed, err = SaveJudge(path, next, revision)
			if err != nil || !changed {
				t.Fatalf("save changed=%v err=%v", changed, err)
			}
			data := readSettingsFile(t, path)
			cfg, err := Parse(path, data)
			if err != nil || cfg.Judge == nil {
				t.Fatalf("saved judge=%+v err=%v", cfg.Judge, err)
			}
			if got := []string{cfg.Judge.Provider, cfg.Judge.Model, cfg.Judge.URL, revision}; !reflect.DeepEqual(got, []string{next.Provider, next.Model, next.URL, rolesRevision(data)}) {
				t.Fatalf("saved selection=%v", got)
			}
			after := rawFields(t, data)
			priorJudge := map[string]json.RawMessage{}
			if before["judge"] != nil {
				priorJudge = rawFields(t, before["judge"])
			}
			gotJudge := rawFields(t, after["judge"])
			for _, key := range []string{"usd_per_million_input", "monthly_usd_cap"} {
				if string(gotJudge[key]) != string(priorJudge[key]) {
					t.Fatalf("judge.%s changed: %s", key, data)
				}
			}
			if next.URL == "" && gotJudge["url"] != nil {
				t.Fatalf("empty url retained: %s", data)
			}
			delete(before, "judge")
			delete(after, "judge")
			if !reflect.DeepEqual(before, after) {
				t.Fatalf("other settings changed: %s", data)
			}
		}
	}
}

func checkJudgeSaveRejected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	original := `{"judge":{"provider":"typesafe","model":"jev-preview"}}`
	writeSettingsFile(t, path, original)
	valid := Judge{Provider: "codex", Model: "luna"}
	if _, changed, err := SaveJudge(path, valid, "stale"); err != ErrConfigChanged || changed {
		t.Fatalf("revision changed=%v error=%v", changed, err)
	}
	for _, invalid := range []Judge{
		{Provider: "unknown", Model: "luna"},
		{Provider: "codex", Model: " "},
		{Provider: "codex", Model: "luna", URL: "http://localhost"},
		{Provider: "google", Model: "gemini-decision-1", URL: "http://localhost"},
		{Provider: "typesafe", Model: "laya", URL: "file:///judge"},
	} {
		if _, changed, err := SaveJudge(path, invalid, rolesRevision([]byte(original))); err == nil || changed {
			t.Fatalf("input=%+v changed=%v error=%v", invalid, changed, err)
		}
	}
	writeErr := fmt.Errorf("config write failed")
	var attempted []byte
	revision, changed, err := saveJudge(path, valid, rolesRevision([]byte(original)), func(_ string, data []byte) (string, error) {
		attempted = data
		return "", writeErr
	})
	if err != writeErr || changed || revision != "" || len(attempted) == 0 || string(readSettingsFile(t, path)) != original {
		t.Fatalf("write revision=%q changed=%v error=%v", revision, changed, err)
	}
	original = `{"judge":{"provider":"typesafe","model":"jev-preview","usd_per_million_input":-1}}`
	writeSettingsFile(t, path, original)
	if _, changed, err := SaveJudge(path, valid, rolesRevision([]byte(original))); err == nil || changed || string(readSettingsFile(t, path)) != original {
		t.Fatalf("invalid candidate changed=%v error=%v", changed, err)
	}
}

func checkJudgeSaveChanged(t *testing.T) {
	jev := Judge{Provider: "typesafe", Model: "jev-preview"}
	for _, tc := range []struct {
		name, original string
		next           Judge
		changed        bool
	}{
		{"default", `{}`, jev, false},
		{"reordered", `{"judge":{"url":"","model":"jev-preview","provider":"typesafe"}}`, jev, false},
		{"folded duplicates and removed keys", `{"judge":{"provider":"typesafe","Provider":"codex","model":"old","MODEL":"luna","url":"http://localhost:7","URL":"","usd_per_million_input":0.25}}`, Judge{Provider: "codex", Model: "luna"}, false},
		{"provider changed", `{"judge":{"provider":"typesafe","model":"jev-preview"}}`, Judge{Provider: "codex", Model: "jev-preview"}, true},
		{"model changed", `{"judge":{"provider":"codex","model":"old"}}`, Judge{Provider: "codex", Model: "new"}, true},
		{"url changed", `{"judge":{"provider":"typesafe","model":"local","url":"http://localhost:7"}}`, Judge{Provider: "typesafe", Model: "local", URL: "http://localhost:8"}, true},
		{"invalid old provider", `{"judge":{"provider":"bad","model":"old"}}`, jev, true},
		{"invalid old url", `{"judge":{"provider":"typesafe","model":"jev-preview","url":null}}`, jev, true},
	} {
		path := filepath.Join(t.TempDir(), "theora.json")
		writeSettingsFile(t, path, tc.original)
		revision, changed, err := SaveJudge(path, tc.next, rolesRevision([]byte(tc.original)))
		if err != nil || changed != tc.changed {
			t.Fatalf("%s: changed=%v want=%v error=%v", tc.name, changed, tc.changed, err)
		}
		data := readSettingsFile(t, path)
		cfg, err := Parse(path, data)
		if err != nil || cfg.Judge == nil || cfg.Judge.Provider != tc.next.Provider || cfg.Judge.Model != tc.next.Model || cfg.Judge.URL != tc.next.URL || revision != rolesRevision(data) {
			t.Fatalf("%s: saved judge=%+v revision=%q error=%v", tc.name, cfg.Judge, revision, err)
		}
	}
}

func TestContextWindow(t *testing.T) {
	for _, tc := range []struct {
		name, provider, model string
		catalog, want         int
		source                string
	}{
		{"catalog", "codex", "gpt-6.1-sol", 872000, 872000, "catalog"},
		{"catalog-unknown", "codex", "new-model", 456, 456, "catalog"},
		{"gpt", "codex", "gpt-6.1-sol", 0, 1050000, "table"},
		{"grok", "xai", "grok-4.7", 0, 500000, "table"},
		{"opus", "claude", "claude-opus-4-6", 0, 1000000, "table"},
		{"opus-prefix", "claude", "claude-opus-future", 0, 1000000, "table"},
		{"negative-catalog", "codex", "gpt-6.1-sol", -1, 1050000, "table"},
		{"unknown", "codex", "new-model", 0, 0, ""},
		{"catalog-xai", "xai", "new-model", 456, 456, "catalog"},
		{"not-prefix", "claude", "not-claude-opus-4-6", 0, 0, ""},
		{"not-exact", "codex", "gpt-6.1-sol-extra", 0, 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			role := Role{Provider: tc.provider, Model: tc.model}
			got, source, err := ResolveContextTokens("reviewer", role, map[string]int{tc.model: tc.catalog})
			if got != tc.want || source != tc.source || (err != nil) != (tc.want == 0) {
				t.Fatalf("resolution = %d, %q, %v; want %d, %q", got, source, err, tc.want, tc.source)
			}
		})
	}
	shared := configHome(t)
	path := filepath.Join(t.TempDir(), ".theora", "config", "theora.json")
	writeSettingsFile(t, shared, `{"roles":{"reviewer":{"provider":"codex","model":"new-model","effort":"high"}}}`)
	writeSettingsFile(t, path, `{"project":{"branch":"main"}}`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("unknown model rejected at load: %v", err)
	}
	_, _, err = ResolveContextTokens("reviewer", cfg.Roles.Reviewer, nil)
	if err == nil || err.Error() != "모델 new-model의 창을 모른다. 사용 모델에서 창을 적어라 (roles.reviewer)" {
		t.Fatalf("unknown model resolution error: %v", err)
	}
	checkRoleWindowJSON(t)
}

func checkRoleWindowJSON(t *testing.T) {
	window := NewRoleWindow(Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high", ServiceTier: "priority"}, 1050000)
	data, err := json.Marshal(window)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"provider":"codex","model":"gpt-6.1-sol","effort":"high","service_tier":"priority","context_tokens":1050000}` {
		t.Fatalf("role window JSON: %s", data)
	}
	var got RoleWindow
	if err := json.Unmarshal(data, &got); err != nil || !reflect.DeepEqual(got, window) {
		t.Fatalf("role window round trip: %#v, %v", got, err)
	}
	empty, err := json.Marshal(NewRoleWindow(Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"}, 1050000))
	if err != nil || string(empty) != `{"provider":"codex","model":"gpt-6.1-sol","effort":"high","context_tokens":1050000}` {
		t.Fatalf("empty tier window JSON: %s, %v", empty, err)
	}
}

func TestConfigWrites(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"AmbiguousTopLevelKeys", checkAmbiguousTopLevelKeys},
		{"FoldedUpdates", checkFoldedUpdates},
		{"SaveRoleKeepsOtherKeys", checkSaveRoleKeepsOtherKeys},
		{"SaveRetrieval", checkRetrievalSave},
		{"RemovedRoleWrites", checkRemovedRoleWrites},
		{"SaveRoleConcurrent", checkSaveRoleConcurrent},
		{"SaveRoleConflict", checkSaveRoleConflict},
		{"OptionalRoleWrites", func(t *testing.T) {
			for _, name := range []string{"librarian"} {
				t.Run(name, func(t *testing.T) { checkOptionalRoleSave(t, name) })
			}
		}},
		{"SaveRoleInvalidLeavesFile", checkSaveRoleInvalidLeavesFile},
		{"SaveRoleValidatesPublishedVersion", checkSaveRoleValidatesPublishedVersion},
		{"SaveLimitsKeepsOtherKeys", checkSaveLimitsKeepsOtherKeys},
		{"RemovedFixRoundsKey", checkRemovedFixRoundsKey},
		{"PartialSaveRevision", checkPartialSaveRevision},
		{"SaveLimitsInvalidLeavesFile", func(t *testing.T) {
			path, unchanged := settingsFixture(t)
			for _, limits := range [][2]int{{0, 80}, {17, 80}, {3, 49}, {3, 96}} {
				if err := SaveLimits(path, limits[0], limits[1], "30m", "20m", GoalLimitsUpdate{}, nil); err == nil {
					t.Fatalf("accepted invalid limits %v", limits)
				}
				if got := readSettingsFile(t, path); string(got) != string(unchanged) {
					t.Fatalf("invalid limits %v changed file: %s", limits, got)
				}
			}
			for _, idle := range []string{"", "0", "0s", "-1s", "invalid", "999999999999999999999h"} {
				if err := SaveLimits(path, 3, 80, idle, "20m", GoalLimitsUpdate{}, nil); err == nil {
					t.Fatalf("accepted invalid idle duration %q", idle)
				}
				if got := readSettingsFile(t, path); string(got) != string(unchanged) {
					t.Fatalf("invalid idle duration %q changed file: %s", idle, got)
				}
				if err := SaveLimits(path, 3, 80, "30m", idle, GoalLimitsUpdate{}, nil); err == nil {
					t.Fatalf("accepted invalid human wait duration %q", idle)
				}
				if got := readSettingsFile(t, path); string(got) != string(unchanged) {
					t.Fatalf("invalid human wait duration %q changed file: %s", idle, got)
				}
			}
		}},
		{"ShownModelsConfig", checkShownModelsConfig},
		{"FirstSave", checkFirstConfigSave},
		{"SaveKeepsUnknownKeys", checkSaveKeepsUnknownKeys},
		{"UnknownPairKeys", checkUnknownPairKeys},
	} {
		t.Run(tc.name, tc.run)
	}
}

func TestHarnessConfiguration(t *testing.T) {
	configHome(t)
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"ConfigHarnessContractValues", checkConfigHarnessContractValues},
		{"ConfigSharedPathsDefault", checkConfigSharedPathsDefault},
		{"ConfigSharedPathsRejectsInvalid", checkConfigSharedPathsRejectsInvalid},
		{"LoadMCP", checkLoadMCP},
	} {
		t.Run(tc.name, tc.run)
	}
}

func checkConfigHarnessContractValues(t *testing.T) {
	previous := BuildSourceRoot
	t.Cleanup(func() { BuildSourceRoot = previous })
	BuildSourceRoot = filepath.Join(t.TempDir(), "source")
	writeBundledTree(t, BuildSourceRoot)
	roles := filepath.Join(t.TempDir(), "custom-roles")
	root := t.TempDir()
	path := filepath.Join(root, ".theora", "config", "theora.json")
	for _, value := range []string{DefaultHarness(), "", filepath.Join(t.TempDir(), "custom.md")} {
		data, err := json.Marshal(map[string]any{"project": map[string]string{"harness_contract": value, "role_contracts": roles}})
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := Parse(path, data)
		if err != nil || cfg.Project.HarnessContract != value || cfg.Project.RoleContracts != roles {
			t.Fatalf("parse=%+v err=%v", cfg.Project, err)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		got, err := Load(path)
		if err != nil || got.Project.HarnessContract != value || got.Project.RoleContracts != roles {
			t.Fatalf("load=%+v err=%v", got.Project, err)
		}
	}
	cfg, err := Parse(path, []byte(`{}`))
	if err != nil || cfg.Project.HarnessContract != filepath.Join(BuildSourceRoot, "roles", "AGENTS.md") || cfg.Project.RoleContracts != filepath.Join(BuildSourceRoot, "roles") {
		t.Fatalf("omitted harness=%+v err=%v", cfg.Project, err)
	}
}

func checkConfigMissingKeysAndInvalidValues(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".theora", "config", "theora.json")
	for _, data := range []string{`{}`, `{"limits":{"no_progress_window":4}}`} {
		got, err := Parse(path, []byte(data))
		if err != nil {
			t.Fatal(err)
		}
		// 기대값은 production과 같은 기본값 결정에서 얻는다(소스 checkout 경로를 고정하지 않는다).
		want := Default(root, DefaultRoles(root))
		if err != nil || !reflect.DeepEqual(got, want) || got.Limits.CompactionPercent != 50 || got.Limits.HumanWait != Duration(20*time.Minute) {
			t.Fatalf("defaults for %s = %#v, %v", data, got, err)
		}
	}
	for _, percent := range []int{50, 95, 81} {
		data := []byte(fmt.Sprintf(`{"limits":{"compaction_percent":%d}}`, percent))
		cfg, err := Parse(path, data)
		if err != nil || cfg.Limits.CompactionPercent != percent {
			t.Fatalf("explicit percent %d: limits=%+v err=%v", percent, cfg.Limits, err)
		}
	}
	invalid := []string{
		`{"roles":{"reviewer":{"provider": "openai"}}}`, `{"roles":{"implementer":{"provider": "openai"}}}`,
		`{"roles":{"reviewer":{"provider":null}}}`,
		`{"limits":{"max_parallel_tasks":0}}`, `{"limits":{"no_progress_window":-1}}`,
		`{"limits":{"no_progress_window":0}}`,
		`{"limits":{"compaction_percent":49}}`, `{"limits":{"compaction_percent":96}}`,
		`{"limits":{"compaction_percent":0}}`, `{"limits":{"compaction_percent":null}}`,
		`{"limits":{"compaction_percent":80.5}}`, `{"limits":{"compaction_percent":"80"}}`,
		`{"tools":{"run_idle_timeout":"-1s"}}`, `{"tools":{"run_idle_timeout":"0s"}}`,
		`{"tools":{"run_idle_timeout":null}}`, `{"tools":{"run_idle_timeout":"never"}}`,
		`{"tools":{"run_idle_timeout":30}}`,
		`{"limits":{"provider_backoff_initial":"0s"}}`, `{"limits":{"provider_backoff_max":"0s"}}`,
		`{"limits":{"provider_backoff_initial":"31m"}}`,
		`{"project":{"role_contracts":"roles"}}`,
		`{"project":{"harness_contract":"AGENTS.md"}}`, `{"project":{"harness_contract":null}}`,
		`{"project":{"branch":""}}`,
		`[]`, `42`, `{"assistant":null}`, `{"judge":null}`, `{"limits":{"no_progress_window":"three"}}`, `null`, `{"project":null}`, `{"limits":{"no_progress_window":null}}`,
		`{"roles":{"implementer":{"model":null}}}`,
		`{} {}`, `{"typo":1} {}`, `{"project":`,
	}
	for _, data := range invalid {
		t.Run(data, func(t *testing.T) {
			if _, err := Parse(path, []byte(data)); err == nil || strings.Contains(err.Error(), "p2-goal-branch") || strings.Contains(err.Error(), "task-to-main") {
				t.Fatalf("Parse(%s) needs a current-rule error, got %v", data, err)
			}
		})
	}
}

func checkRemovedProjectKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".theora", "config", "theora.json")
	writeSettingsFile(t, path, `{"project":{"branch":"main","landing":"pr"}}`)
	if cfg, err := Load(path); err != nil || cfg.Project.Branch != "main" || !reflect.DeepEqual(cfg.Ignored, IgnoredKeys{Project: []string{"project.landing"}}) {
		t.Fatalf("removed project key: project=%+v ignored=%#v err=%v", cfg.Project, cfg.Ignored, err)
	}
}

func checkParseGate(t *testing.T) {
	checkParseGateDefinition(t)
}

func checkSaveLimitsKeepsOtherKeys(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "theora.json")
	original := []byte(`{
 "roles": { "implementer": {"provider":"codex","model":"custom","effort":"high"} },
 "limits": { "max_parallel_tasks":2, "compaction_percent": 50, "no_progress_window": 5, "human_wait": "11m" },
 "tools": { "run_idle_timeout": "19m" },
 "models": { "shown": ["codex:custom"] }
}`)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(filepath.Dir(path), "old.json")
	if err := os.Link(path, old); err != nil {
		t.Fatal(err)
	}
	if err := SaveLimits(path, 16, 95, "1h30m", "35m", GoalLimitsUpdate{}, nil); err != nil {
		t.Fatal(err)
	}
	data := readSettingsFile(t, path)
	checkLimitsRaw(t, original, data)

	prior, err := os.ReadFile(old)
	if err != nil || string(prior) != string(original) {
		t.Fatalf("non-atomic replacement: %s %v", prior, err)
	}
	cfg, err := Parse(path, readSettingsFile(t, path))
	if err != nil || [2]int{cfg.Limits.MaxParallelTasks, cfg.Limits.CompactionPercent} != [2]int{16, 95} || [2]Duration{cfg.Tools.RunIdleTimeout, cfg.Limits.HumanWait} != [2]Duration{Duration(90 * time.Minute), Duration(35 * time.Minute)} {
		t.Fatal(cfg, err)
	}
	if err := SaveLimits(path, 1, 50, "1ns", "1ns", GoalLimitsUpdate{}, nil); err != nil {
		t.Fatal(err)
	}
	cfg, err = Parse(path, readSettingsFile(t, path))
	if err != nil || [2]int{cfg.Limits.MaxParallelTasks, cfg.Limits.CompactionPercent} != [2]int{1, 50} || [2]Duration{cfg.Tools.RunIdleTimeout, cfg.Limits.HumanWait} != [2]Duration{Duration(time.Nanosecond), Duration(time.Nanosecond)} {
		t.Fatal(cfg, err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 2 {
		t.Fatal("temporary file left behind", entries, err)
	}
}

func checkLimitsRaw(t *testing.T, original, data []byte) {
	var before, after map[string]json.RawMessage
	if err := json.Unmarshal(original, &before); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &after); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"roles", "models"} {
		if string(before[key]) != string(after[key]) {
			t.Fatalf("%s raw content changed: %s", key, after[key])
		}
	}
	tools := rawFields(t, after["tools"])
	if len(tools) != 1 || string(tools["run_idle_timeout"]) != `"1h30m"` {
		t.Fatalf("idle duration not saved: %s", after["tools"])
	}
	var a, b map[string]json.RawMessage
	if err := json.Unmarshal(before["limits"], &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(after["limits"], &b); err != nil {
		t.Fatal(err)
	}
	if len(before) != len(after) || len(a) != len(b) || [3]string{string(b["max_parallel_tasks"]), string(b["compaction_percent"]), string(b["human_wait"])} != [3]string{"16", "95", `"35m"`} {
		t.Fatal(after)
	}
	for _, key := range []string{"no_progress_window"} {
		if string(a[key]) != string(b[key]) {
			t.Fatalf("limits.%s changed", key)
		}
	}
}

func rawFields(t *testing.T, data []byte) map[string]json.RawMessage {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	return fields
}

func TestRemovedCacheSettingsIgnored(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	cfg, err := Parse(path, []byte(`{"cache":{"chat_minutes":20}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg.Ignored.Home, []string{"cache"}) {
		t.Fatalf("removed cache settings not reported: %+v", cfg.Ignored)
	}
}

func settingsFixture(t *testing.T) (string, []byte) {
	path := filepath.Join(t.TempDir(), "theora.json")
	data := []byte(`{
 "roles": { "implementer": {"provider":"codex","model":"custom","effort":"high"} },
 "limits": { "max_parallel_tasks":2, "no_progress_window": 7 },
 "tools": { "run_idle_timeout": "19m" },
 "models": { "shown": ["codex:custom"] }
}`)
	writeSettingsFile(t, path, string(data))
	return path, data
}
