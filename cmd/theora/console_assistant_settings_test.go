package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
)

func assistantSettingsBody(enabled bool, mode string, folders []string, threshold float64) string {
	data, _ := json.Marshal(map[string]any{"enabled": enabled, "mode": mode, "folders": folders, "detect_threshold": threshold})
	return string(data)
}

func assistantSettingsFile(t *testing.T, path string) ([]byte, *config.Assistant) {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return data, cfg.Assistant
}

func assistantSettingsFields(t *testing.T, data []byte) map[string]json.RawMessage {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	return fields
}

func TestConsoleAssistantSettings(t *testing.T) {
	dir, _, c, h := writeConsole(t)
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	tmp := filepath.Join(dir, ".theora", "assistant", "tmp")
	folder, second := t.TempDir(), t.TempDir()
	original, _ := assistantSettingsFile(t, path)
	calls := []string{}
	c.wakeSettings = func(string) {}
	c.labelLow = func(folder string) error {
		_, a := assistantSettingsFile(t, path)
		if a == nil || a.Mode != "sandbox" {
			t.Error("label before settings publication")
		}
		if info, err := os.Stat(folder); err != nil || !info.IsDir() {
			t.Errorf("label directory: %v", err)
		}
		calls = append(calls, "label:"+folder)
		return nil
	}
	c.unlabelLow = func(folder string) error { calls = append(calls, "unlabel:"+folder); return nil }
	post := func(body string) {
		out := consolePost(h, "/settings/assistant", body)
		if out.Code != 200 {
			t.Fatal(out.Code, out.Body.String())
		}
	}
	post(assistantSettingsBody(true, "sandbox", []string{folder, second}, .8))
	_, a := assistantSettingsFile(t, path)
	if !reflect.DeepEqual(a.Rules, config.DefaultAssistant().Rules) {
		t.Fatal(a.Rules)
	}
	if !reflect.DeepEqual(calls, []string{"label:" + folder, "label:" + second, "label:" + tmp}) {
		t.Fatal(calls)
	}
	rule := config.AssistantRule{Kind: "send", Target: []string{"mail.send"}, Action: "deny"}
	raw, _ := json.Marshal(map[string]any{"op": "add", "rule": rule})
	if out := consolePost(h, "/settings/assistant/rule", string(raw)); out.Code != 200 {
		t.Fatal(out.Code, out.Body.String())
	}
	calls = nil
	post(assistantSettingsBody(true, "sandbox", []string{second}, .7))
	if !reflect.DeepEqual(calls, []string{"unlabel:" + folder, "label:" + second, "label:" + tmp}) {
		t.Fatal(calls)
	}
	_, a = assistantSettingsFile(t, path)
	if len(a.Rules) != 3 || !reflect.DeepEqual(a.Rules[2], rule) {
		t.Fatal("settings erased newly added rule", a)
	}
	raw, _ = json.Marshal(map[string]any{"op": "delete", "rule": rule})
	if out := consolePost(h, "/settings/assistant/rule", string(raw)); out.Code != 200 {
		t.Fatal(out.Code, out.Body.String())
	}
	_, a = assistantSettingsFile(t, path)
	if !reflect.DeepEqual(a.Rules, config.DefaultAssistant().Rules) {
		t.Fatal("delete changed another rule", a.Rules)
	}
	calls = nil
	post(assistantSettingsBody(true, "unrestricted", []string{second}, .6))
	if !reflect.DeepEqual(calls, []string{"unlabel:" + second, "unlabel:" + tmp}) {
		t.Fatal(calls)
	}
	current, _ := assistantSettingsFile(t, path)
	before, after := assistantSettingsFields(t, original), assistantSettingsFields(t, current)
	delete(after, "assistant")
	if !reflect.DeepEqual(before, after) {
		t.Fatal("unrelated raw config values changed")
	}
	calls = nil
	post(`{"enabled":false}`)
	current, a = assistantSettingsFile(t, path)
	if a != nil || bytes.Contains(current, []byte(`"assistant"`)) || !reflect.DeepEqual(calls, []string{"unlabel:" + second, "unlabel:" + tmp}) {
		t.Fatal(string(current), calls)
	}
}

