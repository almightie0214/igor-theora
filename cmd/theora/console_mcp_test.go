package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
)

func mcpBytes(t *testing.T, path string) []byte {
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func mcpFile(t *testing.T, project, raw string) string {
	path := filepath.Join(project, ".theora", "config", "mcp.json")
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func mcpRows(t *testing.T, h http.Handler) []consoleRow {
	req := httptest.NewRequest("GET", "http://localhost:1234/api/mcp", nil)
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	if out.Code != 200 {
		t.Fatal("MCP GET status", out.Code)
	}
	for _, secret := range []string{"saved-pat-unique", "saved-env-unique"} {
		if strings.Contains(out.Body.String(), secret) {
			t.Fatal("MCP response disclosed credentials")
		}
	}
	var data struct {
		Servers []consoleRow `json:"servers"`
	}
	if err := json.Unmarshal(out.Body.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	return data.Servers
}

func TestConsoleMCPAddPreset(t *testing.T) {
	dir, _, _, h := writeConsole(t)
	if rows := mcpRows(t, h); len(rows) != 0 {
		t.Fatal("missing file is not empty")
	}
	path := filepath.Join(dir, ".theora", "config", "mcp.json")
	for _, body := range []string{`{"preset":"fetch"}`, `{"preset":"search"}`, `{"preset":"github","token":"saved-pat-unique"}`} {
		out := consolePost(h, "/mcp/add", body)
		if out.Code != 200 || strings.Contains(out.Body.String(), "saved-pat-unique") {
			t.Fatal("preset add failed or disclosed credentials", out.Code)
		}
	}
	servers, invalid, err := config.LoadMCP(path)
	if err != nil || len(invalid) != 0 || len(servers) != 3 {
		t.Fatal("preset file invalid")
	}
	want := map[string]config.MCPServer{
		"fetch":  {Command: []string{"uvx", "mcp-server-fetch"}, Tools: []string{"fetch"}},
		"search": {Command: []string{"uvx", "duckduckgo-mcp-server"}, Tools: []string{"search", "fetch_content"}},
		"github": {URL: "https://api.githubcopilot.com/mcp/", Token: "saved-pat-unique"},
	}
	if !reflect.DeepEqual(servers, want) {
		t.Fatal("preset definitions differ")
	}
	rows := mcpRows(t, h)
	if len(rows) != 3 || rows[1]["token_configured"] != true || rows[1]["kind"] != "url" {
		t.Fatal("preset public list differs")
	}
	checkMCPAddRejected(t, h, path)
}

func checkMCPAddRejected(t *testing.T, h http.Handler, path string) {
	before := mcpBytes(t, path)
	for _, body := range []string{`{"preset":"github"}`, `{"name":"BAD","command":"uvx x"}`, `{"name":"both","command":"uvx x","url":"https://example.com"}`, `{"name":"http","url":"http://example.com"}`, `{"name":"empty","command":"  "}`, `{"preset":"other"}`, `{"preset":"fetch","name":"x"}`, `{"name":"x","command":[]}`, `{"name":"x","command":"x","extra":"saved-pat-unique"}`} {
		if out := consolePost(h, "/mcp/add", body); out.Code != 400 || strings.Contains(out.Body.String(), "saved-pat-unique") {
			t.Fatal("invalid input accepted or disclosed", out.Code)
		}
		if !bytes.Equal(before, mcpBytes(t, path)) {
			t.Fatal("invalid add changed file")
		}
	}
	if out := consolePost(h, "/mcp/add", `{"preset":"fetch"}`); out.Code != 409 {
		t.Fatal("duplicate status", out.Code)
	}
	if !bytes.Equal(before, mcpBytes(t, path)) {
		t.Fatal("duplicate changed file")
	}
	for _, route := range []string{"/mcp/add", "/mcp/delete"} {
		req := httptest.NewRequest("POST", "http://localhost:1234"+route, strings.NewReader(`{"name":"fetch"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://foreign.invalid")
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		if out.Code != 403 || !bytes.Equal(before, mcpBytes(t, path)) {
			t.Fatal("foreign Origin changed MCP file", out.Code)
		}
	}
}

func TestConsoleMCPDelete(t *testing.T) {
	dir, _, _, h := writeConsole(t)
	path := mcpFile(t, dir, `{"servers":{"first":{"command":["a"]},"keep":{"url":"https://example.com/mcp","token":"saved-pat-unique","env":{"KEY":"saved-env-unique"}}}}`)
	if out := consolePost(h, "/mcp/delete", `{"name":"first"}`); out.Code != 200 {
		t.Fatal(out.Code)
	}
	servers, invalid, err := config.LoadMCP(path)
	if err != nil || len(invalid) != 0 || len(servers) != 1 || servers["keep"].Token != "saved-pat-unique" || servers["keep"].Env["KEY"] != "saved-env-unique" {
		t.Fatal("delete lost another server or credential")
	}
	rows := mcpRows(t, h)
	if len(rows) != 1 || rows[0]["token_configured"] != true || rows[0]["env_configured"] != true {
		t.Fatal("credential presence missing")
	}
}

func TestConsoleMCPDamaged(t *testing.T) {
	dir, _, _, h := writeConsole(t)
	path := filepath.Join(dir, ".theora", "config", "mcp.json")
	for _, raw := range []string{`{"servers":{"good":{"command":["a"],"token":"saved-pat-unique"},"bad":{"url":"http://example.com","token":"saved-env-unique"}}}`, `{"servers":`} {
		mcpFile(t, dir, raw)
		for _, request := range [][2]string{{"/mcp/add", `{"preset":"fetch"}`}, {"/mcp/delete", `{"name":"good"}`}} {
			out := consolePost(h, request[0], request[1])
			if out.Code != 409 || !bytes.Equal([]byte(raw), mcpBytes(t, path)) {
				t.Fatal("damaged settings were changed", out.Code)
			}
			if strings.Contains(out.Body.String(), "saved-pat-unique") || strings.Contains(out.Body.String(), "saved-env-unique") {
				t.Fatal("error disclosed credentials")
			}
			if strings.Contains(raw, `"bad"`) && !strings.Contains(out.Body.String(), "mcp.json에 고칠 서버가 있습니다: bad") {
				t.Fatal("invalid server not identified")
			}
		}
	}
}

func TestConsoleMCPCredentialSnapshot(t *testing.T) {
	dir := t.TempDir()
	known := map[string]config.MCPServer{"old": {Token: "saved-pat-unique", Env: map[string]string{"KEY": "saved-env-unique"}}}
	// A concurrent add/delete may replace the file after LoadMCP. Always mask
	// credentials from the snapshot used to build the public rows as well.
	clean := consoleMCPMask(dir, known)
	if clean("saved-pat-unique saved-env-unique") != "[redacted] [redacted]" {
		t.Fatal("credential snapshot was not masked")
	}
}

func TestConsoleMCPInvalidSecrets(t *testing.T) {
	dir, _, _, h := writeConsole(t)
	path := mcpFile(t, dir, `{"servers":{"saved-pat-unique":{"command":7,"token":"saved-pat-unique","env":{"NUM":3,"KEY":"saved-env-unique"}},"saved-env-unique":{"command":[]}}}`)
	mcpRows(t, h)
	before := mcpBytes(t, path)
	for _, route := range []string{"/mcp/add", "/mcp/delete"} {
		out := consolePost(h, route, `{"name":"x"}`)
		if out.Code != 409 || !bytes.Equal(before, mcpBytes(t, path)) {
			t.Fatal("invalid settings were changed")
		}
		for _, secret := range []string{"saved-pat-unique", "saved-env-unique"} {
			if strings.Contains(out.Body.String(), secret) {
				t.Fatal("invalid server error disclosed a credential")
			}
		}
	}
}

func seedConsoleMCP(t *testing.T, dir string) {
	mcpFile(t, dir, `{"servers":{"online":{"command":["runner","saved-env-unique"],"tools":["look"],"env":{"KEY":"saved-env-unique"}},"broken":{"url":"https://example.com/mcp","token":"saved-pat-unique"},"waiting":{"command":["runner"]}}}`)
	raw := `{"at":"2026-10-18T00:00:00Z","servers":{"online":{"state":"connected","tools":7},"broken":{"state":"error","tools":0,"error":"connection failed saved-pat-unique saved-env-unique <img src=x>"}}}`
	if err := os.WriteFile(filepath.Join(dir, ".theora", "data", "mcp-status.json"), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestConsoleMCPStatus(t *testing.T) {
	dir, _, _, h := writeConsole(t)
	seedConsoleMCP(t, dir)
	rows := mcpRows(t, h)
	if len(rows) != 3 || rows[0]["state"] != "error" || rows[1]["state"] != "connected" || rows[1]["tool_count"] != float64(7) || rows[2]["state"] != "pending" {
		t.Fatal("status not joined")
	}
	if !strings.Contains(rows[0]["error"].(string), "[redacted]") {
		t.Fatal("status not masked")
	}
	path := filepath.Join(dir, ".theora", "data", "mcp-status.json")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	for _, corrupt := range []bool{false, true} {
		if corrupt {
			if err := os.WriteFile(path, []byte(`{"servers":{"online":{"state":"connected","tools":7}},`), 0600); err != nil {
				t.Fatal(err)
			}
		}
		for _, row := range mcpRows(t, h) {
			if row["state"] != "pending" {
				t.Fatal("unreadable status is not pending")
			}
		}
	}
}

func TestConsoleMCPDirect(t *testing.T) {
	dir, _, _, h := writeConsole(t)
	for _, body := range []string{`{"name":"local","command":"  runner   --flag value  "}`, `{"name":"remote","url":"https://example.com/mcp","token":"saved-pat-unique"}`} {
		if out := consolePost(h, "/mcp/add", body); out.Code != 200 {
			t.Fatal("direct add failed", out.Code)
		}
	}
	servers, _, err := config.LoadMCP(filepath.Join(dir, ".theora", "config", "mcp.json"))
	if err != nil || !reflect.DeepEqual(servers["local"].Command, []string{"runner", "--flag", "value"}) || servers["remote"].Token != "saved-pat-unique" {
		t.Fatal("direct settings differ")
	}
	mcpRows(t, h)
	before := mcpBytes(t, filepath.Join(dir, ".theora", "config", "mcp.json"))
	for _, request := range [][2]string{{"/mcp/delete", `{}`}, {"/mcp/delete", `{"name":1}`}, {"/mcp/delete", `{"name":"local","token":"saved-pat-unique"}`}} {
		if out := consolePost(h, request[0], request[1]); out.Code != 400 || strings.Contains(out.Body.String(), "saved-pat-unique") {
			t.Fatal("invalid delete accepted or disclosed")
		}
	}
	if !bytes.Equal(before, mcpBytes(t, filepath.Join(dir, ".theora", "config", "mcp.json"))) {
		t.Fatal("invalid delete changed file")
	}
}

func TestConsoleMCPDOM(t *testing.T) {
	dir, _, _, h := writeConsole(t)
	seedConsoleMCP(t, dir)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { r.Host = "localhost:1234"; h.ServeHTTP(w, r) }))
	defer server.Close()
	cmd := exec.Command("node", "console_mcp_test.mjs", server.URL)
	cmd.Dir = consoleModuleDir(t, "console_mcp_test.mjs", "console_project_route_test.mjs")
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatal(err)
	}
}
