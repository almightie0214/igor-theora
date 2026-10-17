package main

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func settingsCredits(t *testing.T, h http.Handler) map[string]bool {
	var settings struct {
		Credits map[string]bool `json:"credits"`
	}
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &settings); err != nil {
		t.Fatal(err)
	}
	return settings.Credits
}

func requireSettingsCredits(t *testing.T, h http.Handler, want map[string]bool) {
	if got := settingsCredits(t, h); !reflect.DeepEqual(got, want) {
		t.Fatal("settings credits", got, "want", want)
	}
}

// checkCreditsRejected posts invalid bodies: each is 400, writes no file, and
// sends no wake.
func checkCreditsRejected(t *testing.T, h http.Handler, path string, accepted <-chan struct{}) {
	for _, body := range []string{
		`{"account":"unknown","allow":true}`,
		`{"account":"claude-3","allow":true}`,
		`{"provider":"","allow":true}`,
		`{"account":"codex"}`,
		`{"account":"codex","allow":null}`,
		`{"account":"codex","allow":"true"}`,
		`{"account":"codex","allow":1}`,
		`{"account":"codex","allow":true,"extra":1}`,
	} {
		if r := consolePost(h, "/provider/credits", body); r.Code != 400 {
			t.Fatal(body, r.Code, r.Body)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("invalid input wrote credits.json", body, err)
		}
	}
	select {
	case <-accepted:
		t.Fatal("invalid credits input sent wake")
	default:
	}
}

func postCredits(t *testing.T, h http.Handler, body string) {
	if r := consolePost(h, "/provider/credits", body); r.Code != 200 {
		t.Fatal(body, r.Code, r.Body)
	}
}

func TestConsoleProviderCredits(t *testing.T) {
	t.Parallel()
	dir, _, c, h := writeConsole(t)
	c.models = emptyConsoleModels
	address, accepted := quotaListener(t)
	c.wake = address
	path := filepath.Join(dir, ".theora", "config", "credits.json")
	requireSettingsCredits(t, h, map[string]bool{})
	// Auth files define membership, not accounts.json.
	configDir := filepath.Dir(path)
	for _, key := range []string{"codex", "claude", "claude-2", "xai"} {
		provider := key
		if key == "claude-2" {
			provider = "claude"
		}
		_, n, _ := accountNumberFromKey(provider, key)
		writeProviderLogin(t, filepath.Join(configDir, accountFileName(provider, n, ".json")), provider, key, time.Now().Add(time.Hour), time.Now())
	}
	writeTestFile(t, filepath.Join(configDir, "claude-auth-3.json"), `{"provider":"claude","api_key":"`+testClaudeKey+`"}`)
	requireSettingsCredits(t, h, map[string]bool{"codex": false, "claude": false, "claude-2": false, "xai": false})
	checkCreditsRejected(t, h, path, accepted)
	// Stale and API-key entries are removed on write. The engine is stopped.
	writeTestFile(t, path, `{"removed":true,"claude-3":true}`)
	postCredits(t, h, `{"account":"claude","allow":true}`)
	awaitSignal(t, accepted)
	postCredits(t, h, `{"account":"codex","allow":false}`)
	awaitSignal(t, accepted)
	raw, err := os.ReadFile(path)
	var saved map[string]bool
	if err != nil || json.Unmarshal(raw, &saved) != nil || len(saved) != 4 || !saved["claude"] || saved["codex"] || saved["xai"] {
		t.Fatal(string(raw), err)
	}
	info, err := os.Stat(path)
	// Windows reports 0666 for writable files; Unix must report owner-only mode.
	if err != nil || (info.Mode().Perm() != 0600 && info.Mode().Perm() != 0666) {
		t.Fatal(info, err)
	}
	requireSettingsCredits(t, h, map[string]bool{"codex": false, "claude": true, "claude-2": false, "xai": false})
	// The engine's reader accepts the written file.
	p := newFileProvider(dir, nil)
	p.mu.Lock()
	allow := p.readCreditsIfChanged()
	p.mu.Unlock()
	if !allow["claude"] || allow["codex"] {
		t.Fatal(allow)
	}
	// An invalid file reads as missing and is replaced by the next write.
	writeTestFile(t, path, `{"claude":`)
	requireSettingsCredits(t, h, map[string]bool{"codex": false, "claude": false, "claude-2": false, "xai": false})
	postCredits(t, h, `{"account":"xai","allow":true}`)
	requireSettingsCredits(t, h, map[string]bool{"codex": false, "claude": false, "claude-2": false, "xai": true})
	writeTestFile(t, filepath.Join(configDir, "accounts.json"), `{"claude":["claude"]}`)
	postCredits(t, h, `{"account":"claude-2","allow":true}`)
	if !settingsCredits(t, h)["claude-2"] {
		t.Fatal("unlisted auth file omitted")
	}
	checkCreditsAssets(t, servedConsoleText(t, h, "/static/views.js"), servedConsoleText(t, h, "/static/console.js"))
}

func TestConsoleProviderCreditsWriteError(t *testing.T) {
	dir, _, c, h := writeConsole(t)
	configDir := filepath.Join(dir, ".theora", "config")
	writeProviderLogin(t, authPath(dir, "codex"), "codex", "fixture", time.Now().Add(time.Hour), time.Now())
	// A directory at the destination prevents replacing it with the new file.
	if err := os.Mkdir(filepath.Join(configDir, "credits.json"), 0700); err != nil {
		t.Fatal(err)
	}
	address, accepted := quotaListener(t)
	c.wake = address
	r := consolePost(h, "/provider/credits", `{"account":"codex","allow":true}`)
	if r.Code != 500 {
		t.Fatal(r.Code, r.Body)
	}
	select {
	case <-accepted:
		t.Fatal("failed write sent wake")
	default:
	}
	requireSettingsCredits(t, h, map[string]bool{"codex": false})
}

func checkCreditsAssets(t *testing.T, views, js string) {
	row := consoleTextSection(t, views, "export function accountRow", "export function accountDetail")
	requireConsoleText(t, row, `data-credits="${esc(a.key)}" aria-pressed="${!!credits[a.key]}"`, "한도 뒤 크레딧")
	cells := consoleTextSection(t, views, "const quotaSkipChip", "const projectProgress")
	requireConsoleText(t, cells, "w.used_percent>=100", "Date.parse(w.resets_at)>Date.now()", "credits?.[q.key] && q.credit_state!=='none'",
		">크레딧</span>", ">건너뜀</span>", "export function quotaCells(q,credits)", "${quotaSkipChip(q,w,credits)}")
	requireConsoleText(t, js, "V.quotaCells(q,state.settings?.credits)",
		"input.matches('[data-credits]')", "'/provider/credits'", "autosave(input.matches('[data-credits]')?'credits:'+input.dataset.credits:'judge')", "settingsError(kind,error.message)")
}

func TestConsoleAccountTable(t *testing.T) {
	cmd := exec.Command("node", "console_account_table_test.mjs")
	cmd.Dir = consoleModuleDir(t, "console_account_table_test.mjs", "console_project_route_test.mjs")
	out, err := cmd.CombinedOutput()
	t.Log(string(out))
	if err != nil {
		t.Fatal(err)
	}
}
