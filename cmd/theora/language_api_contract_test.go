package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestLanguageApi(t *testing.T) {
	testHome(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := lang.Save(home, "en"); err != nil {
		t.Fatal(err)
	}
	t.Run("response errors", checkLanguageAPIErrors)
	t.Run("MCP save failure", checkLanguageAPIMCPSave)
	t.Run("key rejection", checkLanguageAPIKeys)
	t.Run("TypeSafe key rejection", checkLanguageAPIJudge)
	t.Run("quota display fields", func(t *testing.T) { checkLanguageAPIQuotas(t, home) })
	t.Run("portal error identity", checkLanguageAPIPortal)
}

func checkLanguageAPIErrors(t *testing.T) {
	testHome(t)
	_, _, _, h := writeConsole(t)
	for _, tc := range []struct{ path, body, text string }{
		{"/mcp/add", `{"preset":"github"}`, "Enter a GitHub PAT"},
		{"/mcp/add", `{"preset":"fetch","name":"x"}`, "A preset and manual entry cannot be used together"},
		{"/mcp/delete", `{}`, "The name of the MCP server to delete is required"},
		{"/provider/key", `{"provider":"claude","key":"short"}`, "Invalid API key format"},
		{"/provider/portal", `{"extra":true}`, "Invalid portal login request format"},
		{"/judge/key", `{"key":""}`, "Invalid API key format"},
		{"/judge/enabled", `{}`, "Invalid Jev request format"},
		{"/design/read", `{"chat":0}`, "Check chat and turns"},
		{"/design/send", `{"text":""}`, "A message requires text or attachments"},
		{"/design/stop", `{"chat":0,"turn":0}`, "chat and turn must be positive"},
		{"/design/decide", `{}`, "Check run, seq, and decision"},
		{"/design/undo", `{}`, "Check turn"},
		{"/settings/models/measure", `{"provider":"unknown","model":"x","window":true}`, "is not a known provider"},
		{"/project/folder", string(mustJSON(t, consoleRow{"path": t.TempDir(), "name": ""})), "Enter a folder name"},
	} {
		out := consolePost(h, tc.path, tc.body)
		if out.Code != 400 || !strings.Contains(out.Body.String(), tc.text) {
			t.Fatal(tc.path, out.Code, out.Body)
		}
		logNoKorean(t, out.Body.String())
	}
}

func checkLanguageAPIMCPSave(t *testing.T) {
	testHome(t)
	_, _, _, h := writeConsole(t)
	// A dangling directory link allows an absent-file read but refuses directory creation for publication.
	dir, target := settingsDir(), t.TempDir()
	designOK(t, os.RemoveAll(dir))
	if !projectLink(t, target, dir) {
		t.Skip("directory symlink permission unavailable")
	}
	designOK(t, os.Remove(target))
	t.Cleanup(func() { designOK(t, os.Remove(dir)) })
	out := consolePost(h, "/mcp/add", `{"preset":"fetch"}`)
	if out.Code != 500 || !strings.Contains(out.Body.String(), "Failed to save MCP settings") {
		t.Fatal(out.Code, out.Body)
	}
	logNoKorean(t, out.Body.String())
	if _, err := os.Stat(settingsFileIn("mcp.json")); !os.IsNotExist(err) {
		t.Fatal("failed save published MCP settings", err)
	}
}

func checkLanguageAPIKeys(t *testing.T) {
	testHome(t)
	_, _, c, h := writeConsole(t)
	for _, tc := range []struct {
		status, want  int
		message, text string
	}{
		{400, 400, "anthropic-workspace-id is required", "The workspace ID is missing or invalid"},
		{404, 400, "Workspace missing", "The workspace was not found"},
		{403, 400, "denied", "The key was rejected"},
		{503, 502, "unavailable", "Claude key check failed"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_ = json.NewEncoder(w).Encode(consoleRow{"error": consoleRow{"message": tc.message + " test-key-123456789012345"}})
		}))
		c.providerPreset = func(name string, auth *codex.Auth) codex.Options {
			opts := providerOptions(name, auth)
			opts.ModelsURL = srv.URL
			return opts
		}
		out := consolePost(h, "/provider/key", `{"provider":"claude","key":"test-key-123456789012345"}`)
		srv.Close()
		if out.Code != tc.want || !strings.Contains(out.Body.String(), tc.text) || strings.Contains(out.Body.String(), "test-key-123456789012345") {
			t.Fatal(tc.status, out.Code, out.Body)
		}
		logNoKorean(t, out.Body.String())
		assertFileAbsent(t, authPath("claude"))
	}
}

