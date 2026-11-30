package config

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func checkRetrievalConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	for _, tc := range []struct {
		raw  string
		want Retrieval
	}{
		{`{}`, Retrieval{Method: "decision"}},
		{`{"retrieval":{}}`, Retrieval{Method: "decision"}},
		{`{"retrieval":{"method":"decision"}}`, Retrieval{Method: "decision"}},
		{`{"retrieval":{"method":"embedding","provider":"gemini"}}`, Retrieval{Method: "embedding", Provider: "gemini", Model: "gemini-embedding-001"}},
		{`{"retrieval":{"method":"embedding","provider":"local","model":"nomic-embed-text","url":"http://127.0.0.1:11434"}}`, Retrieval{Method: "embedding", Provider: "local", Model: "nomic-embed-text", URL: "http://127.0.0.1:11434"}},
	} {
		cfg, err := Parse(path, []byte(tc.raw))
		if err != nil || cfg.Retrieval == nil || *cfg.Retrieval != tc.want {
			t.Fatalf("parse %s: retrieval=%+v error=%v", tc.raw, cfg.Retrieval, err)
		}
	}
	for _, tc := range []struct{ raw, key string }{
		{`{"method":""}`, "retrieval.method"},
		{`{"method":"other"}`, "retrieval.method"},
		{`{"method":"embedding"}`, "retrieval.provider"},
		{`{"provider":"other"}`, "retrieval.provider"},
		{`{"method":"embedding","provider":"gemini","url":"http://localhost"}`, "retrieval.url"},
		{`{"method":"embedding","provider":"gemini","model":" "}`, "retrieval.model"},
		{`{"method":"embedding","provider":"local","url":"http://localhost"}`, "retrieval.model"},
		{`{"method":"embedding","provider":"local","model":"nomic"}`, "retrieval.url"},
		{`{"method":"embedding","provider":"local","model":"nomic","url":"http://user:secret@localhost"}`, "retrieval.url"},
		{`{"method":"embedding","provider":"local","model":"nomic","url":"http://localhost/#fragment"}`, "retrieval.url"},
		{`{"method":"embedding","provider":"local","model":"nomic","url":"file:///embed"}`, "retrieval.url"},
		{`{"method":"other","typo":true}`, "retrieval.method"},
		{`null`, "null"},
	} {
		if _, err := Parse(path, []byte(`{"retrieval":`+tc.raw+`}`)); err == nil || !strings.Contains(err.Error(), tc.key) {
			t.Fatalf("invalid retrieval %s: %v", tc.raw, err)
		}
	}
	cfg, err := Parse(path, []byte(`{"retrieval":{"method":"decision","typo":true}}`))
	if err != nil || *cfg.Retrieval != (Retrieval{Method: "decision"}) || !reflect.DeepEqual(cfg.Ignored, IgnoredKeys{Home: []string{"retrieval.typo"}}) {
		t.Fatalf("unknown retrieval key: retrieval=%+v ignored=%#v error=%v", cfg.Retrieval, cfg.Ignored, err)
	}
}

func checkRetrievalSave(t *testing.T) {
	for _, initial := range []string{
		`{}`,
		`{"cache": { "chat_minutes":12 },"judge":{"provider":"typesafe","model":"jev-preview","monthly_usd_cap":4.500},"retrieval":{"METHOD":"embedding","provider":"local","MODEL":"old","url":"http://localhost:7"}}`,
	} {
		path := filepath.Join(t.TempDir(), "theora.json")
		writeSettingsFile(t, path, initial)
		revision := rolesRevision([]byte(initial))
		for _, next := range []Retrieval{
			{Method: "embedding", Provider: "gemini"},
			{Method: "embedding", Provider: "local", Model: "nomic", URL: "http://localhost:8"},
			{Method: "decision"},
			{Method: "decision"},
		} {
			prior := assistantData(t, path)
			before, err := Parse(path, prior)
			if err != nil {
				t.Fatal(err)
			}
			nextRevision, changed, err := SaveRetrieval(path, next, revision)
			if err != nil {
				t.Fatal(err)
			}
			data := assistantData(t, path)
			cfg, err := Parse(path, data)
			if next.Provider == "gemini" && next.Model == "" {
				next.Model = "gemini-embedding-001"
			}
			if err != nil || cfg.Retrieval == nil || *cfg.Retrieval != next || changed != (*before.Retrieval != next) || nextRevision != rolesRevision(data) {
				t.Fatalf("save retrieval=%+v changed=%v revision=%q error=%v", cfg.Retrieval, changed, nextRevision, err)
			}
			a, b := rawFields(t, prior), rawFields(t, data)
			delete(a, "retrieval")
			delete(b, "retrieval")
			if !reflect.DeepEqual(a, b) {
				t.Fatalf("other raw keys changed: %s", data)
			}
			revision = nextRevision
		}
		checkRetrievalSaveRejected(t, path, revision)
	}
}

