package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
)

func TestMCPPushSecrets(t *testing.T) {
	t.Run("MCP writes and ignores old settings", checkMCPSecrets)
	t.Run("push keys and delivery state", checkPushSecrets)
}

func checkMCPSecrets(t *testing.T) {
	testHome(t)
	_, _, _, h := writeConsole(t)
	old := settingsFileIn("mcp.json")
	writeTestFile(t, old, `{"servers":{"old":{"command":["unused-runner"]}}}`)
	before := readFileString(t, old)
	if rows := mcpRows(t, h); len(rows) != 0 {
		t.Fatal("read MCP server from settings", rows)
	}
	if out := consolePost(h, "/mcp/add", `{"preset":"fetch"}`); out.Code != 200 {
		t.Fatal(out.Code, out.Body)
	}
	servers, invalid, err := config.LoadMCP(secretsFileIn("mcp.json"))
	if err != nil || len(invalid) != 0 || len(servers) != 1 || len(servers["fetch"].Command) == 0 {
		t.Fatal("MCP add did not write only the secrets server", servers, invalid, err)
	}
	assertPrivateFile(t, secretsFileIn("mcp.json"))
	if readFileString(t, old) != before {
		t.Fatal("MCP write changed the old settings file")
	}
	designOK(t, os.Remove(old))
	if out := consolePost(h, "/mcp/delete", `{"name":"fetch"}`); out.Code != 200 {
		t.Fatal(out.Code, out.Body)
	}
	servers, invalid, err = config.LoadMCP(secretsFileIn("mcp.json"))
	if err != nil || len(invalid) != 0 || len(servers) != 0 || len(mcpRows(t, h)) != 0 {
		t.Fatal("MCP delete did not update secrets", servers, invalid, err)
	}
	assertFileAbsent(t, old)
}

func checkPushSecrets(t *testing.T) {
	for _, oldOnly := range []bool{false, true} {
		t.Run(map[bool]string{false: "fresh", true: "old key ignored"}[oldOnly], func(t *testing.T) {
			home := t.TempDir()
			p := newPushStore(home)
			old := filepath.Join(home, "config", "push.json")
			var oldKey, before string
			if oldOnly {
				c, _, err := p.config()
				designOK(t, err)
				oldKey = c.Key
				designOK(t, pushWrite(old, c))
				before = readFileString(t, old)
				fresh, _, err := p.config()
				if err != nil || fresh.Key == "" || fresh.Key == oldKey {
					t.Fatal("push config read the old key", err)
				}
			}
			row, code, err := p.status("https://one.ts.net", "")
			if err != nil || code != 200 || row["public_key"] == "" {
				t.Fatal("push status did not create a key", row, code, err)
			}
			path := filepath.Join(config.SecretsIn(home), "push.json")
			assertPrivateFile(t, path)
			var saved pushConfig
			exists, err := pushRead(path, &saved)
			if err != nil || !exists || saved.Key == "" || saved.Key == oldKey {
				t.Fatal("push key not persisted in secrets", exists, err)
			}
			if oldOnly {
				if readFileString(t, old) != before {
					t.Fatal("push status changed the old key file")
				}
			} else {
				assertFileAbsent(t, old)
			}
			checkPushSecretsData(t, p, path)
		})
	}
}

func checkPushSecretsData(t *testing.T, p *pushStore, keyPath string) {
	t.Helper()
	designOK(t, p.recordNotices([]pushNotice{{Key: "sent-notice", Baseline: true}}))
	dataPath := filepath.Join(p.home, "data", "push.json")
	var data pushData
	exists, err := pushRead(dataPath, &data)
	if err != nil || !exists || !data.Keys["\x00sent-notice"] {
		t.Fatal("push delivery state moved out of data", data, err)
	}
	if readFileString(t, keyPath) == readFileString(t, dataPath) {
		t.Fatal("push keys and delivery state are not separated")
	}
}
