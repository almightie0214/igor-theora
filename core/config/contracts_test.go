package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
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
		{"ProjectLanding", checkProjectLanding},
		{"ParseGate", checkParseGate},
		{"UnknownKeys", checkConfigUnknownKeys},
		{"CacheDefault", checkConfigCacheDefault},
		{"CacheChatMinutes", checkConfigCacheChatMinutes},
		{"SharedSettings", checkConfigSharedSettings},
		{"SharedSettingsKeyCase", checkConfigSharedSettingsKeyCase},
		{"SharedSettingsDuplicates", checkConfigSharedSettingsDuplicates},
		{"SharedSettingsAbsent", checkConfigSharedSettingsAbsent},
		{"SharedSettingsErrors", checkConfigSharedSettingsErrors},
	} {
		t.Run(tc.name, tc.run)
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
	path := configHome(t)
	writeSettingsFile(t, path, `{}`)
	data := `{"roles":{"reviewer":{"model":"new-model"}}}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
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
		{"SaveRoleKeepsOtherKeys", checkSaveRoleKeepsOtherKeys},
		{"SaveRoleConcurrent", checkSaveRoleConcurrent},
		{"SaveRoleConflict", checkSaveRoleConflict},
		{"SaveRoleInvalidLeavesFile", checkSaveRoleInvalidLeavesFile},
		{"SaveRoleValidatesPublishedVersion", checkSaveRoleValidatesPublishedVersion},
		{"SaveLimitsKeepsOtherKeys", checkSaveLimitsKeepsOtherKeys},
		{"SaveLimitsInvalidLeavesFile", func(t *testing.T) {
			path, unchanged := assistantFile(t)
			for _, limits := range [][2]int{{0, 80}, {17, 80}, {3, 49}, {3, 96}} {
				if err := SaveLimits(path, limits[0], limits[1]); err == nil {
					t.Fatalf("accepted invalid limits %v", limits)
				}
				if got := assistantData(t, path); string(got) != string(unchanged) {
					t.Fatalf("invalid limits %v changed file: %s", limits, got)
				}
			}
		}},
		{"SaveLimitsDropsUnknownKeys", checkSaveLimitsDropsUnknownKeys},
		{"SaveKeepAliveKeepsOtherKeys", checkSaveKeepAliveKeepsOtherKeys},
		{"SaveKeepAliveRejectsInvalid", checkSaveKeepAliveRejectsInvalid},
		{"SaveRetro", checkSaveRetro},
		{"ShownModelsConfig", checkShownModelsConfig},
		{"AssistantSave", checkAssistantSave},
		{"FirstSave", checkFirstConfigSave},
		{"ProjectLanding", checkProjectLandingWrites},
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
		{"ConfigDefaultPathsRequireCheckout", checkConfigDefaultPathsRequireCheckout},
		{"ConfigSharedPathsDefault", checkConfigSharedPathsDefault},
		{"ConfigSharedPathsRejectsInvalid", checkConfigSharedPathsRejectsInvalid},
		{"LoadMCP", checkLoadMCP},
		{"AssistantConfig", checkAssistantConfig},
		{"AssistantDefaults", checkAssistantDefaults},
	} {
		t.Run(tc.name, tc.run)
	}
}

func checkAssistantDefaults(t *testing.T) {
	want := &Assistant{Mode: "sandbox", Folders: []string{}, DetectThreshold: 0.65,
		Rules: []AssistantRule{
			{Kind: "run", Target: []string{"theora", "status"}, Outside: true, Action: "allow"},
			{Kind: "run", Target: []string{"theora", "usage"}, Outside: true, Action: "allow"},
			{Kind: "run", Target: []string{"theora", "task"}, Outside: true, Action: "ask"},
			{Kind: "run", Target: []string{"theora", "task"}, Outside: false, Action: "ask"},
		}}
	if got := DefaultAssistant(); !reflect.DeepEqual(got, want) {
		t.Fatalf("assistant defaults = %#v; want %#v", got, want)
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "core", "design", "11-config.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, section, found := strings.Cut(string(data), "### 11.5 ")
	if !found {
		t.Fatal("missing assistant settings section")
	}
	_, block, found := strings.Cut(section, "```json\n")
	if !found {
		t.Fatal("missing assistant defaults JSON")
	}
	block, _, found = strings.Cut(block, "```")
	if !found {
		t.Fatal("unclosed assistant defaults JSON")
	}
	cfg, err := Parse(filepath.Join(t.TempDir(), "theora.json"), []byte(block))
	if err != nil || len(cfg.Unknown) != 0 || !reflect.DeepEqual(cfg.Assistant, want) {
		t.Fatalf("documented assistant defaults = %#v; error = %v", cfg, err)
	}
}