func checkRetrievalSaveRejected(t *testing.T, path, revision string) {
	prior := assistantData(t, path)
	if _, changed, err := SaveRetrieval(path, Retrieval{Method: "decision"}, "stale"); err != ErrConfigChanged || changed || string(assistantData(t, path)) != string(prior) {
		t.Fatalf("stale save changed=%v error=%v", changed, err)
	}
	if _, changed, err := SaveRetrieval(path, Retrieval{Method: "embedding", Provider: "local"}, revision); err == nil || changed || string(assistantData(t, path)) != string(prior) {
		t.Fatalf("invalid save changed=%v error=%v", changed, err)
	}
}

func checkJudgeCapSave(t *testing.T) {
	for _, initial := range []string{
		`{}`,
		`{"judge":{"provider":"codex","model":"chosen","usd_per_million_input":0.12300,"MONTHLY_USD_CAP":2,"monthly_usd_cap":3},"cache":{"chat_minutes":12}}`,
	} {
		path := filepath.Join(t.TempDir(), "theora.json")
		writeSettingsFile(t, path, initial)
		before, err := Parse(path, []byte(initial))
		if err != nil {
			t.Fatal(err)
		}
		revision := rolesRevision([]byte(initial))
		for _, capUSD := range []float64{0, 0, 8.25} {
			prior := assistantData(t, path)
			priorJudge := before.Judge
			next, changed, err := SaveJudgeCap(path, capUSD, revision)
			if err != nil || changed != (priorJudge.MonthlyUSDCap != capUSD) {
				t.Fatalf("cap=%g changed=%v error=%v", capUSD, changed, err)
			}
			data := assistantData(t, path)
			cfg, err := Parse(path, data)
			if err != nil || cfg.Judge.MonthlyUSDCap != capUSD || cfg.Judge.Provider != priorJudge.Provider || cfg.Judge.Model != priorJudge.Model || cfg.Judge.URL != priorJudge.URL || next != rolesRevision(data) {
				t.Fatalf("cap reload=%+v revision=%q error=%v", cfg.Judge, next, err)
			}
			oldFields, newFields := rawFields(t, prior), rawFields(t, data)
			if raw := oldFields["judge"]; raw != nil {
				oldJudge, newJudge := rawFields(t, raw), rawFields(t, newFields["judge"])
				delete(oldJudge, "MONTHLY_USD_CAP")
				delete(oldJudge, "monthly_usd_cap")
				delete(newJudge, "monthly_usd_cap")
				if !reflect.DeepEqual(oldJudge, newJudge) {
					t.Fatalf("cap changed judge selection or price: %s", data)
				}
			}
			delete(oldFields, "judge")
			delete(newFields, "judge")
			if !reflect.DeepEqual(oldFields, newFields) {
				t.Fatalf("cap changed other settings: %s", data)
			}
			before, revision = cfg, next
		}
	}
}

func checkJudgeCapRejected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	original := `{"judge":{"provider":"typesafe","model":"local","url":"http://localhost:7","monthly_usd_cap":3.00}}`
	writeSettingsFile(t, path, original)
	for _, capUSD := range []float64{-1, math.NaN(), math.Inf(1)} {
		if _, changed, err := SaveJudgeCap(path, capUSD, rolesRevision([]byte(original))); err == nil || changed {
			t.Fatalf("accepted cap %g changed=%v error=%v", capUSD, changed, err)
		}
		if string(assistantData(t, path)) != original {
			t.Fatal("invalid cap changed file")
		}
	}
	if _, changed, err := SaveJudgeCap(path, 0, "stale"); err != ErrConfigChanged || changed || string(assistantData(t, path)) != original {
		t.Fatalf("stale cap changed=%v error=%v", changed, err)
	}
}

