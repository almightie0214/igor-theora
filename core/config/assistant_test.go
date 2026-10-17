package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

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

func TestAssistantConfig(t *testing.T) {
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
	for _, raw := range []string{`null`, `{}`, `{"mode":"sandbox","detect_threshold":0.8,"unknown":1}`} {
		if _, err := Parse(path, []byte(`{"assistant":`+raw+`}`)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	for _, mode := range []string{"sandbox", "unrestricted"} {
		for _, threshold := range []float64{0.01, 0.8, 1} {
			a := DefaultAssistant()
			a.Mode, a.DetectThreshold = mode, threshold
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

func TestAssistantConfigDefaults(t *testing.T) {
	a := DefaultAssistant()
	want := &Assistant{Mode: "sandbox", Folders: []string{}, DetectThreshold: 0.8,
		Rules: []AssistantRule{
			{Kind: "run", Target: []string{"theora", "status"}, Outside: true, Action: "allow"},
			{Kind: "run", Target: []string{"theora", "usage"}, Outside: true, Action: "allow"},
		}}
	if !reflect.DeepEqual(a, want) {
		t.Fatalf("defaults = %#v, want %#v", a, want)
	}
	a.Rules[0].Target[0] = "changed"
	if DefaultAssistant().Rules[0].Target[0] != "theora" {
		t.Fatal("defaults share rule targets")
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
	cfg, err := Load(path)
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

func TestAssistantSave(t *testing.T) {
	path, original := assistantFile(t)
	folder := filepath.Join(t.TempDir(), "writable")
	calls := 0
	after := func(old, next *Assistant) error {
		calls++
		if old != nil || !reflect.DeepEqual(next.Rules, DefaultAssistant().Rules) || next.Mode != "sandbox" || next.DetectThreshold != 0.8 || !reflect.DeepEqual(next.Folders, []string{folder}) {
			return fmt.Errorf("unexpected enable callback: %#v -> %#v", old, next)
		}
		if !reflect.DeepEqual(loadAssistant(t, path), next) {
			return fmt.Errorf("callback preceded publication")
		}
		return nil
	}
	if err := SaveAssistantSettings(path, true, "sandbox", []string{folder}, 0.8, after); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("callback calls = %d", calls)
	}
	checkAssistantFields(t, original, assistantData(t, path))
	testAssistantSavedRules(t, path, original)
	if err := SaveAssistantSettings(path, false, "", nil, 0, func(old, next *Assistant) error {
		calls++
		if old == nil || old.Mode != "unrestricted" || next != nil {
			return fmt.Errorf("unexpected disable callback: %#v -> %#v", old, next)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	data := assistantData(t, path)
	checkAssistantFields(t, original, data)
	if calls != 2 || loadAssistant(t, path) != nil || strings.Contains(string(data), `"assistant"`) {
		t.Fatalf("disable retained key or callback count: %s, %d", data, calls)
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
	if a := loadAssistant(t, path); len(a.Rules) != 3 || !reflect.DeepEqual(a.Rules[2], rule) {
		t.Fatalf("duplicate rule or wrong target: %#v", a)
	}
	if err := SaveAssistantSettings(path, true, "unrestricted", nil, 1, nil); err != nil {
		t.Fatal(err)
	}
	if a := loadAssistant(t, path); len(a.Rules) != 3 || a.Mode != "unrestricted" || a.DetectThreshold != 1 || len(a.Folders) != 0 {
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

func TestAssistantSaveLock(t *testing.T) {
	path, _ := assistantFile(t)
	oldFolder, nextFolder := filepath.Join(t.TempDir(), "before"), filepath.Join(t.TempDir(), "after")
	if err := SaveAssistantSettings(path, true, "sandbox", []string{oldFolder}, 0.8, nil); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	saved := make(chan error, 1)
	go func() {
		saved <- SaveAssistantSettings(path, true, "unrestricted", []string{nextFolder}, 0.9, func(old, next *Assistant) error {
			close(entered)
			<-release
			if old.Mode != "sandbox" || next.Mode != "unrestricted" || old.DetectThreshold != 0.8 || next.DetectThreshold != 0.9 || !reflect.DeepEqual(old.Folders, []string{oldFolder}) || !reflect.DeepEqual(next.Folders, []string{nextFolder}) {
				return fmt.Errorf("wrong old/new values: %#v -> %#v", old, next)
			}
			return nil
		})
	}()
	select {
	case <-entered:
	case err := <-saved:
		t.Fatalf("save ended without callback: %v", err)
	}
	locked := !rolesMu.TryLock()
	if !locked {
		rolesMu.Unlock()
	}
	attempted, other := make(chan struct{}), make(chan error, 1)
	go func() {
		close(attempted)
		other <- SaveLimits(path, 4)
	}()
	<-attempted
	var early bool
	select {
	case <-other:
		early = true
	default:
	}
	close(release)
	if err := <-saved; err != nil {
		t.Fatal(err)
	}
	if !early {
		if err := <-other; err != nil {
			t.Fatal(err)
		}
	}
	if !locked || early {
		t.Fatal("callback did not serialize config writers")
	}
	cfg, err := Load(path)
	if err != nil || cfg.Limits.MaxParallelTasks != 4 || cfg.Assistant.Mode != "unrestricted" {
		t.Fatal(cfg, err)
	}
}

func TestAssistantSaveErrors(t *testing.T) {
	path, original := assistantFile(t)
	if err := AddAssistantRule(path, DefaultAssistant().Rules[0]); err == nil {
		t.Fatal("added rule while disabled")
	}
	if err := SaveAssistantSettings(path, true, "sandbox", nil, 0.8, nil); err != nil {
		t.Fatal(err)
	}
	before := assistantData(t, path)
	for _, a := range assistantInvalidValues()[:8] {
		if err := SaveAssistantSettings(path, true, a.Mode, a.Folders, a.DetectThreshold, func(*Assistant, *Assistant) error {
			t.Fatal("callback on invalid settings")
			return nil
		}); err == nil {
			t.Fatal("saved invalid settings", a)
		}
	}
	for _, a := range assistantInvalidValues()[8:] {
		if err := AddAssistantRule(path, a.Rules[0]); err == nil {
			t.Fatal("added invalid rule", a.Rules[0])
		}
	}
	for _, threshold := range []float64{math.NaN(), math.Inf(1)} {
		if err := SaveAssistantSettings(path, true, "sandbox", nil, threshold, nil); err == nil {
			t.Fatal("saved nonfinite threshold")
		}
	}
	missing := AssistantRule{Kind: "run", Target: []string{"theora", "status"}, Outside: true, Action: "deny"}
	if err := DeleteAssistantRule(path, missing); err == nil {
		t.Fatal("deleted nonmatching rule")
	}
	if data := assistantData(t, path); string(data) != string(before) {
		t.Fatalf("invalid saves changed file: %s", data)
	}
	failed := errors.New("label failed")
	if err := SaveAssistantSettings(path, true, "unrestricted", nil, 0.7, func(*Assistant, *Assistant) error { return failed }); !errors.Is(err, failed) {
		t.Fatal("callback error lost", err)
	}
	if loadAssistant(t, path).Mode != "unrestricted" {
		t.Fatal("callback error rolled back published settings")
	}
	checkAssistantFields(t, original, assistantData(t, path))
}

func TestAssistantSaveDeleteOne(t *testing.T) {
	path, _ := assistantFile(t)
	a := DefaultAssistant()
	a.Rules = append(a.Rules, a.Rules[0])
	data, err := json.Marshal(map[string]any{"assistant": a})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := DeleteAssistantRule(path, a.Rules[0]); err != nil {
		t.Fatal(err)
	}
	if got := loadAssistant(t, path); !reflect.DeepEqual(got.Rules, a.Rules[1:]) {
		t.Fatal("did not delete exactly one rule", got)
	}
}

func TestAssistantSaveInvalidFile(t *testing.T) {
	for _, raw := range []string{`null`, `[]`, `{`, `{} {}`, `{"tools":{"unknown":1}}`, `{"assistant":null}`} {
		path := filepath.Join(t.TempDir(), "theora.json")
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		for _, save := range []func() error{
			func() error { return SaveAssistantSettings(path, true, "sandbox", nil, 0.8, nil) },
			func() error { return AddAssistantRule(path, DefaultAssistant().Rules[0]) },
			func() error { return DeleteAssistantRule(path, DefaultAssistant().Rules[0]) },
		} {
			if err := save(); err == nil {
				t.Fatal("saved over invalid file", raw)
			}
			if string(assistantData(t, path)) != raw {
				t.Fatal("invalid file changed")
			}
		}
	}
	if err := SaveAssistantSettings(filepath.Join(t.TempDir(), "missing.json"), true, "sandbox", nil, 0.8, nil); err == nil {
		t.Fatal("accepted missing file")
	}
}