func checkLanguageAPIJudge(t *testing.T) {
	testHome(t)
	_, _, c, h := writeConsole(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	c.judgeModels = srv.URL
	out := consolePost(h, "/judge/key", `{"key":"test-key"}`)
	if out.Code != 400 || !strings.Contains(out.Body.String(), "TypeSafe key check failed (HTTP 401)") || strings.Contains(out.Body.String(), "test-key") {
		t.Fatal(out.Code, out.Body)
	}
	logNoKorean(t, out.Body.String())
	assertFileAbsent(t, settingsFileIn("typesafe-auth.json"))
}

func checkLanguageAPIQuotas(t *testing.T, home string) {
	project, s := projectStore(t)
	quota := homeQuotaStore(t)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	labels := []string{"1주", "1주 · claude-opus-x", "1주 · 모델"}
	q := store.Quota{Plan: "plan", Windows: []store.QuotaWindow{}}
	for _, label := range labels {
		q.Windows = append(q.Windows, store.QuotaWindow{Label: label, UsedPercent: 25, ResetsAt: at, Severity: "warn"})
	}
	if err := quota.SaveQuota(t.Context(), "claude", q, at); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		code string
		text []string
	}{
		{"en", []string{"1 week", "1 week · claude-opus-x", "1 week · Model"}},
		{"ko", labels},
	} {
		if err := lang.Save(home, tc.code); err != nil {
			t.Fatal(err)
		}
		checkLanguageAPIQuotaFields(t, consoleGet(t, s, project, "/api/quotas"), labels, tc.text, at)
	}
	stored, err := quota.Quotas(t.Context())
	if err != nil || len(stored) != 1 || stored[0].Windows[2].Label != labels[2] {
		t.Fatal("display changed stored quota keys", stored, err)
	}
	if err := lang.Save(home, "en"); err != nil {
		t.Fatal(err)
	}
}

func checkLanguageAPIQuotaFields(t *testing.T, body string, labels, text []string, at time.Time) {
	var rows []struct {
		Provider string           `json:"provider"`
		Windows  []map[string]any `json:"windows"`
	}
	if err := json.Unmarshal([]byte(body), &rows); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range rows {
		if row.Provider != "claude" {
			continue
		}
		found = true
		if len(row.Windows) != len(labels) {
			t.Fatal(row)
		}
		for i, window := range row.Windows {
			if window["label_text"] != text[i] || window["label"] != labels[i] || window["used_percent"] != float64(25) || window["severity"] != "warn" || window["resets_at"] != at.Format(time.RFC3339) {
				t.Fatal(window)
			}
		}
	}
	if !found {
		t.Fatal("missing quota account")
	}
}

func checkLanguageAPIPortal(t *testing.T) {
	testHome(t)
	for _, err := range []error{errBrowserMissing, errBrowserNotStarted, errLoginTimeout, errBrowserPlatform, errBrowserProfile, errBrowserDebug} {
		shown := portalBrowserError(err)
		if !errors.Is(shown, err) {
			t.Fatal("translated error lost identity", err)
		}
		logNoKorean(t, shown.Error())
	}
	logNoKorean(t, errPortalBusy.Error())
	logNoKorean(t, errPortalSessionWrite.Error())
	logNoKorean(t, (&portalRejected{}).Error())
}
