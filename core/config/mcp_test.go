package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadMCP(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "mcp.json")
	servers, errs, err := LoadMCP(path)
	if err != nil || len(servers) != 0 || len(errs) != 0 {
		t.Fatal(servers, errs, err)
	}
	data := `{"servers":{
 "cmd":{"command":["uvx","mcp-server-fetch"],"env":{"KEY":"env-secret"},"tools":["fetch"]},
 "remote":{"url":"https://example.com/mcp","token":"token-secret"},
 "Bad":{"command":["uvx"],"token":"token-secret"},
 "both":{"command":["uvx"],"url":"https://example.com","env":{"KEY":"env-secret"}},
 "http":{"url":"http://example.com/token-secret"},
 "empty":{"command":[]},
 "blank":{"command":[""]},
 "shape":{"command":42,"token":"token-secret"},
 "null":null}}
 `
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	servers, errs, err = LoadMCP(path)
	if err != nil || len(servers) != 2 || len(errs) != 7 {
		t.Fatal(servers, errs, err)
	}
	if servers["cmd"].Env["KEY"] != "env-secret" || servers["remote"].Token != "token-secret" || servers["cmd"].Tools[0] != "fetch" {
		t.Fatal(servers)
	}
	for _, name := range []string{"Bad", "both", "http", "empty", "blank", "shape", "null"} {
		if errs[name] == "" || strings.Contains(errs[name], "token-secret") || strings.Contains(errs[name], "env-secret") {
			t.Fatal(name, errs[name])
		}
	}
}

func TestLoadMCPFileErrors(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "mcp.json")
	for _, data := range []string{`{"servers":`, `{"servers":42}`, `null`, `[]`} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		servers, errs, err := LoadMCP(path)
		if err == nil || len(servers) != 0 || len(errs) != 0 {
			t.Fatal(data, servers, errs, err)
		}
	}
}

func TestValidateMCPServer(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"", "UPPER", "with_space", strings.Repeat("a", 17)} {
		if ValidateMCPServer(name, MCPServer{Command: []string{"ok"}}) == nil {
			t.Fatal(name)
		}
	}
	for _, url := range []string{"https:", "https:///path", "https://user:secret@example.com", "ftp://example.com", "://secret"} {
		if err := ValidateMCPServer("srv", MCPServer{URL: url}); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal(url, err)
		}
	}
}
