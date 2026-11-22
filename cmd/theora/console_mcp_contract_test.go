package main

import (
	"bytes"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/config"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
)

func caseConsoleMCPAddPreset(t *testing.T) {
	testHome(t)
	_, _, _, h := writeConsole(t)
	if rows := mcpRows(t, h); len(rows) != 0 {
		t.Fatal("missing file is not empty")
	}
	path := secretsFileIn("mcp.json")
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

func caseConsoleMCPDirect(t *testing.T) {
	testHome(t)
	_, _, _, h := writeConsole(t)
	out := consolePost(h, "/mcp/add", `{"name":"language","command":"runner --workspace {worktree}","url":"","token":"direct-token-private","tools":"definition \t references  diagnostics hover"}`)
	if out.Code != 200 || strings.Contains(out.Body.String(), "direct-token-private") {
		t.Fatalf("direct command add = %d %s", out.Code, out.Body)
	}
	servers, invalid, err := config.LoadMCP(secretsFileIn("mcp.json"))
	want := config.MCPServer{Command: []string{"runner", "--workspace", "{worktree}"}, Token: "direct-token-private", Tools: []string{"definition", "references", "diagnostics", "hover"}}
	if err != nil || len(invalid) != 0 || !reflect.DeepEqual(servers["language"], want) {
		t.Fatalf("direct add = %+v, invalid=%v, err=%v", servers, invalid, err)
	}
	out = consolePost(h, "/mcp/add", `{"name":"remote","url":"https://example.invalid/mcp","tools":"list  inspect"}`)
	servers, invalid, err = config.LoadMCP(secretsFileIn("mcp.json"))
	if out.Code != 200 || err != nil || len(invalid) != 0 || !reflect.DeepEqual(servers["remote"], config.MCPServer{URL: "https://example.invalid/mcp", Tools: []string{"list", "inspect"}}) {
		t.Fatalf("direct URL add = %+v, status=%d, invalid=%v, err=%v", servers, out.Code, invalid, err)
	}
}

func caseConsoleMCPCredentialSnapshot(t *testing.T) {
	testHome(t)
	dir := t.TempDir()
	known := map[string]config.MCPServer{"old": {Token: "saved-pat-unique", Env: map[string]string{"KEY": "saved-env-unique"}}}

	clean := consoleMCPMask(dir, known)
	if clean("saved-pat-unique saved-env-unique") != "[redacted] [redacted]" {
		t.Fatal("credential snapshot was not masked")
	}
}

func caseConsoleMCPDamaged(t *testing.T) {
	testHome(t)
	dir, _, _, h := writeConsole(t)
	path := secretsFileIn("mcp.json")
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

func checkMCPAddRejected(t *testing.T, h http.Handler, path string) {
	before := mcpBytes(t, path)
	for _, body := range []string{`{"preset":"github"}`, `{"name":"BAD","command":"uvx x"}`, `{"name":"both","command":"uvx x","url":"https://example.com"}`, `{"name":"http","url":"http://example.com"}`, `{"name":"empty","command":"  "}`, `{"preset":"other"}`, `{"preset":"fetch","name":"x"}`, `{"preset":"fetch","tools":"other"}`, `{"name":"x","command":"x","tools":[]}`, `{"name":"x","command":[]}`, `{"name":"x","command":"x","extra":"saved-pat-unique"}`} {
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

func mcpBytes(t *testing.T, path string) []byte {
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func mcpFile(t *testing.T, project, raw string) string {
	path := secretsFileIn("mcp.json")
	writeTestFile(t, path, raw)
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
