package main_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 61: saving a role's model order selects its first target on the next run and rejects an empty required role.
func TestSRTAccountRoleModelOrder(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := configuredHome(t)
	model := testdir.ModelServer(t, func(_ *http.Request, req codex.Request) (codex.Response, error) {
		if req.Model != "chat" {
			return testdir.CallReply("result", "found", true, "title", req.Model), nil
		}
		for _, item := range req.Items {
			if item.Kind == "function_call_output" {
				for _, name := range []string{"reader-a", "reader-b"} {
					if strings.Contains(item.Output, name) {
						return testdir.Text(name), nil
					}
				}
				return testdir.Text("No reader result: " + item.Output), nil
			}
		}
		return testdir.CallReply("web_search", "query", "library hours", "question", "When does the library open?"), nil
	})
	repo := projectRepo(t)
	c := startConsole(t, home, profile, model)
	events := c.events(t.Context(), "")
	roles := allRoles(modelTarget("codex", "chat"))
	a, b := modelTarget("codex", "reader-a"), modelTarget("codex", "reader-b")
	for _, order := range [][]config.Target{{a, b}, {b, a}} {
		roles.Reader = order
		c.call("PUT", "/api/settings/roles", map[string]any{"roles": roles}, 200)
		path := c.createConversation(repo, "Look up the library hours.")
		c.waitReply(events, path, order[0].Model)
	}
	roles.Orchestrator = []config.Target{}
	c.call("PUT", "/api/settings/roles", map[string]any{"roles": roles}, 400)
}

// Behavior 62: selecting a conversation model sends the next message to that model.
func TestSRTAccountConversationModel(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := configuredHome(t)
	roles := allRoles(modelTarget("codex", "chat"))
	roles.Implementer = []config.Target{modelTarget("codex", "other")}
	writeSettings(t, home, roles)
	const question = "Which model received this message?"
	model := testdir.ModelServer(t, func(_ *http.Request, req codex.Request) (codex.Response, error) {
		if testdir.HasMessage(req, "user", question) {
			return testdir.Text("Received by " + req.Model), nil
		}
		return testdir.Text("Hello from " + req.Model), nil
	})
	repo := projectRepo(t)
	c := startConsole(t, home, profile, model)
	events := c.events(t.Context(), "")
	path := c.createConversation(repo, "Hello")
	c.waitReply(events, path, "Hello from chat")
	c.call("PUT", path+"/model", config.Target{Provider: "codex", Model: "other", Effort: "low"}, 200)
	c.sendMessage(path, question)
	c.waitReply(events, path, "Received by other")
}