func checkRemovedFixRoundsKey(t *testing.T) {
	shared := configHome(t)
	own := filepath.Join(t.TempDir(), ".theora", "config", "theora.json")
	writeSettingsFile(t, own, `{"project":{"branch":"main"}}`)
	writeSettingsFile(t, shared, `{"limits":{"max_fix_rounds":5}}`)
	cfg, err := Load(own)
	if err != nil || !reflect.DeepEqual(cfg.Ignored, IgnoredKeys{Home: []string{"limits.max_fix_rounds"}}) {
		t.Fatalf("removed key: ignored=%#v err=%v", cfg.Ignored, err)
	}
	if err := SaveLimits(shared, 3, 80, "30m", "20m", nil); err != nil {
		t.Fatalf("save with removed key: %v", err)
	}
	if got := readSettingsFile(t, shared); !strings.Contains(string(got), `"max_fix_rounds":5`) {
		t.Fatalf("limits save dropped the ignored key: %s", got)
	}
}

func checkJudgeMonthlyCap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	for _, tc := range []struct {
		raw string
		cap float64
	}{
		{`{}`, 5},
		{`{"judge":{"provider":"typesafe","model":"jev-preview"}}`, 5},
		{`{"judge":{"provider":"typesafe","model":"jev-preview","monthly_usd_cap":0}}`, 0},
		{`{"judge":{"provider":"typesafe","model":"jev-preview","monthly_usd_cap":0.0001}}`, 0.0001},
		{`{"judge":{"monthly_usd_cap":0},"JUDGE":{"provider":"typesafe","model":"jev-preview"}}`, 0},
		{`{"judge":{"provider":"typesafe","model":"jev-preview","MONTHLY_USD_CAP":9}}`, 9},
	} {
		cfg, err := Parse(path, []byte(tc.raw))
		if err != nil || cfg.Judge == nil || cfg.Judge.MonthlyUSDCap != tc.cap {
			t.Fatalf("cap %s: judge=%+v error=%v", tc.raw, cfg.Judge, err)
		}
		data, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		writeSettingsFile(t, path, string(data))
		got, err := Parse(path, assistantData(t, path))
		if err != nil || !reflect.DeepEqual(got.Judge, cfg.Judge) {
			t.Fatalf("cap round trip: got=%+v want=%+v error=%v", got.Judge, cfg.Judge, err)
		}
	}
	for _, value := range []string{`-1`, `null`, `"5"`, `1e309`} {
		if _, err := Parse(path, []byte(`{"judge":{"provider":"typesafe","model":"jev-preview","monthly_usd_cap":`+value+`}}`)); err == nil {
			t.Fatalf("accepted monthly cap %s", value)
		}
	}
	var absent *Judge
	if !absent.Capped(120000000) || (&Judge{Provider: "typesafe", Model: "jev-preview"}).Capped(120000000) {
		t.Fatal("absent judge must use $5 while explicit zero is unlimited")
	}
}

func checkJudgeKeyCase(t *testing.T) {
	original := `{"judge":{"provider":"codex","Provider":"typesafe","MODEL":"laya","url":"http://localhost:7","URL":"http://localhost:8","usd_per_million_input":0.5,"usd_per_million_input":0.7,"USD_PER_MILLION_INPUT":0.8,"monthly_usd_cap":2.00,"MONTHLY_USD_CAP":3.00}}`
	for _, next := range []Judge{
		{Provider: "typesafe", Model: "jev-preview"},
		{Provider: "codex", Model: "luna"},
		{Provider: "typesafe", Model: "local", URL: "http://localhost:9"},
	} {
		t.Run(next.Model, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "theora.json")
			writeSettingsFile(t, path, original)
			checkJudgeSnapshot(t, path, []byte(original), Judge{Provider: "typesafe", Model: "laya", URL: "http://localhost:8"})
			_, _, err := SaveJudge(path, next, rolesRevision([]byte(original)))
			if err != nil {
				t.Fatal(err)
			}
			data := readSettingsFile(t, path)
			checkJudgeSnapshot(t, path, data, next)
			judge := rawFields(t, rawFields(t, data)["judge"])
			for key := range judge {
				for _, name := range []string{"provider", "model", "url"} {
					if strings.EqualFold(key, name) && key != name {
						t.Fatal("stale selection key", key)
					}
				}
			}
			if !strings.Contains(string(data), `"usd_per_million_input":0.5,"usd_per_million_input":0.7,"USD_PER_MILLION_INPUT":0.8,"monthly_usd_cap":2.00,"MONTHLY_USD_CAP":3.00`) {
				t.Fatal("judge price raw members or order changed", string(data))
			}
		})
	}
}

