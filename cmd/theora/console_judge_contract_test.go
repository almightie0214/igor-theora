package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
)

func caseConsoleJudgeKey(t *testing.T) {
	t.Run("modes", caseConsoleJudgeModes)
	t.Run("key_case", caseJudgeSettingsCase)
	testHome(t)
	_, _, c, h := writeConsole(t)
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch {
		case r.URL.Path == "/login":
		case r.Header.Get("Authorization") == "Bearer moved-key":
			http.Redirect(w, r, "/login", http.StatusFound)
		case r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer good-key":
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer server.Close()
	c.judgeModels = server.URL + "/v1/models"
	path := settingsFileIn("typesafe-auth.json")
	if key, enabled := settingsJudge(t, h); key || !enabled {
		t.Fatal("judge before save", key, enabled)
	}
	checkJudgeKeyRejected(t, h, &hits, path)
	if r := consolePost(h, "/judge/key", `{"key":"good-key"}`); r.Code != 200 || strings.Contains(r.Body.String(), "good-key") {
		t.Fatal(r.Code, r.Body)
	}
	info, err := os.Stat(path)

	if err != nil || (info.Mode().Perm() != 0600 && info.Mode().Perm() != 0666) || readJudgeKey(settingsDir()) != "good-key" {
		t.Fatal(info, err, readJudgeKey(settingsDir()))
	}
	if key, enabled := settingsJudge(t, h); !key || !enabled {
		t.Fatal("judge after save", key, enabled)
	}
	server.Close()
	if r := consolePost(h, "/judge/key", `{"key":"good-key"}`); r.Code != 502 || strings.Contains(r.Body.String(), "good-key") {
		t.Fatal(r.Code, r.Body)
	}
	checkJudgeToggleDelete(t, h, path)
}

func checkJudgeKeyRejected(t *testing.T, h http.Handler, hits *atomic.Int32, path string) {
	for _, body := range []string{`{"key":""}`, `{"key":"a b"}`, `{"key":"키"}`, `{"key":"good-key","extra":1}`, `{"key":"` + strings.Repeat("k", 1025) + `"}`} {
		if r := consolePost(h, "/judge/key", body); r.Code != 400 {
			t.Fatal(body, r.Code, r.Body)
		}
	}
	if hits.Load() != 0 {
		t.Fatal("invalid input reached TypeSafe", hits.Load())
	}
	for key, status := range map[string]string{"bad-key": "HTTP 401", "moved-key": "HTTP 302"} {
		r := consolePost(h, "/judge/key", `{"key":"`+key+`"}`)
		if r.Code != 400 || !strings.Contains(r.Body.String(), status) || strings.Contains(r.Body.String(), key) {
			t.Fatal(key, r.Code, r.Body)
		}
	}
	if hits.Load() != 2 {
		t.Fatal("a redirect was followed", hits.Load())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("rejected key was saved", err)
	}
}

func checkJudgeToggleDelete(t *testing.T, h http.Handler, path string) {
	for _, req := range [][2]string{{"/judge/enabled", `{}`}, {"/judge/enabled", `{"enabled":"no"}`}, {"/judge/enabled", `{"enabled":null}`}, {"/judge/delete", `{"enabled":true}`}, {"/judge/delete", `{"enabled":null}`}} {
		if r := consolePost(h, req[0], req[1]); r.Code != 400 {
			t.Fatal(req, r.Code, r.Body)
		}
	}
	if readJudgeKey(filepath.Dir(path)) == "" {
		t.Fatal("a rejected delete removed the key")
	}
	for _, enabled := range []bool{false, true} {
		body, _ := json.Marshal(map[string]bool{"enabled": enabled})
		if r := consolePost(h, "/judge/enabled", string(body)); r.Code != 200 {
			t.Fatal(r.Code, r.Body)
		}
		if _, on := settingsJudge(t, h); on != enabled {
			t.Fatal("toggle", enabled, on)
		}
	}
	for range 2 {
		if r := consolePost(h, "/judge/delete", `{}`); r.Code != 200 {
			t.Fatal(r.Code, r.Body)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("key not deleted", err)
	}
	if key, _ := settingsJudge(t, h); key {
		t.Fatal("settings still report a key")
	}
}

func caseConsoleJudgeModes(t *testing.T) {
	testHome(t)
	project, _, c, h := writeConsole(t)
	c.wakeEngine = func(string, string) {}
	writeTestFile(t, settingsPath(), `{"judge":{"provider":"typesafe","model":"custom","url":"http://localhost:9","usd_per_million_input":0.7,"monthly_usd_cap":3}}`)
	writeTestFile(t, settingsFileIn("typesafe-auth.json"), `{"api_key":"good-key"}`)
	for _, row := range []struct {
		mode, provider, model, url string
		unused                     int
	}{
		{"local", "typesafe", "laya", "http://127.0.0.1:8000/v1/systemone", 3},
		{"chat", "codex", "cheap", "", 6},
		{"jev", "typesafe", "jev-preview", "", 0},
	} {
		t.Run(row.mode, func(t *testing.T) {
			settings, err := consoleSettings(project)
			designOK(t, err)
			body := consoleRow{"mode": row.mode, "revision": settings["revision"]}
			if row.mode != "jev" {
				body["provider"], body["model"], body["url"] = row.provider, row.model, row.url
			}
			r := consolePost(h, "/judge/settings", string(mustJSON(t, body)))
			if r.Code != 200 || strings.Contains(r.Body.String(), "good-key") {
				t.Fatal(r.Code, r.Body)
			}
			cfg, err := config.Load(projectConfigPath(project))
			designOK(t, err)
			j := cfg.Judge
			if j.Provider != row.provider || j.Model != row.model || j.URL != row.url || *j.USDPerMillionInput != .7 || j.MonthlyUSDCap != 3 {
				t.Fatal("judge partial save", j)
			}
			settings, err = consoleSettings(project)
			designOK(t, err)
			card := settings["judge"].(consoleRow)
			if card["mode"] != row.mode || card["ready"] != (row.unused < 6) || len(card["unused"].([]string)) != row.unused {
				t.Fatal("judge card state", card)
			}
			checkJudgeModeToggle(t, h, project, row.unused)
			if r = consolePost(h, "/judge/settings", string(mustJSON(t, body))); r.Code != 409 {
				t.Fatal("stale revision", r.Code, r.Body)
			}
		})
	}
	checkJudgeSettingsRejected(t, h, project)
	writeTestFile(t, settingsPath(), `{"judge":{"provider":"coral","model":"deepseek"}}`)
	writeTestFile(t, settingsFileIn("coral-auth.json"), `{"provider":"coral","api_key":"good-key"}`)
	card, err := consoleSettings(project)
	designOK(t, err)
	want := []string{"assistant_review", "assistant_detect", "uicheck"}
	if j := card["judge"].(consoleRow); j["ready"] != true || !reflect.DeepEqual(j["unused"], want) {
		t.Fatal("connected chat state", j)
	}
}

func caseJudgeSettingsCase(t *testing.T) {
	testHome(t)
	project, _, c, h := writeConsole(t)
	c.wakeEngine = func(string, string) {}
	original := `{"judge":{"provider":"typesafe","model":"laya","URL":"http://localhost:8","usd_per_million_input":0.7,"monthly_usd_cap":3}}`
	for _, row := range []struct{ mode, provider, model string }{
		{"jev", "typesafe", "jev-preview"}, {"chat", "codex", "luna"},
	} {
		t.Run(row.mode, func(t *testing.T) {
			writeTestFile(t, settingsPath(), original)
			settings, err := consoleSettings(project)
			designOK(t, err)
			body := consoleRow{"mode": row.mode, "provider": row.provider, "model": row.model, "revision": settings["revision"]}
			r := consolePost(h, "/judge/settings", string(mustJSON(t, body)))
			if r.Code != 200 {
				t.Fatal(r.Code, r.Body)
			}
			var result struct {
				Judge struct {
					Mode, Provider, Model, URL string
				} `json:"judge"`
			}
			if err := json.Unmarshal(r.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.Judge.Mode != row.mode || result.Judge.Provider != row.provider || result.Judge.Model != row.model || result.Judge.URL != "" {
				t.Fatal("response kept the old server", result.Judge)
			}
			cfg, err := config.Load(projectConfigPath(project))
			designOK(t, err)
			if cfg.Judge.URL != "" || *cfg.Judge.USDPerMillionInput != .7 || cfg.Judge.MonthlyUSDCap != 3 {
				t.Fatal("stored judge or prices changed", cfg.Judge)
			}
		})
	}
}

func checkJudgeModeToggle(t *testing.T, h http.Handler, project string, unused int) {
	before, err := os.ReadFile(settingsPath())
	designOK(t, err)
	for _, enabled := range []bool{false, true} {
		r := consolePost(h, "/judge/enabled", string(mustJSON(t, consoleRow{"enabled": enabled})))
		if r.Code != 200 {
			t.Fatal(r.Code, r.Body)
		}
		after, err := os.ReadFile(settingsPath())
		designOK(t, err)
		if !bytes.Equal(before, after) {
			t.Fatal("toggle changed saved mode")
		}
		displayed, err := consoleSettings(project)
		designOK(t, err)
		count := unused
		if !enabled {
			count = 6
		}
		if len(displayed["judge"].(consoleRow)["unused"].([]string)) != count {
			t.Fatal("toggle unused list", displayed["judge"])
		}
	}
}

func checkJudgeSettingsRejected(t *testing.T, h http.Handler, project string) {
	before, err := os.ReadFile(settingsPath())
	designOK(t, err)
	settings, err := consoleSettings(project)
	designOK(t, err)
	for _, body := range []consoleRow{
		{"mode": "other"}, {"mode": "local", "url": "file:///tmp/x", "model": "laya"},
		{"mode": "local", "url": "http://user:secret@localhost:8", "model": "laya"},
		{"mode": "local", "url": "", "model": "laya"},
		{"mode": "local", "url": "http://localhost:8", "model": ""},
		{"mode": "chat", "provider": "unknown", "model": "cheap"},
		{"mode": "chat", "provider": "codex", "model": " "},
		{"mode": "chat", "provider": "typesafe", "model": "cheap"},
	} {
		body["revision"] = settings["revision"]
		r := consolePost(h, "/judge/settings", string(mustJSON(t, body)))
		if r.Code != 400 {
			t.Fatal(body, r.Code, r.Body)
		}
		after, err := os.ReadFile(settingsPath())
		designOK(t, err)
		if !bytes.Equal(before, after) {
			t.Fatal("invalid settings changed file", body)
		}
	}
}

func settingsJudge(t *testing.T, h http.Handler) (key, enabled bool) {
	text := servedConsoleText(t, h, "/api/settings")
	if strings.Contains(text, "good-key") {
		t.Fatal("settings leaks the key")
	}
	var settings struct {
		Judge struct {
			Key, Enabled bool
			ConsoleURL   string `json:"console_url"`
		} `json:"judge"`
	}
	if err := json.Unmarshal([]byte(text), &settings); err != nil || settings.Judge.ConsoleURL != judgeConsoleHome {
		t.Fatal(err, settings.Judge.ConsoleURL)
	}
	return settings.Judge.Key, settings.Judge.Enabled
}
