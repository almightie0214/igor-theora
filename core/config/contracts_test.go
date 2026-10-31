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
		{"RunIdleTimeout", checkConfigRunIdleTimeout},
		{"HumanWait", checkConfigHumanWait},
		{"RemovedProjectKey", checkRemovedProjectKey},
		{"RemovedRoleKey", checkRemovedRoleKey},
		{"ParseGate", checkParseGate},
		{"UnknownKeys", checkConfigUnknownKeys},
		{"JudgeSettings", checkJudgeConfig},
		{"JudgeMonthlyCap", checkJudgeMonthlyCap},
		{"SaveJudge", checkJudgeSave},
		{"SaveJudgeChanged", checkJudgeSaveChanged},
		{"SaveJudgeKeyCase", checkJudgeKeyCase},
		{"SaveJudgeRejected", checkJudgeSaveRejected},
		{"SaveJudgeCap", checkJudgeCapSave},
		{"SaveJudgeCapRejected", checkJudgeCapRejected},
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

func checkJudgeConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	for _, provider := range append([]string{"typesafe"}, Providers...) {
		data, err := json.Marshal(map[string]any{"judge": Judge{Provider: provider, Model: "chosen"}})
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := Parse(path, data)
		if err != nil || cfg.Judge == nil || cfg.Judge.Provider != provider || cfg.Judge.Model != "chosen" || len(cfg.Unknown) != 0 {
			t.Fatalf("provider %s: judge=%+v err=%v", provider, cfg.Judge, err)
		}
	}
	for _, data := range []string{
		`{"judge":{"provider":"unknown","model":"chosen"}}`,
		`{"judge":{"provider":"codex","model":" "}}`,
		`{"judge":{"provider":"codex"}}`,
		`{"judge":{"provider":"codex","model":"chosen","url":"http://localhost"}}`,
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
			{Provider: "typesafe", Model: "jev-preview"},
		} {
			before := rawFields(t, assistantData(t, path))
			var err error
			var changed bool
			revision, changed, err = SaveJudge(path, next, revision)
			if err != nil || !changed {
				t.Fatalf("save changed=%v err=%v", changed, err)
			}
			data := assistantData(t, path)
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
	if err != writeErr || changed || revision != "" || len(attempted) == 0 || string(assistantData(t, path)) != original {
		t.Fatalf("write revision=%q changed=%v error=%v", revision, changed, err)
	}
	original = `{"judge":{"provider":"typesafe","model":"jev-preview","usd_per_million_input":-1}}`
	writeSettingsFile(t, path, original)
	if _, changed, err := SaveJudge(path, valid, rolesRevision([]byte(original))); err == nil || changed || string(assistantData(t, path)) != original {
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
		{"folded duplicates and unknown", `{"judge":{"provider":"typesafe","Provider":"codex","model":"old","MODEL":"luna","url":"http://localhost:7","URL":"","usd_per_million_input":0.25,"extra":{"x":null}}}`, Judge{Provider: "codex", Model: "luna"}, false},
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
		data := assistantData(t, path)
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
	path := configHome(t)
	writeSettingsFile(t, path, `{}`)
	data := `{"roles":{"reviewer":{"provider":"codex","model":"new-model","effort":"high"}}}`
	writeSettingsFile(t, path, data)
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
		{"RemovedRoleWrites", checkRemovedRoleWrites},
		{"SaveRoleConcurrent", checkSaveRoleConcurrent},
		{"SaveRoleConflict", checkSaveRoleConflict},
		{"OptionalRoleWrites", func(t *testing.T) {
			for _, name := range []string{"curator", "retro", "checker", "librarian"} {
				t.Run(name, func(t *testing.T) { checkOptionalRoleSave(t, name) })
			}
		}},
		{"SaveRoleInvalidLeavesFile", checkSaveRoleInvalidLeavesFile},
		{"SaveRoleValidatesPublishedVersion", checkSaveRoleValidatesPublishedVersion},
		{"SaveLimitsKeepsOtherKeys", checkSaveLimitsKeepsOtherKeys},
		{"SaveFixRounds", checkSaveFixRounds},
		{"PartialSaveRevision", checkPartialSaveRevision},
		{"SaveLimitsInvalidLeavesFile", func(t *testing.T) {
			path, unchanged := assistantFile(t)
			for _, limits := range [][2]int{{0, 80}, {17, 80}, {3, 49}, {3, 96}} {
				if err := SaveLimits(path, limits[0], limits[1], "30m", "20m", nil, nil); err == nil {
					t.Fatalf("accepted invalid limits %v", limits)
				}
				if got := assistantData(t, path); string(got) != string(unchanged) {
					t.Fatalf("invalid limits %v changed file: %s", limits, got)
				}
			}
			for _, idle := range []string{"", "0", "0s", "-1s", "invalid", "999999999999999999999h"} {
				if err := SaveLimits(path, 3, 80, idle, "20m", nil, nil); err == nil {
					t.Fatalf("accepted invalid idle duration %q", idle)
				}
				if got := assistantData(t, path); string(got) != string(unchanged) {
					t.Fatalf("invalid idle duration %q changed file: %s", idle, got)
				}
				if err := SaveLimits(path, 3, 80, "30m", idle, nil, nil); err == nil {
					t.Fatalf("accepted invalid human wait duration %q", idle)
				}
				if got := assistantData(t, path); string(got) != string(unchanged) {
					t.Fatalf("invalid human wait duration %q changed file: %s", idle, got)
				}
			}
		}},
		{"SaveLimitsDropsUnknownKeys", checkSaveLimitsDropsUnknownKeys},
		{"SaveChatMinutesKeepsOtherKeys", checkSaveChatMinutesKeepsOtherKeys},
		{"SaveChatMinutesValues", checkSaveChatMinutesValues},
		{"SaveRetro", checkSaveRetro},
		{"ShownModelsConfig", checkShownModelsConfig},
		{"AssistantSave", checkAssistantSave},
		{"FirstSave", checkFirstConfigSave},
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
	for _, command := range []string{
		"gh status",
		"gh issue list", "gh issue view", "gh issue status",
		"gh pr list", "gh pr view", "gh pr status", "gh pr diff", "gh pr checks",
		"gh run list", "gh run view", "gh run watch",
		"gh workflow list", "gh workflow view",
		"gh search issues", "gh search prs", "gh search repos", "gh search code", "gh search commits",
		"gh repo view", "gh repo list", "gh release list", "gh release view",
		"gh label list", "gh extension list", "gh secret list", "gh variable list",
		"gh issue create", "gh issue comment", "gh issue edit", "gh issue close", "gh issue reopen",
		"gh pr create", "gh pr comment", "gh pr edit", "gh pr close", "gh pr reopen",
		"gh pr review", "gh pr ready", "gh run rerun", "gh run cancel", "gh workflow run",
	} {
		for _, outside := range []bool{false, true} {
			want.Rules = append(want.Rules, AssistantRule{Kind: "run", Target: strings.Fields(command), Outside: outside, Action: "allow"})
		}
	}
	if got := DefaultAssistant(); !reflect.DeepEqual(got, want) {
		t.Fatalf("assistant defaults = %#v; want %#v", got, want)
	}
	data := assistantData(t, filepath.Join("..", "..", "docs", "core", "design", "11-config.md"))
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
	for _, tc := range []struct {
		a    *Assistant
		want string
	}{
		{&Assistant{Name: "  코리스  "}, "코리스"},
		{&Assistant{Name: " \u2003 "}, "Theora"},
		{&Assistant{}, "Theora"},
		{nil, "Theora"},
	} {
		if got := AssistantDisplayName(tc.a); got != tc.want {
			t.Fatalf("display name for %+v = %q; want %q", tc.a, got, tc.want)
		}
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
 "roles": { "implementer": {"provider":"codex","model":"custom","effort":"high"} },
 "limits": { "max_parallel_tasks":2, "no_progress_window": 7 },
 "tools": { "run_idle_timeout": "19m" },
 "models": { "shown": ["codex:custom"] }
}`)
	writeSettingsFile(t, path, string(data))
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
	if err := SaveAssistantSettings(path, "", "sandbox", []string{folder}, 0.8, after, nil); err != nil {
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
	}, nil); err != nil {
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
	defaults := len(DefaultAssistant().Rules)
	for i := 0; i < 2; i++ {
		if err := AddAssistantRule(path, rule, nil); err != nil {
			t.Fatal(err)
		}
		checkAssistantFields(t, original, assistantData(t, path))
	}
	if a := loadAssistant(t, path); len(a.Rules) != defaults+1 || !reflect.DeepEqual(a.Rules[defaults], rule) {
		t.Fatalf("duplicate rule or wrong target: %#v", a)
	}
	if err := SaveAssistantSettings(path, "  나래  ", "unrestricted", nil, 1, nil, nil); err != nil {
		t.Fatal(err)
	}
	if a := loadAssistant(t, path); len(a.Rules) != defaults+1 || a.Name != "나래" || a.Mode != "unrestricted" || a.DetectThreshold != 1 || len(a.Folders) != 0 || strings.Contains(string(assistantData(t, path)), "  나래  ") {
		t.Fatalf("settings lost rules or were not updated: %#v", a)
	}
	checkAssistantFields(t, original, assistantData(t, path))
	if err := DeleteAssistantRule(path, rule, nil); err != nil {
		t.Fatal(err)
	}
	checkAssistantFields(t, original, assistantData(t, path))
	if a := loadAssistant(t, path); !reflect.DeepEqual(a.Rules, DefaultAssistant().Rules) {
		t.Fatal("wrong rule deleted", a)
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
		if err := Save(path, cfg); err != nil {
			t.Fatal(err)
		}
		got, err := Load(path)
		if err != nil || got.Project.HarnessContract != value || got.Project.RoleContracts != roles {
			t.Fatalf("load=%+v err=%v", got.Project, err)
		}
	}
	cfg, err := Parse(path, []byte(`{}`))
	if err != nil || cfg.Project.HarnessContract != filepath.Join(BuildSourceRoot, "AGENTS.md") || cfg.Project.RoleContracts != filepath.Join(BuildSourceRoot, "roles") {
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
		roles, err := filepath.Abs(filepath.Join("..", "..", "roles"))
		if err != nil {
			t.Fatal(err)
		}
		want := Default(root, roles)
		if err != nil || !reflect.DeepEqual(got, want) || got.Limits.CompactionPercent != 50 || got.Limits.HumanWait != Duration(20*time.Minute) {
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
		`{"limits":{"max_parallel_tasks":0}}`, `{"limits":{"no_progress_window":-1}}`,
		`{"limits":{"max_fix_rounds":0}}`,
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
	cfg, err := Load(path)
	if err != nil || cfg.Project.Branch != "main" || !reflect.DeepEqual(cfg.Unknown, []string{"project.landing"}) {
		t.Fatalf("removed project key: project=%+v unknown=%v err=%v", cfg.Project, cfg.Unknown, err)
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
 "roles": { "implementer": {"provider":"codex","model":"custom","effort":"high"} },
 "limits": { "max_parallel_tasks":2, "compaction_percent": 50, "max_fix_rounds": 7, "no_progress_window": 5, "human_wait": "11m" },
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
	if err := SaveLimits(path, 16, 95, "1h30m", "35m", nil, nil); err != nil {
		t.Fatal(err)
	}
	data := assistantData(t, path)
	checkLimitsRaw(t, original, data)

	prior, err := os.ReadFile(old)
	if err != nil || string(prior) != string(original) {
		t.Fatalf("non-atomic replacement: %s %v", prior, err)
	}
	cfg, err := Parse(path, assistantData(t, path))
	if err != nil || [2]int{cfg.Limits.MaxParallelTasks, cfg.Limits.CompactionPercent} != [2]int{16, 95} || [2]Duration{cfg.Tools.RunIdleTimeout, cfg.Limits.HumanWait} != [2]Duration{Duration(90 * time.Minute), Duration(35 * time.Minute)} {
		t.Fatal(cfg, err)
	}
	if err := SaveLimits(path, 1, 50, "1ns", "1ns", nil, nil); err != nil {
		t.Fatal(err)
	}
	cfg, err = Parse(path, assistantData(t, path))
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
	for _, key := range []string{"max_fix_rounds", "no_progress_window"} {
		if string(a[key]) != string(b[key]) {
			t.Fatalf("limits.%s changed", key)
		}
	}
}

func checkSaveChatMinutesKeepsOtherKeys(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "theora.json")
	original := []byte(`{
 "roles": { "implementer": {"provider":"codex","model":"custom","effort":"high"} },
 "limits": { "max_parallel_tasks":2 },
 "tools": { "run_idle_timeout": "19m" },
 "cache": { "chat_minutes":20, "keep_alive":{"claude":false} }
}`)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(filepath.Dir(path), "old.json")
	if err := os.Link(path, old); err != nil {
		t.Fatal(err)
	}
	if err := SaveChatMinutes(path, 12, nil); err != nil {
		t.Fatal(err)
	}
	data := assistantData(t, path)
	before, after := rawFields(t, original), rawFields(t, data)
	for _, key := range []string{"roles", "limits", "tools"} {
		if string(before[key]) != string(after[key]) {
			t.Fatalf("%s raw content changed: %s", key, data)
		}
	}
	cfg, err := Parse(path, assistantData(t, path))
	if err != nil || cfg.Cache.ChatMinutes != 12 || len(cfg.Unknown) != 0 {
		t.Fatal(cfg.Cache, err)
	}
	prior, err := os.ReadFile(old)
	if err != nil || string(prior) != string(original) {
		t.Fatalf("non-atomic replacement: %s %v", prior, err)
	}
	cache := rawFields(t, after["cache"])
	if len(cache) != 1 || string(cache["chat_minutes"]) != "12" {
		t.Fatalf("cache save did not drop unknown keys: %s", after["cache"])
	}
}

func rawFields(t *testing.T, data []byte) map[string]json.RawMessage {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	return fields
}

func checkSaveChatMinutesValues(t *testing.T) {
	t.Parallel()
	original := []byte(`{"roles":{"implementer":{"provider":"codex","model":"custom","effort":"high"}}}`)
	for _, minutes := range []int{1, 60, 0, 61} {
		path := filepath.Join(t.TempDir(), "theora.json")
		if err := os.WriteFile(path, original, 0600); err != nil {
			t.Fatal(err)
		}
		err := SaveChatMinutes(path, minutes, nil)
		if minutes == 1 || minutes == 60 {
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := Parse(path, assistantData(t, path))
			if err != nil || cfg.Cache.ChatMinutes != minutes {
				t.Fatal(cfg.Cache, err)
			}
			continue
		}
		if err == nil {
			t.Fatalf("accepted chat_minutes %d", minutes)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != string(original) {
			t.Fatalf("rejected %d changed the file: %s %v", minutes, data, err)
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
	shared := configHome(t)
	path := filepath.Join(t.TempDir(), ".theora", "config", "theora.json")
	writeSettingsFile(t, path, `{}`)
	for _, tc := range []struct {
		data    string
		minutes int
		unknown []string
	}{
		{`{}`, 10, nil},
		{`{"cache":{}}`, 10, nil},
		{`{"cache":{"claude_ttl":null}}`, 10, []string{"cache.claude_ttl"}},
		{`{"cache":{"chat_minutes":20,"keep_alive":{"claude":false,"codex":true}}}`, 20, []string{"cache.keep_alive"}},
	} {
		writeSettingsFile(t, shared, tc.data)
		cfg, err := Load(path)
		if err != nil || cfg.Cache.ChatMinutes != tc.minutes || !reflect.DeepEqual(cfg.Unknown, tc.unknown) {
			t.Fatalf("%s: cache=%+v unknown=%v err=%v", tc.data, cfg.Cache, cfg.Unknown, err)
		}
	}
}