func checkJudgeSnapshot(t *testing.T, path string, data []byte, want Judge) {
	price := .8
	want.USDPerMillionInput, want.MonthlyUSDCap = &price, 3
	cfg, err := Parse(path, data)
	if err != nil || !reflect.DeepEqual(cfg.Judge, &want) {
		t.Fatal("judge selection or prices changed", cfg.Judge, err)
	}
}

func checkFoldedUpdates(t *testing.T) {
	for _, tc := range []struct {
		name, object, raw, owned string
		keep                     []string
		save                     func(string, Config) error
		correct                  func(Config) bool
	}{
		{"limits", "limits", `{"limits":{"no_progress_window":5,"NO_PROGRESS_WINDOW":7,"max_parallel_taſks":4}}`, "max_parallel_tasks", []string{"no_progress_window", "NO_PROGRESS_WINDOW"},
			func(path string, _ Config) error { return SaveLimits(path, 6, 80, "45m", "20m", nil) },
			func(c Config) bool {
				return c.Limits.MaxParallelTasks == 6 && c.Limits.CompactionPercent == 80 && c.Limits.NoProgressWindow == 7
			}},
		{"human wait", "limits", `{"limits":{"HUMAN_WAIT":"2h","human_wait":"3h","no_progress_window":7}}`, "human_wait", []string{"no_progress_window"},
			func(path string, _ Config) error { return SaveLimits(path, 6, 80, "45m", "25m", nil) },
			func(c Config) bool {
				return c.Limits.HumanWait == Duration(25*time.Minute) && c.Limits.NoProgressWindow == 7
			}},
		{"tools", "tools", `{"tools":{"RUN_IDLE_TIMEOUT":"2h","run_idle_timeout":"3h"}}`, "run_idle_timeout", nil,
			func(path string, _ Config) error { return SaveLimits(path, 6, 80, "45m", "20m", nil) },
			func(c Config) bool { return c.Tools.RunIdleTimeout == Duration(45*time.Minute) }},
		{"cache", "cache", `{"cache":{"chat_minuteſ":20}}`, "chat_minutes", nil,
			func(path string, _ Config) error { return SaveChatMinutes(path, 12, nil) },
			func(c Config) bool { return c.Cache.ChatMinutes == 12 }},
		{"role", "roles", `{"roles":{"implementer":{"provider":"codex","model":"first","effort":"high"},"IMPLEMENTER":{"provider":"codex","model":"second","effort":"high"},"REVIEWER":{"provider":"codex","model":"old","effort":"high"}}}`, "reviewer", []string{"implementer", "IMPLEMENTER"},
			func(path string, c Config) error {
				_, err := SaveRole(path, "reviewer", c.Roles.Reviewer.Entries(), []Role{{Provider: "codex", Model: "new", Effort: "high"}}, nil)
				return err
			},
			func(c Config) bool { return c.Roles.Implementer.Model == "second" && c.Roles.Reviewer.Model == "new" }},
		{"role off", "roles", `{"roles":{"implementer":{"provider":"codex","model":"first","effort":"high"},"checker":{"provider":"codex","model":"assist","effort":"high"},"checKer":{"provider":"codex","model":"other","effort":"high"}}}`, "checker", []string{"implementer"},
			func(path string, c Config) error {
				_, err := SaveRole(path, "checker", c.Roles.Checker.Entries(), nil, nil)
				return err
			},
			func(c Config) bool { return rolesEqual(c.Roles.Checker, Role{}) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "theora.json")
			writeSettingsFile(t, path, tc.raw)
			before, err := Parse(path, []byte(tc.raw))
			if err != nil {
				t.Fatal(err)
			}
			if err := tc.save(path, before); err != nil {
				t.Fatal(err)
			}
			data := readSettingsFile(t, path)
			after, err := Parse(path, data)
			if err != nil || !tc.correct(after) {
				t.Fatalf("selection or unrelated field changed: parallel=%d no_progress=%d cache=%d implementer=%s reviewer=%s err=%v", after.Limits.MaxParallelTasks, after.Limits.NoProgressWindow, after.Cache.ChatMinutes, after.Roles.Implementer.Model, after.Roles.Reviewer.Model, err)
			}
			prior := rawFields(t, rawFields(t, []byte(tc.raw))[tc.object])
			updated := rawFields(t, rawFields(t, data)[tc.object])
			for _, key := range tc.keep {
				if string(prior[key]) != string(updated[key]) {
					t.Fatalf("unrelated %s changed: %s", key, data)
				}
			}
			for key := range updated {
				if strings.EqualFold(key, tc.owned) && key != tc.owned {
					t.Fatal("stale setting key", key)
				}
			}
		})
	}
}

