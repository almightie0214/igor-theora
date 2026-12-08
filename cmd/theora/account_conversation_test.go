package main_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func accountWaitReply(t *testing.T, c *testConsole, events <-chan consoleEvent, path, answer string) {
	t.Helper()
	waitConsole(t, events, answer, func() bool {
		var view conversation.View
		c.get(path, &view)
		if view.Status == "error" {
			t.Fatal(view.Error)
		}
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

// Behavior 61: saving a role's model order selects its first target on the next run and rejects an empty required role.
func TestAccountRoleModelOrder(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	chatConfig(t, home, profile)
	model := testdir.ModelServer(t, func(_ *http.Request, req codex.Request) (codex.Response, error) {
		if req.Model != "chat" {
			return testdir.TaskReply(testdir.TaskCall("result", "found", true, "title", req.Model)), nil
		}
		for _, item := range req.Items {
			if item.Kind == "function_call_output" {
				for _, name := range []string{"reader-a", "reader-b"} {
					if strings.Contains(item.Output, name) {
						return accountText(name), nil
					}
				}
				return accountText("No reader result: " + item.Output), nil
			}
		}
		return testdir.TaskReply(testdir.TaskCall("web_search", "query", "library hours", "question", "When does the library open?")), nil
	})
	repo := chatRepo(t)
	c := startConsole(t, home, profile, model)
	roles := accountRoles(accountTarget("codex", "chat"))
	a, b := accountTarget("codex", "reader-a"), accountTarget("codex", "reader-b")
	for _, order := range [][]config.Target{{a, b}, {b, a}} {
		roles.Reader = order
		c.call("PUT", "/api/settings/roles", map[string]any{"roles": roles}, 200)
		c.stop()
		c = startConsole(t, home, profile, model)
		events := c.events(t.Context(), "")
		path := c.createConversation(repo, "Look up the library hours.")
		accountWaitReply(t, c, events, path, order[0].Model)
	}
	roles.Orchestrator = []config.Target{}
	c.call("PUT", "/api/settings/roles", map[string]any{"roles": roles}, 400)
}

// Behavior 62: selecting a conversation model sends the next message to that model.
func TestAccountConversationModel(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	chatConfig(t, home, profile)
	roles := accountRoles(accountTarget("codex", "chat"))
	roles.Implementer = []config.Target{accountTarget("codex", "other")}
	accountSettings(t, home, roles)
	const question = "Which model received this message?"
	model := testdir.ModelServer(t, func(_ *http.Request, req codex.Request) (codex.Response, error) {
		for _, item := range req.Items {
			if item.Role == "user" && item.Text == question {
				return accountText("Received by " + req.Model), nil
			}
		}
		return accountText("Hello from " + req.Model), nil
	})
	repo := chatRepo(t)
	c := startConsole(t, home, profile, model)
	events := c.events(t.Context(), "")
	path := c.createConversation(repo, "Hello")
	accountWaitReply(t, c, events, path, "Hello from chat")
	c.call("PUT", path+"/model", config.Target{Provider: "codex", Model: "other", Effort: "low"}, 200)
	c.call("POST", path+"/messages", map[string]string{"text": question}, 200)
	accountWaitReply(t, c, events, path, "Received by other")
}