func TestConsoleAssistantSettingsInvalid(t *testing.T) {
	dir, _, c, h := writeConsole(t)
	c.wakeSettings = func(string) {}
	c.labelLow = func(string) error { t.Error("invalid request labeled a folder"); return nil }
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	for _, body := range []string{`{}`, `{"enabled":null}`, `{"enabled":true,"extra":1}`, assistantSettingsBody(true, "sandbox", []string{"relative"}, .8), assistantSettingsBody(true, "sandbox", []string{filepath.Join(dir, "missing")}, .8), assistantSettingsBody(true, "sandbox", []string{path}, .8), assistantSettingsBody(true, "bad", nil, .8), assistantSettingsBody(true, "sandbox", nil, 0), assistantSettingsBody(true, "sandbox", nil, 1.1)} {
		before, _ := assistantSettingsFile(t, path)
		out := consolePost(h, "/settings/assistant", body)
		after, _ := assistantSettingsFile(t, path)
		if out.Code != 400 || !bytes.Equal(before, after) {
			t.Fatal(body, out.Code, out.Body.String())
		}
	}
	if err := config.SaveAssistantSettings(path, true, "sandbox", nil, .8, nil); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{`{}`, `{"op":"wrong"}`, `{"op":"add","rule":{"kind":"file","target":["x"],"action":"allow"}}`, `{"op":"add","rule":{"kind":"run","target":[],"action":"allow"}}`, `{"op":"add","rule":{"kind":"send","target":["mail"],"outside":true,"action":"allow"}}`, `{"op":"add","rule":{"kind":"run","target":["git"],"action":"bad"}}`, `{"op":"delete","rule":{"kind":"send","target":["missing"],"action":"deny"}}`} {
		before, _ := assistantSettingsFile(t, path)
		out := consolePost(h, "/settings/assistant/rule", body)
		after, _ := assistantSettingsFile(t, path)
		if out.Code != 400 || !bytes.Equal(before, after) {
			t.Fatal(body, out.Code, out.Body.String())
		}
	}
	for _, route := range []string{"/settings/assistant", "/settings/assistant/rule"} {
		for header, value := range map[string]string{"Origin": "https://evil.invalid", "Sec-Fetch-Site": "cross-site"} {
			req := httptest.NewRequest("POST", "http://localhost:1234"+route, strings.NewReader(`{"enabled":false}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set(header, value)
			before, _ := assistantSettingsFile(t, path)
			out := httptest.NewRecorder()
			h.ServeHTTP(out, req)
			after, _ := assistantSettingsFile(t, path)
			if out.Code != 403 || !bytes.Equal(before, after) {
				t.Fatal(header, route, out.Code, out.Body.String())
			}
		}
	}
}

func TestConsoleAssistantSettingsLabelErrors(t *testing.T) {
	dir, _, c, h := writeConsole(t)
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	folder := t.TempDir()
	c.wakeSettings = func(string) {}
	c.labelLow = func(string) error { return errors.New("label denied") }
	c.unlabelLow = func(string) error { return errors.New("unlabel denied") }
	for _, enabled := range []bool{true, false} {
		out := consolePost(h, "/settings/assistant", assistantSettingsBody(enabled, "sandbox", []string{folder}, .8))
		var response struct {
			Saved    bool
			Warnings []struct{ Folder, Operation, Error string }
		}
		if err := json.Unmarshal(out.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		_, a := assistantSettingsFile(t, path)
		if out.Code != 200 || !response.Saved || (a != nil) != enabled || len(response.Warnings) != 2 {
			t.Fatal(out.Code, out.Body.String(), a)
		}
		for i, want := range []string{folder, filepath.Join(dir, ".theora", "assistant", "tmp")} {
			w := response.Warnings[i]
			if w.Folder != want || w.Operation == "" || !strings.Contains(w.Error, "denied") {
				t.Fatal(w)
			}
		}
	}
}

func TestConsoleAssistantSettingsLock(t *testing.T) {
	dir, _, c, h := writeConsole(t)
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	entered, release := make(chan struct{}), make(chan struct{})
	c.wakeSettings = func(string) {}
	c.labelLow = func(string) error {
		cfg, err := config.Load(path)
		if err != nil || cfg.Assistant == nil {
			return fmt.Errorf("not published: %v", err)
		}
		close(entered)
		<-release
		return nil
	}
	first := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		first <- consolePost(h, "/settings/assistant", assistantSettingsBody(true, "sandbox", nil, .8))
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("settings did not reach label callback")
	}
	started, done := make(chan struct{}), make(chan error, 1)
	go func() {
		close(started)
		err := config.AddAssistantRule(path, config.AssistantRule{Kind: "run", Target: []string{"git"}, Action: "ask"})
		if err == nil {
			err = config.SaveLimits(path, 3)
		}
		done <- err
	}()
	<-started
	select {
	case err := <-done:
		close(release)
		<-first
		t.Fatalf("config write passed label lock: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if out := <-first; out.Code != 200 {
		t.Fatal(out.Code, out.Body.String())
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	_, a := assistantSettingsFile(t, path)
	cfg, err := config.Load(path)
	if err != nil || len(a.Rules) != 3 || cfg.Limits.MaxParallelTasks != 3 {
		t.Fatal(a, cfg, err)
	}
}

func TestConsoleAssistantSettingsDOM(t *testing.T) {
	runAssistantSettingsDOM(t, false)
}

func TestConsoleAssistantSettingsInitialOffDOM(t *testing.T) {
	runAssistantSettingsDOM(t, true)
}

func runAssistantSettingsDOM(t *testing.T, initialOff bool) {
	projectHome(t)
	dir, s, c, h := writeConsole(t)
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	before, a := assistantSettingsFile(t, path)
	if a != nil {
		t.Fatal("fixture must start with assistant=nil")
	}
	shell := uiHandlerSignals(s, dir, "127.0.0.1:1234", "127.0.0.1:1", newConsoleSignals())
	c.wakeSettings = func(string) {}
	c.labelLow = func(string) error { return nil }
	c.unlabelLow = func(string) error { return nil }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Host = "localhost:1234"
		if initialOff && r.URL.Path == "/settings/accounts" {
			shell.ServeHTTP(w, r)
			return
		}
		h.ServeHTTP(w, r)
	}))
	defer server.Close()
	cmd := exec.Command("node", "console_assistant_settings_test.mjs", server.URL, dir, fmt.Sprint(initialOff))
	cmd.Dir = consoleModuleDir(t, "console_assistant_settings_test.mjs", "console_project_route_test.mjs")
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatal(err)
	}
	after, a := assistantSettingsFile(t, path)
	fields := assistantSettingsFields(t, after)
	if a != nil || fields["assistant"] != nil {
		t.Fatal("disabled assistant remains in config", string(after))
	}
	if !reflect.DeepEqual(assistantSettingsFields(t, before), fields) {
		t.Fatal("DOM writes changed unrelated config fields")
	}
}