func checkPartialSaveRevision(t *testing.T) {
	rule := DefaultAssistant().Rules[0]
	for _, tc := range []struct {
		name string
		save func(string, *string) error
	}{
		{"limits", func(path string, revision *string) error {
			return SaveLimits(path, 4, 80, "45m", "25m", revision)
		}},
		{"cache", func(path string, revision *string) error { return SaveChatMinutes(path, 12, revision) }},
		{"assistant", func(path string, revision *string) error {
			return SaveAssistantSettings(path, "new", "sandbox", nil, 0.8, nil, revision)
		}},
		{"rule add", func(path string, revision *string) error { return AddAssistantRule(path, rule, revision) }},
		{"rule delete", func(path string, revision *string) error { return DeleteAssistantRule(path, rule, revision) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "theora.json")
			revision := rolesRevision([]byte("{}"))
			if err := tc.save(path, &revision); err != nil {
				t.Fatal(err)
			}
			published := assistantData(t, path)
			if revision != rolesRevision(published) {
				t.Fatal("success did not return published revision", revision, string(published))
			}
			next, _, err := SaveJudgeCap(path, 7, revision)
			if err != nil {
				t.Fatal("returned revision did not chain into another writer", err)
			}
			before := assistantData(t, path)
			stale := revision
			if err := tc.save(path, &stale); !errors.Is(err, ErrConfigChanged) || stale != revision || string(assistantData(t, path)) != string(before) {
				t.Fatal("stale save changed file or revision", err, stale)
			}
			if next != rolesRevision(before) {
				t.Fatal("intervening cap save revision differs from file")
			}
			invalid := `{"limits":{"no_progress_window":-1}}`
			writeSettingsFile(t, path, invalid)
			revision = rolesRevision([]byte(invalid))
			if err := tc.save(path, &revision); err == nil || revision != rolesRevision([]byte(invalid)) || string(assistantData(t, path)) != invalid {
				t.Fatal("failed validation changed file or revision", err, revision)
			}
		})
	}
}

func checkConfigHumanWait(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	for _, tc := range []struct {
		value string
		want  Duration
	}{
		{`"1ns"`, Duration(time.Nanosecond)},
		{`"2562047h47m16.854775807s"`, Duration(1<<63 - 1)},
		{`"0s"`, 0}, {`"-1m"`, 0}, {`"never"`, 0},
		{`20`, 0}, {`null`, 0}, {`"2562047h47m16.854775808s"`, 0},
	} {
		t.Run(tc.value, func(t *testing.T) {
			cfg, err := Parse(path, []byte(`{"limits":{"human_wait":`+tc.value+`}}`))
			if tc.want == 0 {
				if err == nil {
					t.Fatalf("accepted human_wait=%s", tc.value)
				}
				return
			}
			if err != nil || cfg.Limits.HumanWait != tc.want {
				t.Fatalf("human_wait=%s: limits=%+v err=%v", tc.value, cfg.Limits, err)
			}
		})
	}
}

