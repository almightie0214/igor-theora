package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/config"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestAssistantAvatar(t *testing.T) {
	dir, _, c, h := assistantConsole(t)
	c.wakeSettings = func(string) {}
	c.labelLow = func(string) error { return nil }
	c.unlabelLow = func(string) error { return nil }
	path := filepath.Join(dir, ".theora", "data", "assistant-avatar")
	version := func() string {
		return designRead(t, h, "/api/settings")["assistant"].(map[string]any)["avatar"].(string)
	}
	if version() != "" {
		t.Fatal("absent avatar has version")
	}
	designStatus(t, assistantProfileRequest(h, "GET", "/api/assistant/avatar", nil), 404, "")
	var pngData, jpegData bytes.Buffer
	designOK(t, png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 1, 1))))
	designOK(t, jpeg.Encode(&jpegData, image.NewRGBA(image.Rect(0, 0, 1, 1)), nil))
	webp, err := base64.StdEncoding.DecodeString("UklGRiIAAABXRUJQVlA4IBYAAAAwAQCdASoBAAEADsD+JaQAA3AAAAAA")
	designOK(t, err)
	for _, data := range [][]byte{pngData.Bytes(), jpegData.Bytes(), webp, append(pngData.Bytes(), make([]byte, (1<<20)-pngData.Len())...)} {
		// A fixed earlier mtime makes replacement checks independent of filesystem clock resolution.
		before := version()
		out := assistantProfileRequest(h, "POST", "/settings/assistant/avatar", data)
		designStatus(t, out, 200, "")
		out = assistantProfileRequest(h, "GET", "/api/assistant/avatar", nil)
		if out.Code != 200 || !bytes.Equal(out.Body.Bytes(), data) || out.Header().Get("Content-Type") != http.DetectContentType(data) || out.Header().Get("X-Content-Type-Options") != "nosniff" || out.Header().Get("Cache-Control") != "no-cache" {
			t.Fatal("avatar read", out.Code, out.Header())
		}
		info, err := os.Stat(path)
		designOK(t, err)
		if got := version(); got == "" || got == before || got != fmt.Sprint(info.ModTime().UnixNano()) {
			t.Fatal("avatar version", got, before)
		}
		designOK(t, os.Chtimes(path, time.Unix(1, 0), time.Unix(1, 0)))
	}
	checkAssistantAvatarRejections(t, h, path, pngData.Bytes())
	for range 2 {
		designStatus(t, consolePost(h, "/settings/assistant/avatar/delete", `{}`), 200, "")
		designStatus(t, assistantProfileRequest(h, "GET", "/api/assistant/avatar", nil), 404, "")
		if version() != "" {
			t.Fatal("deleted avatar has version")
		}
	}
	checkAssistantAvatarDisable(t, h, path, pngData.Bytes())
}

func checkAssistantNameNav(t *testing.T) {
	_, _, c, h := assistantConsole(t)
	c.wakeSettings = func(string) {}
	c.labelLow = func(string) error { return nil }
	c.unlabelLow = func(string) error { return nil }
	designStatus(t, consolePost(h, "/settings/assistant", `{"enabled":true,"name":"  나래 <&\"  ","mode":"sandbox","folders":[],"detect_threshold":0.8}`), 200, "")
	for _, route := range []string{"/settings/mcp", "/settings/assistant"} {
		out := assistantProfileRequest(h, "GET", route, nil)
		if out.Code != 200 || !strings.HasPrefix(out.Header().Get("Content-Type"), "text/html") || strings.Count(out.Body.String(), "나래 &lt;&amp;&#34;") != 3 {
			t.Fatal("settings shell or escaped nav name", route, out.Code, out.Body.String())
		}
	}
}

func checkAssistantAvatarDisable(t *testing.T, h http.Handler, path string, pngData []byte) {
	designStatus(t, assistantProfileRequest(h, "POST", "/settings/assistant/avatar", pngData), 200, "")
	designStatus(t, consolePost(h, "/settings/assistant", `{"enabled":false}`), 200, "")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("disable left avatar", err)
	}
	designStatus(t, assistantProfileRequest(h, "POST", "/settings/assistant/avatar", pngData), 409, "")
	// A failed delete is a warning, not a rollback of the disabled configuration.
	designOK(t, os.Mkdir(path, 0700))
	writeTestFile(t, filepath.Join(path, "occupied"), "x")
	out := consolePost(h, "/settings/assistant", `{"enabled":false}`)
	designStatus(t, out, 200, "delete avatar")
	if designRead(t, h, "/api/settings")["assistant"] != nil {
		t.Fatal("delete failure rolled back disable")
	}
}

func assistantProfileRequest(h http.Handler, method, path string, data []byte) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://localhost:1234"+path, bytes.NewReader(data))
	r.Header.Set("Content-Type", "application/octet-stream")
	out := httptest.NewRecorder()
	h.ServeHTTP(out, r)
	return out
}

func checkAssistantAvatarRejections(t *testing.T, h http.Handler, path string, pngData []byte) {
	before, err := os.ReadFile(path)
	designOK(t, err)
	for _, data := range [][]byte{[]byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), []byte("text"), append(pngData, make([]byte, 1<<20)...)} {
		designStatus(t, assistantProfileRequest(h, "POST", "/settings/assistant/avatar", data), 400, "")
		if !bytes.Equal(before, mcpBytes(t, path)) {
			t.Fatal("invalid upload changed avatar")
		}
	}
	for _, route := range []string{"/settings/assistant/avatar", "/settings/assistant/avatar/delete", "/api/assistant/avatar"} {
		method, body := "POST", pngData
		if route == "/api/assistant/avatar" {
			method = "GET"
		}
		for _, header := range []string{"Origin", "Sec-Fetch-Site"} {
			if method == "GET" && header == "Origin" {
				continue
			}
			r := httptest.NewRequest(method, "http://localhost:1234"+route, bytes.NewReader(body))
			r.Header.Set(header, "cross-site")
			out := httptest.NewRecorder()
			h.ServeHTTP(out, r)
			designStatus(t, out, 403, "")
		}
	}
}

func caseConsoleAssistantSettingsInitialOffDOM(t *testing.T) {
	runAssistantSettingsDOM(t, true)
}

func assistantSettingsFields(t *testing.T, data []byte) map[string]json.RawMessage {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	return fields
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
	runConsoleBrowser(t, consoleModuleDir(t, "console_assistant_settings_test.mjs", "console_project_route_test.mjs"), "console_assistant_settings_test.mjs", server.URL, dir, fmt.Sprint(initialOff))
	after, a := assistantSettingsFile(t, path)
	fields := assistantSettingsFields(t, after)
	if a != nil || fields["assistant"] != nil {
		t.Fatal("disabled assistant remains in config", string(after))
	}
	if !reflect.DeepEqual(assistantSettingsFields(t, before), fields) {
		t.Fatal("DOM writes changed unrelated config fields")
	}
}
