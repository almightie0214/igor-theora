package main_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/internal/testdir"
)

// chatConfig gives the test profile a fixture API key and configures the assistant and required task roles.
func chatConfig(t *testing.T, home, profile string) {
	t.Helper()
	const target = `[{"provider":"codex","model":"chat","effort":"low","context_window":100000}]`
	testdir.Write(t, filepath.Join(home, "config", "theora.json"), fmt.Sprintf(`{"roles":{"orchestrator":%[1]s,"implementer":%[1]s,"reviewer":%[1]s,"assistant":%[1]s}}`, target))
	testdir.Write(t, filepath.Join(profile, ".theora", "secrets", "codex-auth.json"), `{"provider":"codex","api_key":"fixture"}`)
}

// prepareChatRepo commits the shared project contract once before a test copies the repository.
var prepareChatRepo = sync.OnceValue(func() error {
	return testdir.Seed(filepath.Join(fixtureDir, "seed"), map[string]string{
		"CLAUDE.md":        "Check the project files.",
		"theora.gate.json": `{"checks":[{"run":"echo ready"}]}`,
	})

})

// chatRepo copies the seeded project into a private temporary directory for one test.
func chatRepo(t *testing.T) string {
	t.Helper()
	if err := prepareChatRepo(); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(testdir.New(t), "project")
	if err := os.CopyFS(repo, os.DirFS(filepath.Join(fixtureDir, "seed"))); err != nil {
		t.Fatal(err)
	}
	return repo
}

// createConversation opens a conversation with its first message and returns its detail endpoint.
func (c *testConsole) createConversation(repo, text string) string {
	c.t.Helper()
	var created struct{ ID string }
	data := c.call("POST", "/api/conversations", map[string]string{"repo": repo, "text": text}, 200)
	if err := json.Unmarshal(data, &created); err != nil || created.ID == "" {
		c.t.Fatalf("create conversation: %s: %v", data, err)
	}
	return "/api/conversations/" + created.ID
}