func checkRemovedRoleKey(t *testing.T) {
	shared := configHome(t)
	path := filepath.Join(t.TempDir(), ".theora", "config", "theora.json")
	writeSettingsFile(t, path, `{"project":{"branch":"main"}}`)
	roles := `"implementer":` + listJSON + `,"reviewer":{"provider":"codex","model":"chosen","effort":"high","service_tier":"priority"},"checker":{"provider":"codex","model":"chosen","effort":"low"}`
	for _, entry := range []struct{ name, value string }{
		{"briefer", `{"provider":"codex","model":"old","effort":"high"}`},
		{"maestro", `{"provider":"codex","model":"old","effort":"high"}`},
	} {
		value := entry.value
		data := []byte(`{"roles":{` + roles + `,"` + entry.name + `":` + value + `},"limits":{"no_progress_window":7}}`)
		want := IgnoredKeys{Home: []string{"roles." + entry.name}}
		if got, err := Parse(path, data); err != nil || !reflect.DeepEqual(got.Ignored, want) {
			t.Fatalf("Parse removed role %s: ignored=%#v error=%v", value, got.Ignored, err)
		}
		writeSettingsFile(t, shared, string(data))
		if got, err := Load(path); err != nil || !reflect.DeepEqual(got.Ignored, want) || got.Limits.NoProgressWindow != 7 {
			t.Fatalf("Load removed role %s: ignored=%#v error=%v", value, got.Ignored, err)
		}
	}
}

func checkRemovedRoleWrites(t *testing.T) {
	t.Run("unknown role leaves file", checkUnknownRoleSave)
	for _, tc := range []struct {
		name string
		save func(string, Config) error
	}{
		{"role", func(path string, cfg Config) error {
			_, err := SaveRole(path, "implementer", cfg.Roles.Implementer.Entries(), cfg.Roles.Implementer.Entries(), nil)
			return err
		}},
		{"limits", func(path string, cfg Config) error {
			return SaveLimits(path, cfg.Limits.MaxParallelTasks, cfg.Limits.CompactionPercent, "30m", "20m", nil)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "theora.json")
			raw := `{"roles":{"implementer":` + listJSON + `,"retro":{"provider":"codex","model":"chosen","effort":"high"}},"limits":{"no_progress_window":7}}`
			writeSettingsFile(t, path, raw)
			cfg, err := Parse(path, []byte(raw))
			if err != nil {
				t.Fatal(err)
			}
			if err := tc.save(path, cfg); err != nil {
				t.Fatal(err)
			}
			got, err := Parse(path, readSettingsFile(t, path))
			if err != nil || !reflect.DeepEqual(got, cfg) {
				t.Fatalf("saved settings changed: got=%+v want=%+v error=%v", got, cfg, err)
			}
		})
	}
}

func checkUnknownRoleSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	raw := `{}`
	writeSettingsFile(t, path, raw)
	for _, name := range []string{"briefer", "maestro", "curator"} {
		previous := "untouched"
		_, err := SaveRole(path, name, nil, []Role{{Provider: "codex", Model: "new", Effort: "high"}}, &previous)
		if err == nil || err.Error() != "unknown role: "+name || previous != "untouched" {
			t.Fatalf("removed role %s: error=%v previous=%s", name, err, previous)
		}
		if got := readSettingsFile(t, path); string(got) != raw {
			t.Fatalf("rejected role %s changed file: %s", name, got)
		}
	}
}

func configHome(t *testing.T) string {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return filepath.Join(home, ".theora", "config", "theora.json")
}

