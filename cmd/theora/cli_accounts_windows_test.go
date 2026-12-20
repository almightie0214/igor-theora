package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Observe the policy received by the launcher child. Stop before starting a
// worker; TestSRTClaudeCLIShell separately exercises actual file access.
func TestCLIAccountShellDenyRead(t *testing.T) {
	t.Parallel()
	searchPath := fakeRuntime(t, supportedRuntime(t), `
initialize(config) { throw new Error('denyRead=' + JSON.stringify(config.filesystem.denyRead)) }`)
	if err := installAgents(); err != nil {
		t.Fatal(err)
	}
	c := sandboxConsole(t, "PATH="+fixtureDir+";"+strings.TrimPrefix(searchPath, "PATH="))
	for _, provider := range []string{codexID, codexID, claudeID} {
		c.call("POST", "/api/accounts", wire{"provider": provider}, 200)
	}
	accounts := []string{codexHome(c.profile, codexID), codexHome(c.profile, codexID+"-2"), claudeHome(c.profile, claudeID)}
	work := filepath.Join(c.repo, "note.txt")
	testdir.Write(t, work, "ordinary file")
	c.mode = "auto"
	c.sandboxOpen()
	c.sandboxSend("Start", testdir.CallReply("shell", "command", "echo probe"))
	result := c.sandboxResult("Start")
	_, policy, ok := strings.Cut(result, "denyRead=")
	var roots []string
	if !ok || json.NewDecoder(strings.NewReader(policy)).Decode(&roots) != nil {
		t.Fatalf("missing launcher policy: %s", result)
	}
	check := func(path, contents string, wantDenied bool) {
		t.Helper()
		if data, err := os.ReadFile(path); err != nil || string(data) != contents {
			t.Fatalf("missing or unexpected fixture %s: %v", path, err)
		}
		denied := false
		for _, root := range roots {
			if rel, err := filepath.Rel(root, path); err == nil && filepath.IsLocal(rel) {
				denied = true
				break
			}
		}
		if denied != wantDenied {
			t.Errorf("%s: want denied=%t, denyRead=%q", path, wantDenied, roots)
		}
	}
	for _, dir := range accounts {
		check(filepath.Join(dir, "fixture-login"), filepath.Base(dir), true)
	}
	check(work, "ordinary file", false)
}
