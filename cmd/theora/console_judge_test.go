package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func settingsJudge(t *testing.T, h http.Handler) (key, enabled bool) {
	text := servedConsoleText(t, h, "/api/settings")
	if strings.Contains(text, "good-key") {
		t.Fatal("settings leaks the key")
	}
	var settings struct {
		Judge struct {
			Key, Enabled bool
			URL          string
		} `json:"judge"`
	}
	if err := json.Unmarshal([]byte(text), &settings); err != nil || settings.Judge.URL != judgeConsoleHome {
		t.Fatal(err, settings.Judge.URL)
	}
	return settings.Judge.Key, settings.Judge.Enabled
}

func TestConsoleJudgeKey(t *testing.T) {
	t.Parallel()
	dir, _, c, h := writeConsole(t)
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
	path := filepath.Join(dir, ".theora", "config", "typesafe-auth.json")
	if key, enabled := settingsJudge(t, h); key || !enabled {
		t.Fatal("judge before save", key, enabled)
	}
	checkJudgeKeyRejected(t, h, &hits, path)
	if r := consolePost(h, "/judge/key", `{"key":"good-key"}`); r.Code != 200 || strings.Contains(r.Body.String(), "good-key") {
		t.Fatal(r.Code, r.Body)
	}
	info, err := os.Stat(path)
	// Windows reports 0666 for writable files; Unix must report owner-only mode.
	if err != nil || (info.Mode().Perm() != 0600 && info.Mode().Perm() != 0666) || readJudgeKey(dir) != "good-key" {
		t.Fatal(info, err, readJudgeKey(dir))
	}
	if key, enabled := settingsJudge(t, h); !key || !enabled {
		t.Fatal("judge after save", key, enabled)
	}
	server.Close()
	if r := consolePost(h, "/judge/key", `{"key":"good-key"}`); r.Code != 502 || strings.Contains(r.Body.String(), "good-key") {
		t.Fatal(r.Code, r.Body)
	}
	checkJudgeToggleDelete(t, h, path)
	checkJudgeKeyAssets(t, h)
}

// checkJudgeToggleDelete turns Jev off and on through judge.json and deletes
// the key; deleting twice is not an error.
func checkJudgeToggleDelete(t *testing.T, h http.Handler, path string) {
	for _, req := range [][2]string{{"/judge/enabled", `{}`}, {"/judge/enabled", `{"enabled":"no"}`}, {"/judge/enabled", `{"enabled":null}`}, {"/judge/delete", `{"enabled":true}`}, {"/judge/delete", `{"enabled":null}`}} {
		if r := consolePost(h, req[0], req[1]); r.Code != 400 {
			t.Fatal(req, r.Code, r.Body)
		}
	}
	if readJudgeKey(filepath.Dir(filepath.Dir(filepath.Dir(path)))) == "" {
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

// checkJudgeKeyRejected posts malformed bodies (no request sent), a refused
// key and a redirected one (no file written, key not echoed, no redirect followed).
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

func checkJudgeKeyAssets(t *testing.T, h http.Handler) {
	views, js := servedConsoleText(t, h, "/static/views.js"), servedConsoleText(t, h, "/static/console.js")
	requireConsoleText(t, views, "body=accountGroups(data)+judgeKeyCard(data.judge)", `<input id="judge-key-input" type="password" autocomplete="off"`, "${actionButton('확인','judge-key')}", "j?.key?'저장됨':'없음'", `<input type="checkbox" data-judge-enabled ${j?.enabled?'checked':''}> 사용`,
		"${actionButton('키 삭제','judge-delete',j?.key?'':'disabled')}", `<a href="${esc(j?.url||'')}" target="_blank" rel="noopener noreferrer">TypeSafe 콘솔 →</a>`)
	requireConsoleText(t, js, "$('judge-key-input').value='';return post('/judge/key',{key});", "action.startsWith('judge-'));", "input.matches('[data-judge-enabled]')", "await post('/judge/enabled',{enabled})", "input.checked=!enabled")
}