func checkConfigSharedSettingsKeyCase(t *testing.T) {
	root := t.TempDir()
	shared := configHome(t)
	own := filepath.Join(root, ".theora", "config", "theora.json")
	writeSettingsFile(t, shared, `{
 "PROJECT":{"branch":"other","role_contracts":"/elsewhere/roles"},
 "limits":{"no_progress_window":7}
}`)
	writeSettingsJSON(t, own, map[string]any{
		"PROJECT": map[string]string{"branch": "topic"},
	})
	cfg, err := Load(own)
	if err != nil {
		t.Fatal(err)
	}
	want := Default(root, DefaultRoles(root))
	want.Project.Branch = "topic"
	want.Limits.NoProgressWindow = 7
	if !reflect.DeepEqual(cfg, want) {
		t.Fatalf("Load = %+v; want %+v", cfg, want)
	}
	if dir, err := SettingsDir(); err != nil || dir != filepath.Dir(shared) {
		t.Fatalf("SettingsDir = %q, %v; want %q", dir, err, filepath.Dir(shared))
	}
}

func checkConfigSharedSettingsDuplicates(t *testing.T) {
	root := t.TempDir()
	shared := configHome(t)
	own := filepath.Join(root, ".theora", "config", "theora.json")
	writeSettingsFile(t, shared, `{
 "limits":{"max_parallel_tasks":5},
 "limits":{"no_progress_window":7}
}`)
	writeSettingsFile(t, own, `{
 "project":{"branch":"topic"},
 "project":{"harness_contract":""}
}`)
	cfg, err := Load(own)
	if err != nil {
		t.Fatal(err)
	}
	want := Default(root, DefaultRoles(root))
	want.Project.Branch = "topic"
	want.Project.HarnessContract = ""
	want.Limits.MaxParallelTasks = 5
	want.Limits.NoProgressWindow = 7
	if !reflect.DeepEqual(cfg, want) {
		t.Fatalf("Load = %+v; want %+v", cfg, want)
	}
}

func checkConfigSharedSettings(t *testing.T) {
	root := t.TempDir()
	shared := configHome(t)
	own := filepath.Join(root, ".theora", "config", "theora.json")
	writeSettingsFile(t, shared, `{
 "project":{"branch":"other","role_contracts":"/elsewhere/roles"},
 "roles":{"reviewer":{"provider":"claude","model":"claude-opus-5-5","effort":"high"}},
 "limits":{"no_progress_window":7},
 "retro":{"every":"off"}
}`)
	writeSettingsFile(t, own, `{"project":{"branch":"main"}}`)
	cfg, err := Load(own)
	if err != nil {
		t.Fatal(err)
	}
	want := Default(root, DefaultRoles(root))
	want.Roles.Reviewer = Role{Provider: "claude", Model: "claude-opus-5-5", Effort: "high"}
	want.Limits.NoProgressWindow = 7
	want.Retro.Every = "off"
	if !reflect.DeepEqual(cfg, want) {
		t.Fatalf("Load = %+v; want %+v", cfg, want)
	}
	same, err := ParseWith(own, readSettingsFile(t, own), readSettingsFile(t, shared))
	if err != nil || !reflect.DeepEqual(same, cfg) {
		t.Fatalf("ParseWith = %+v, %v; want %+v", same, err, cfg)
	}
}

func checkConfigSharedSettingsAbsent(t *testing.T) {
	root := t.TempDir()
	shared := configHome(t)
	path := filepath.Join(root, ".theora", "config", "theora.json")
	data := `{"project":{"branch":"topic"}}`
	writeSettingsFile(t, path, data)
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	want := Default(root, DefaultRoles(root))
	want.Project.Branch = "topic"
	if !reflect.DeepEqual(cfg, want) {
		t.Fatalf("Load = %+v; want %+v", cfg, want)
	}
	own, home, err := Sources(path)
	if err != nil || string(own) != data || string(home) != "{}" {
		t.Fatalf("Sources = %s, %s, %v", own, home, err)
	}
	parsed, err := ParseWith(path, own, nil)
	if err != nil || !reflect.DeepEqual(parsed, cfg) {
		t.Fatalf("ParseWith absent home = %+v, %v", parsed, err)
	}
	if _, err := os.Stat(shared); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("load created home file: %v", err)
	}
}