func assistantInvalidValues() []Assistant {
	folder := filepath.Join(os.TempDir(), "AssistantFolder")
	var values []Assistant
	for _, edit := range []func(*Assistant){
		func(a *Assistant) { a.Mode = "other" },
		func(a *Assistant) { a.Folders = []string{"relative"} },
		func(a *Assistant) { a.Folders = []string{folder, folder} },
		func(a *Assistant) { a.Folders = []string{folder, strings.ToUpper(folder)} },
		func(a *Assistant) { a.Folders = []string{folder, filepath.Join(folder, "child", "..")} },
		func(a *Assistant) { a.DetectThreshold = 0 },
		func(a *Assistant) { a.DetectThreshold = -0.1 },
		func(a *Assistant) { a.DetectThreshold = 1.1 },
		func(a *Assistant) { a.Rules[0].Target = nil },
		func(a *Assistant) { a.Rules[0].Target = []string{""} },
		func(a *Assistant) { a.Rules[0].Target = []string{"cmd", "\x00"} },
		func(a *Assistant) { a.Rules[0].Kind = "write" },
		func(a *Assistant) { a.Rules[0].Action = "other" },
		func(a *Assistant) {
			a.Rules[0] = AssistantRule{Kind: "send", Target: []string{"mail"}, Outside: true, Action: "allow"}
		},
		func(a *Assistant) {
			a.Rules[0] = AssistantRule{Kind: "send", Target: []string{"mail", "send"}, Action: "ask"}
		},
		func(a *Assistant) { a.Rules[0] = AssistantRule{Kind: "send", Target: []string{""}, Action: "deny"} },
	} {
		a := DefaultAssistant()
		edit(a)
		values = append(values, *a)
	}
	return values
}

func checkAssistantConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	cfg, err := Parse(path, []byte(`{}`))
	if err != nil || cfg.Assistant != nil || Default("", "").Assistant != nil {
		t.Fatalf("absent assistant: %#v, %v", cfg.Assistant, err)
	}
	for i, a := range assistantInvalidValues() {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			data, err := json.Marshal(map[string]any{"assistant": a})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Parse(path, data); err == nil {
				t.Fatalf("accepted invalid assistant: %s", data)
			}
		})
	}
	for _, raw := range []string{`null`, `{}`, `{"mode":"sandbox","detect_threshold":0.8,"name":"   "}`, `{"mode":"sandbox","detect_threshold":0.8,"name":"` + strings.Repeat("별", 21) + `"}`, `{"mode":"sandbox","detect_threshold":0.8,"name":"\t나\u0000래\u0085\n"}`} {
		if _, err := Parse(path, []byte(`{"assistant":`+raw+`}`)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	for _, mode := range []string{"sandbox", "unrestricted"} {
		for _, threshold := range []float64{0.01, 0.8, 1} {
			a := DefaultAssistant()
			a.Name, a.Mode, a.DetectThreshold = strings.Repeat("별", 20), mode, threshold
			a.Folders = []string{filepath.Join(t.TempDir(), "folder")}
			a.Rules = append(a.Rules, AssistantRule{Kind: "send", Target: []string{"mail_send"}, Action: "deny"})
			data, err := json.Marshal(map[string]any{"assistant": a})
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := Parse(path, data)
			if err != nil || !reflect.DeepEqual(cfg.Assistant, a) {
				t.Fatalf("valid assistant: %#v, %v", cfg.Assistant, err)
			}
		}
	}
}

func assistantFile(t *testing.T) (string, []byte) {
	path := filepath.Join(t.TempDir(), "theora.json")
	data := []byte(`{
 "roles": { "implementer": {"model":"custom"} },
 "limits": { "max_parallel_tasks":2, "max_attempts": 7 },
 "tools": { "run_allow": [["go", "test"]] },
 "models": { "shown": ["codex:custom"] }
}`)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path, data
}

func assistantData(t *testing.T, path string) []byte {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func loadAssistant(t *testing.T, path string) *Assistant {
	cfg, err := Parse(path, assistantData(t, path))
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Assistant
}

func checkAssistantFields(t *testing.T, original, data []byte) {
	var before, after map[string]json.RawMessage
	if err := json.Unmarshal(original, &before); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &after); err != nil {
		t.Fatal(err)
	}
	delete(before, "assistant")
	delete(after, "assistant")
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("other raw fields changed: %s", data)
	}
}

