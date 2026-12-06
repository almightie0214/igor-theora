package config_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestMCPSettings(t *testing.T) {
	testdir.Home(t)
	dir, err := config.SecretsDir()
	if err != nil {
		t.Fatal(err)
	}
	if valid, invalid := config.LoadMCP(); len(valid)+len(invalid) != 0 {
		t.Fatal("missing settings", valid, invalid)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	doc := `{"servers":{
        "local":{"command":["example","arg"],"env":{"MODE":"test"},"tools":["lookup"]},
        "remote":{"url":"https://example.org/mcp","token":"bearer"},
        "both":{"command":["example"],"url":"https://example.org"},
        "neither":{}, "http":{"url":"http://example.org"}, "user":{"url":"https://private-fixture@example.org"},
        "private-fixture-invalid-name":{"command":["example"]}, "field":{"command":"private-fixture"}
    }}`
	if err := os.WriteFile(filepath.Join(dir, "mcp.json"), []byte(doc), 0600); err != nil {
		t.Fatal(err)
	}
	valid, invalid := config.LoadMCP()
	if len(valid) != 2 || valid["local"].Env["MODE"] != "test" || valid["remote"].Token != "bearer" || len(invalid) != 6 || strings.Contains(fmt.Sprint(invalid), "private-fixture") {
		t.Fatalf("settings %v, errors %v", valid, invalid)
	}
}