func checkConfigSharedSettingsErrors(t *testing.T) {
	own := filepath.Join(t.TempDir(), ".theora", "config", "theora.json")
	for _, tc := range []struct{ name, content string }{
		{"broken home file", `{broken`},
		{"empty home file", ""},
		{"whitespace home file", "\n\t\n"},
		{"null home file", "null"},
		{"array home file", "[]"},
		{"scalar home file", "7"},
		{"trailing home value", `{} {}`},
		{"invalid known home value", `{"limits":{"no_progress_window":null}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			shared := configHome(t)
			writeSettingsFile(t, shared, tc.content)
			writeSettingsJSON(t, own, map[string]any{
				"project": map[string]string{"branch": "main"},
				"limits":  map[string]int{"no_progress_window": 99},
			})
			cfg, err := Load(own)
			if err == nil {
				t.Fatalf("accepted a %s: %+v", tc.name, cfg)
			}
		})
	}
}

func checkFirstConfigSave(t *testing.T) {
	for _, tc := range []struct {
		name  string
		save  func(string, Config) error
		check func(Config) bool
	}{
		{"role", func(path string, cfg Config) error {
			_, err := SaveRole(path, "reviewer", cfg.Roles.Reviewer.Entries(), []Role{{Provider: "codex", Model: "custom", Effort: "high"}}, nil)
			return err
		}, func(cfg Config) bool { return cfg.Roles.Reviewer.Model == "custom" }},
		{"limits", func(path string, _ Config) error { return SaveLimits(path, 4, 80, "45m", "25m", nil) },
			func(cfg Config) bool {
				return cfg.Limits.MaxParallelTasks == 4 && cfg.Limits.CompactionPercent == 80 && cfg.Tools.RunIdleTimeout == Duration(45*time.Minute) && cfg.Limits.HumanWait == Duration(25*time.Minute)
			}},
		{"cache", func(path string, _ Config) error { return SaveChatMinutes(path, 12, nil) },
			func(cfg Config) bool { return cfg.Cache.ChatMinutes == 12 }},
		{"models", func(path string, _ Config) error {
			_, err := SaveShownModels(path, Models{Shown: []string{"codex:custom"}}, rolesRevision([]byte("{}")))
			return err
		}, func(cfg Config) bool { return reflect.DeepEqual(cfg.Models.Shown, []string{"codex:custom"}) }},
		{"retro", func(path string, _ Config) error {
			_, err := SaveRetro(path, Retro{Every: "off", At: "12:34"}, rolesRevision([]byte("{}")))
			return err
		}, func(cfg Config) bool { return cfg.Retro.Every == "off" && cfg.Retro.At == "12:34" }},
		{"assistant", func(path string, _ Config) error {
			return SaveAssistantSettings(path, "", "sandbox", nil, 0.8, nil, nil)
		}, func(cfg Config) bool { return cfg.Assistant != nil && cfg.Assistant.DetectThreshold == 0.8 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := configHome(t)
			cfg, err := Parse(path, []byte("{}"))
			if err != nil {
				t.Fatal(err)
			}
			if err := tc.save(path, cfg); err != nil {
				t.Fatal(err)
			}
			got, err := Parse(path, readSettingsFile(t, path))
			if err != nil || !tc.check(got) {
				t.Fatalf("first save = %+v, %v", got, err)
			}
			entries, err := os.ReadDir(filepath.Dir(path))
			if err != nil || len(entries) != 1 || entries[0].Name() != "theora.json" {
				t.Fatalf("first save left files: %v, %v", entries, err)
			}
		})
	}
	for _, tc := range []struct {
		name string
		save func(string) error
	}{
		{"models stale initial revision", func(path string) error {
			_, err := SaveShownModels(path, Models{}, "")
			return err
		}},
		{"retro stale initial revision", func(path string) error {
			_, err := SaveRetro(path, Retro{Every: "off", At: "12:34"}, "")
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := configHome(t)
			if err := tc.save(path); !errors.Is(err, ErrConfigChanged) {
				t.Fatalf("stale initial revision: %v", err)
			}
			if _, err := os.Stat(filepath.Dir(path)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("rejected initial save created directory: %v", err)
			}
		})
	}
}

func writeSettingsFile(t *testing.T, path, data string) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func writeSettingsJSON(t *testing.T, path string, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	writeSettingsFile(t, path, string(data))
}

func readSettingsFile(t *testing.T, path string) []byte {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