func checkAssistantSave(t *testing.T) {
	path, original := assistantFile(t)
	folder := filepath.Join(t.TempDir(), "writable")
	calls := 0
	after := func(old, next *Assistant) error {
		calls++
		if old != nil || !reflect.DeepEqual(next.Rules, DefaultAssistant().Rules) || next.Mode != "sandbox" || next.DetectThreshold != 0.8 || !reflect.DeepEqual(next.Folders, []string{folder}) {
			return fmt.Errorf("unexpected initial save callback: %#v -> %#v", old, next)
		}
		if !reflect.DeepEqual(loadAssistant(t, path), next) {
			return fmt.Errorf("callback preceded publication")
		}
		return nil
	}
	if err := SaveAssistantSettings(path, "", "sandbox", []string{folder}, 0.8, after); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || strings.Contains(string(assistantData(t, path)), `"name"`) {
		t.Fatalf("callback calls = %d", calls)
	}
	checkAssistantFields(t, original, assistantData(t, path))
	testAssistantSavedRules(t, path, original)
	if err := SaveAssistantSettings(path, "", "sandbox", nil, 0.65, func(old, next *Assistant) error {
		calls++
		if old == nil || old.Mode != "unrestricted" || next == nil || next.Mode != "sandbox" {
			return fmt.Errorf("unexpected defaults save callback: %#v -> %#v", old, next)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	data := assistantData(t, path)
	checkAssistantFields(t, original, data)
	if calls != 2 || loadAssistant(t, path) == nil || !strings.Contains(string(data), `"assistant"`) {
		t.Fatalf("save lost key or callback count: %s, %d", data, calls)
	}
}

func testAssistantSavedRules(t *testing.T, path string, original []byte) {
	rule := AssistantRule{Kind: "send", Target: []string{"mail_send"}, Action: "allow"}
	for i := 0; i < 2; i++ {
		if err := AddAssistantRule(path, rule); err != nil {
			t.Fatal(err)
		}
		checkAssistantFields(t, original, assistantData(t, path))
	}
	if a := loadAssistant(t, path); len(a.Rules) != 5 || !reflect.DeepEqual(a.Rules[4], rule) {
		t.Fatalf("duplicate rule or wrong target: %#v", a)
	}
	if err := SaveAssistantSettings(path, "  나래  ", "unrestricted", nil, 1, nil); err != nil {
		t.Fatal(err)
	}
	if a := loadAssistant(t, path); len(a.Rules) != 5 || a.Name != "나래" || a.Mode != "unrestricted" || a.DetectThreshold != 1 || len(a.Folders) != 0 || strings.Contains(string(assistantData(t, path)), "  나래  ") {
		t.Fatalf("settings lost rules or were not updated: %#v", a)
	}
	checkAssistantFields(t, original, assistantData(t, path))
	if err := DeleteAssistantRule(path, rule); err != nil {
		t.Fatal(err)
	}
	checkAssistantFields(t, original, assistantData(t, path))
	if a := loadAssistant(t, path); !reflect.DeepEqual(a.Rules, DefaultAssistant().Rules) {
		t.Fatal("wrong rule deleted", a)
	}
}

func checkConfigHarnessContractValues(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".theora", "config", "theora.json")
	for _, value := range []string{DefaultHarness(), "", filepath.Join(t.TempDir(), "custom.md")} {
		data, err := json.Marshal(map[string]any{"project": map[string]string{"harness_contract": value}})
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := Parse(path, data)
		if err != nil || cfg.Project.HarnessContract != value {
			t.Fatalf("parse=%+v err=%v", cfg.Project, err)
		}
		if err := Save(path, cfg); err != nil {
			t.Fatal(err)
		}
		got, err := Load(path)
		if err != nil || got.Project.HarnessContract != value {
			t.Fatalf("load=%+v err=%v", got.Project, err)
		}
	}
	cfg, err := Parse(path, []byte(`{}`))
	if err != nil || cfg.Project.HarnessContract != DefaultHarness() {
		t.Fatalf("omitted harness=%+v err=%v", cfg.Project, err)
	}
}

func checkConfigDefaultPathsRequireCheckout(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "core", "config", "config.go")
	if err := os.MkdirAll(filepath.Dir(source), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("package config\n"), 0600); err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(t.TempDir(), "project")
	for _, tc := range []struct{ name, source, root, roles, harness string }{
		{"existing checkout", source, root, filepath.Join(root, "roles"), filepath.Join(root, "AGENTS.md")},
		{"removed build worktree", filepath.Join(t.TempDir(), "build", "core", "config", "config.go"), "", filepath.Join(project, "roles"), ""},
		{"relative source", filepath.Join("core", "config", "config.go"), "", filepath.Join(project, "roles"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := checkoutOf(tc.source); got != tc.root {
				t.Fatalf("checkoutOf(%s) = %q; want %q", tc.source, got, tc.root)
			}
			if got := rolesFromSource(project, tc.root); got != tc.roles {
				t.Fatalf("rolesFromSource(%q) = %q; want %q", tc.root, got, tc.roles)
			}
			if got := harnessFromSource(tc.root); got != tc.harness {
				t.Fatalf("harnessFromSource(%q) = %q; want %q", tc.root, got, tc.harness)
			}
		})
	}
}

func checkConfigMissingKeysAndInvalidValues(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".theora", "config", "theora.json")
	for _, data := range []string{`{}`, `{"limits":{"max_attempts":3}}`} {
		got, err := Parse(path, []byte(data))
		if err != nil {
			t.Fatal(err)
		}
		roles, err := filepath.Abs(filepath.Join("..", "..", "roles"))
		if err != nil {
			t.Fatal(err)
		}
		want := Default(root, roles)
		if err != nil || !reflect.DeepEqual(got, want) || got.Limits.CompactionPercent != 50 {
			t.Fatalf("defaults for %s = %#v, %v", data, got, err)
		}
	}
	for _, percent := range []int{50, 95, 81} {
		data := []byte(fmt.Sprintf(`{"limits":{"compaction_percent":%d}}`, percent))
		cfg, err := Parse(path, data)
		if err != nil || cfg.Limits.CompactionPercent != percent || len(cfg.Unknown) != 0 {
			t.Fatalf("explicit percent %d: limits=%+v unknown=%v err=%v", percent, cfg.Limits, cfg.Unknown, err)
		}
	}
	invalid := []string{
		`{"roles":{"reviewer":{"provider": "openai"}}}`, `{"roles":{"implementer":{"provider": "openai"}}}`,
		`{"roles":{"reviewer":{"provider":null}}}`,
		`{"limits":{"max_parallel_tasks":0}}`, `{"limits":{"max_attempts":-1}}`,
		`{"limits":{"max_fix_rounds":0}}`, `{"limits":{"max_total_tokens":0}}`,
		`{"limits":{"no_progress_window":0}}`,
		`{"limits":{"compaction_percent":49}}`, `{"limits":{"compaction_percent":96}}`,
		`{"limits":{"compaction_percent":0}}`, `{"limits":{"compaction_percent":null}}`,
		`{"limits":{"compaction_percent":80.5}}`, `{"limits":{"compaction_percent":"80"}}`,
		`{"cache":{"keep_alive":{"codex":"true"}}}`, `{"cache":{"keep_alive":{"codex":1}}}`,
		`{"cache":{"keep_alive":{"codex":null}}}`, `{"cache":{"keep_alive":null}}`,
		`{"cache":{"keep_alive":{"unknown":true}}}`, `{"cache":{"keep_alive":[]}}`,
		`{"tools":{"run_timeout":"-1s"}}`, `{"limits":{"max_run_duration":"0s"}}`,
		`{"limits":{"provider_backoff_initial":"0s"}}`, `{"limits":{"provider_backoff_max":"0s"}}`,
		`{"limits":{"provider_backoff_initial":"31m"}}`,
		`{"project":{"role_contracts":"roles"}}`,
		`{"project":{"harness_contract":"AGENTS.md"}}`, `{"project":{"harness_contract":null}}`,
		`{"project":{"branch":""}}`,
		`{"project":{"landing":"other"}}`, `{"project":{"landing":null}}`,
		`{"project":{"landing":true}}`,
		`{"tools":{"run_allow":[[]]}}`, `{"tools":{"run_allow":[[""]]}}`,
		`{"tools":{"run_allow":[["git","\u0000"]]}}`,
		`[]`, `42`, `{"assistant":null}`, `{"judge":null}`, `{"limits":{"max_attempts":"three"}}`, `null`, `{"project":null}`, `{"limits":{"max_attempts":null}}`,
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

func checkProjectLanding(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".theora", "config", "theora.json")
	for _, tc := range []struct{ data, want string }{
		{`{}`, "push"},
		{`{"project":{"landing":""}}`, "push"},
		{`{"project":{"landing":"push"}}`, "push"},
		{`{"project":{"landing":"pr"}}`, "pr"},
	} {
		cfg, err := Parse(path, []byte(tc.data))
		if err != nil || cfg.Project.Landing != tc.want || len(cfg.Unknown) != 0 {
			t.Fatalf("Parse(%s) landing=%q unknown=%v err=%v", tc.data, cfg.Project.Landing, cfg.Unknown, err)
		}
	}
}

func checkProjectLandingWrites(t *testing.T) {
	configHome(t)
	root := t.TempDir()
	path := filepath.Join(root, ".theora", "config", "theora.json")
	project := Default(root, DefaultRoles(root)).Project
	for _, landing := range []string{"push", "pr"} {
		project.Landing = landing
		if err := SaveProject(path, project); err != nil {
			t.Fatal(err)
		}
		data := assistantData(t, path)
		var saved struct {
			Project map[string]json.RawMessage `json:"project"`
		}
		if err := json.Unmarshal(data, &saved); err != nil {
			t.Fatal(err)
		}
		if _, present := saved.Project["landing"]; present != (landing == "pr") {
			t.Fatalf("landing=%s saved=%s", landing, data)
		}
		cfg, err := Load(path)
		if err != nil || cfg.Project.Landing != landing {
			t.Fatalf("saved landing=%q parsed=%q err=%v", landing, cfg.Project.Landing, err)
		}
	}
	original := assistantData(t, path)
	project.Landing = "other"
	if err := SaveProject(path, project); err == nil {
		t.Fatal("invalid landing saved")
	}
	if string(assistantData(t, path)) != string(original) {
		t.Fatal("invalid landing changed project file")
	}
}

func checkParseGate(t *testing.T) {
	for _, tc := range []struct {
		name, data string
		want       Gate
	}{
		{"explicit timeout", `{"commands":[["go","build","./..."],["go","test","./...","-count=1"]],"timeout":"7m"}`, Gate{Commands: [][]string{{"go", "build", "./..."}, {"go", "test", "./...", "-count=1"}}, Timeout: Duration(7 * time.Minute)}},
		{"affected", `{"affected":["go","run","./cmd/affected"],"commands":[["go","test","{affected}"]]}`, Gate{Affected: []string{"go", "run", "./cmd/affected"}, Commands: [][]string{{"go", "test", "{affected}"}}, Timeout: Duration(30 * time.Minute)}},
		{"default timeout", `{"commands":[["go","test","./..."]]}`, Gate{Commands: [][]string{{"go", "test", "./..."}}, Timeout: Duration(30 * time.Minute)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseGate([]byte(tc.data))
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ParseGate = %#v, %v; want %#v", got, err, tc.want)
			}
		})
	}
	for _, tc := range []struct{ name, data string }{
		{"missing commands", `{}`},
		{"placeholder without selector", `{"commands":[["go","test","{affected}"]]}`},
		{"empty selector", `{"affected":[],"commands":[["go"]]}`},
		{"blank selector", `{"affected":[" "],"commands":[["go"]]}`},
		{"null selector", `{"affected":null,"commands":[["go"]]}`},
		{"NUL selector", `{"affected":["go","\u0000"],"commands":[["go"]]}`},
		{"empty commands", `{"commands":[]}`},
		{"empty argv", `{"commands":[[]]}`},
		{"empty second argv", `{"commands":[["go"],[]]}`},
		{"empty executable", `{"commands":[[""]]}`},
		{"blank executable", `{"commands":[[" "]]}`},
		{"unknown key", `{"commands":[["go"]],"unknown":1}`},
		{"NUL argument", `{"commands":[["go","\u0000"]]}`},
		{"null commands", `{"commands":null}`},
		{"null argv", `{"commands":[null]}`},
		{"null argument", `{"commands":[["go",null]]}`},
		{"null timeout", `{"commands":[["go"]],"timeout":null}`},
		{"invalid timeout", `{"commands":[["go"]],"timeout":"never"}`},
		{"numeric timeout", `{"commands":[["go"]],"timeout":30}`},
		{"zero timeout", `{"commands":[["go"]],"timeout":"0s"}`},
		{"negative timeout", `{"commands":[["go"]],"timeout":"-1s"}`},
		{"null object", `null`},
		{"array", `[]`},
		{"malformed JSON", `{"commands":`},
		{"trailing JSON", `{"commands":[["go"]]} {}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := ParseGate([]byte(tc.data)); err == nil {
				t.Fatalf("ParseGate(%s) succeeded: %#v", tc.data, got)
			}
		})
	}
}

func checkSaveLimitsKeepsOtherKeys(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "theora.json")
	original := []byte(`{
 "roles": { "implementer": {"model":"custom"} },
 "limits": { "max_parallel_tasks":2, "compaction_percent": 50, "max_attempts": 7, "max_run_duration": "37s" },
 "tools": { "run_allow": [["go", "test"]] },
 "models": { "shown": ["codex:custom"] }
}`)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(filepath.Dir(path), "old.json")
	if err := os.Link(path, old); err != nil {
		t.Fatal(err)
	}
	if err := SaveLimits(path, 16, 95); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	checkLimitsRaw(t, original, data)

	prior, err := os.ReadFile(old)
	if err != nil || string(prior) != string(original) {
		t.Fatalf("non-atomic replacement: %s %v", prior, err)
	}
	cfg, err := Parse(path, assistantData(t, path))
	if err != nil || [2]int{cfg.Limits.MaxParallelTasks, cfg.Limits.CompactionPercent} != [2]int{16, 95} {
		t.Fatal(cfg, err)
	}
	if err := SaveLimits(path, 1, 50); err != nil {
		t.Fatal(err)
	}
	cfg, err = Parse(path, assistantData(t, path))
	if err != nil || [2]int{cfg.Limits.MaxParallelTasks, cfg.Limits.CompactionPercent} != [2]int{1, 50} {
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
	for _, key := range []string{"roles", "tools", "models"} {
		if string(before[key]) != string(after[key]) {
			t.Fatalf("%s raw content changed: %s", key, after[key])
		}
	}
	var a, b map[string]json.RawMessage
	if err := json.Unmarshal(before["limits"], &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(after["limits"], &b); err != nil {
		t.Fatal(err)
	}
	if len(before) != len(after) || len(a) != len(b) || string(b["max_parallel_tasks"]) != "16" || string(b["compaction_percent"]) != "95" {
		t.Fatal(after)
	}
	for _, key := range []string{"max_attempts", "max_run_duration"} {
		if string(a[key]) != string(b[key]) {
			t.Fatalf("limits.%s changed", key)
		}
	}
}

func checkSaveKeepAliveKeepsOtherKeys(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "theora.json")
	original := []byte(`{
 "roles": { "implementer": {"model":"custom"} },
 "limits": { "max_parallel_tasks":2 },
 "tools": { "run_allow": [["go", "test"]] },
 "cache": { "chat_minutes":20 }
}`)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(filepath.Dir(path), "old.json")
	if err := os.Link(path, old); err != nil {
		t.Fatal(err)
	}
	if err := SaveKeepAlive(path, map[string]bool{"claude": false, "codex": true}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	before, after := rawFields(t, original), rawFields(t, data)
	for _, key := range []string{"roles", "limits", "tools"} {
		if string(before[key]) != string(after[key]) {
			t.Fatalf("%s raw content changed: %s", key, data)
		}
	}
	cfg, err := Parse(path, assistantData(t, path))
	if err != nil || !reflect.DeepEqual(cfg.Cache, Cache{ChatMinutes: 20, KeepAlive: map[string]bool{"claude": false, "codex": true, "xai": false, "coral": false, "hive": false}}) {
		t.Fatal(cfg.Cache, err)
	}
	prior, err := os.ReadFile(old)
	if err != nil || string(prior) != string(original) {
		t.Fatalf("non-atomic replacement: %s %v", prior, err)
	}
	if err := SaveKeepAlive(path, map[string]bool{}); err != nil {
		t.Fatal(err)
	}
	want := Default("", "").Cache
	want.ChatMinutes = 20
	if cfg, err = Parse(path, assistantData(t, path)); err != nil || !reflect.DeepEqual(cfg.Cache, want) {
		t.Fatal(cfg.Cache, err)
	}
	cache := rawFields(t, rawFields(t, assistantData(t, path))["cache"])
	if string(cache["keep_alive"]) != "{}" {
		t.Fatalf("keep_alive was not replaced: %s", cache["keep_alive"])
	}
}

func rawFields(t *testing.T, data []byte) map[string]json.RawMessage {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	return fields
}

func checkSaveKeepAliveRejectsInvalid(t *testing.T) {
	t.Parallel()
	original := []byte(`{"roles":{"implementer":{"model":"custom"}}}`)
	for _, values := range []map[string]bool{nil, {"unknown": true}} {
		path := filepath.Join(t.TempDir(), "theora.json")
		if err := os.WriteFile(path, original, 0600); err != nil {
			t.Fatal(err)
		}
		if err := SaveKeepAlive(path, values); err == nil {
			t.Fatalf("accepted keep_alive %v", values)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != string(original) {
			t.Fatalf("rejected %v changed the file: %s %v", values, data, err)
		}
	}
}

func checkConfigCacheChatMinutes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	for _, tc := range []struct {
		value string
		want  int
	}{
		{"1", 1}, {"20", 20}, {"60", 60},
		{"0", 0}, {"61", 0}, {"1.5", 0}, {`"20"`, 0}, {"null", 0},
	} {
		t.Run(tc.value, func(t *testing.T) {
			cfg, err := Parse(path, []byte(`{"cache":{"chat_minutes":`+tc.value+`}}`))
			if tc.want == 0 {
				if err == nil {
					t.Fatalf("accepted chat_minutes=%s", tc.value)
				}
				return
			}
			if err != nil || cfg.Cache.ChatMinutes != tc.want || len(cfg.Unknown) != 0 {
				t.Fatalf("chat_minutes=%s: cache=%+v unknown=%v error=%v", tc.value, cfg.Cache, cfg.Unknown, err)
			}
		})
	}
}

func checkConfigCacheDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	for _, data := range []string{`{}`, `{"cache":{}}`, `{"cache":{"keep_alive":{}}}`, `{"cache":{"claude_ttl":null}}`} {
		cfg, err := Parse(path, []byte(data))
		if err != nil || len(cfg.Cache.KeepAlive) != len(Providers) || cfg.Cache.ChatMinutes != 10 {
			t.Fatalf("%s: cache=%+v err=%v", data, cfg.Cache, err)
		}
		for _, provider := range Providers {
			if cfg.Cache.Enabled(provider) != (provider == "claude") {
				t.Fatalf("%s: cache=%+v", data, cfg.Cache)
			}
		}
	}
	cfg, err := Parse(path, []byte(`{"cache":{"keep_alive":{"claude":false,"codex":true,"xai":true,"coral":true,"hive":true}}}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, provider := range Providers {
		if cfg.Cache.Enabled(provider) != (provider != "claude") {
			t.Fatalf("explicit toggles: cache=%+v", cfg.Cache)
		}
	}
	if !(Cache{}).Enabled("claude") || (Cache{}).Enabled("codex") {
		t.Fatal("zero cache did not use provider defaults")
	}
}
