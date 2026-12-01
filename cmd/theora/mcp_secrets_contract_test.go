package main

import (
	"os"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
)

func TestMCPSecrets(t *testing.T) {
	t.Run("MCP writes and ignores old settings", checkMCPSecrets)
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
