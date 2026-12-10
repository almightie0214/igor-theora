package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// configureModel gives the test profile a fixture API key and configures the assistant and required task roles.
func configureModel(t *testing.T, home, profile string) {
	t.Helper()
	writeSettings(t, home, allRoles(modelTarget("codex", "chat")))
	testdir.Write(t, filepath.Join(profile, ".theora", "secrets", "codex-auth.json"), `{"provider":"codex","api_key":"fixture"}`)
}

// prepareProjectRepo commits the shared project contract once before a test copies the repository.
var prepareProjectRepo = sync.OnceValue(func() error {
	return testdir.Seed(filepath.Join(fixtureDir, "seed"), map[string]string{
		"CLAUDE.md":        "Check the project files.",
		"theora.gate.json": `{"checks":[{"run":"echo ready"}]}`,
	})
})

// projectRepo copies the seeded project into a private temporary directory for one test.
func projectRepo(t *testing.T) string {
	t.Helper()
	if err := prepareProjectRepo(); err != nil {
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
	return c.createConversationWithMode(repo, text, "")
}

func (c *testConsole) createConversationWithMode(repo, text, mode string) string {
	c.t.Helper()
	var created struct{ ID string }
	word := map[string]string{"repo": repo, "text": text}
	if mode != "" {
		word["mode"] = mode
	}
	data := c.call("POST", "/api/conversations", word, 200)
	if err := json.Unmarshal(data, &created); err != nil || created.ID == "" {
		c.t.Fatalf("create conversation: %s: %v", data, err)
	}
	return "/api/conversations/" + created.ID
}

func modelTarget(provider, model string) config.Target {
	return config.Target{Provider: provider, Model: model, Effort: "low", ContextWindow: 100000}
}

func writeSettings(t *testing.T, home string, roles config.Roles) {
	t.Helper()
	testdir.WriteJSON(t, filepath.Join(home, "config", "theora.json"), map[string]any{"roles": roles})
}

func allRoles(target config.Target) config.Roles {
	planner, author, review := target, target, target
	planner.Model, author.Model, review.Model = "planner", "author", "review"
	return config.Roles{
		Orchestrator: []config.Target{planner}, Implementer: []config.Target{author},
		Reviewer: []config.Target{review}, Assistant: []config.Target{target},
	}
}

func configuredHome(t *testing.T) (string, string) {
	t.Helper()
	home, profile := testdir.Home(t)
	configureModel(t, home, profile)
	return home, profile
}

func (c *testConsole) view(path string) conversation.View {
	c.t.Helper()
	var v conversation.View
	c.get(path, &v)
	if v.Status == "error" {
		c.t.Fatal(v.Error)
	}
	return v
}

func (c *testConsole) sendMessage(path, text string) {
	c.t.Helper()
	c.call("POST", path+"/messages", map[string]string{"text": text}, 200)
}

func (c *testConsole) waitReply(events <-chan consoleEvent, path, answer string) {
	c.t.Helper()
	waitConsole(c.t, events, answer, func() bool {
		view := c.view(path)
		if view.Status != "idle" {
			return false
		}
		for _, item := range view.Items {
			if item.Kind == "assistant" && item.Text == answer {
				return true
			}
		}
		return false
	})
}
