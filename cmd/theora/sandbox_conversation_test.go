package main_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type sandboxChat struct {
	*testConsole
	home, profile, repo, path string
	eventsCh                  <-chan consoleEvent
}

// The provider relays the tool's actual output in its reply to each request.
func sandboxConsole(t *testing.T, actions map[string]func(codex.Request) codex.Item) *sandboxChat {
	t.Helper()
	model := testdir.ModelServer(t, func(_ *http.Request, q codex.Request) (codex.Response, error) {
		reply := "Ready."
		subject := ""
		var result *string
		for _, item := range slices.Backward(q.Items) {
			if result == nil && item.Kind == "function_call_output" {
				result = &item.Output
			}
			if act, ok := actions[item.Text]; ok && item.Role == "user" {
				subject = item.Text
				if result == nil {
					return testdir.TaskReply(act(q)), nil
				}
				reply = *result
				break
			}
		}
		return testdir.TaskReply(codex.Item{Kind: "message", Role: "assistant", Text: subject + " " + reply}), nil
	})
	home, profile := testdir.Home(t)
	chatConfig(t, home, profile)
	repo := chatRepo(t)
	c := startConsole(t, home, profile, model)
	return &sandboxChat{testConsole: c, home: home, profile: profile, repo: repo, eventsCh: c.events(t.Context(), "")}
}

func sandboxCall(name string, fields ...any) func(codex.Request) codex.Item {
	return func(codex.Request) codex.Item { return testdir.TaskCall(name, fields...) }
}

func (c *sandboxChat) sandboxOpen() {
	c.t.Helper()
	c.path = c.createConversation(c.repo, "Hello")
	c.sandboxWait("conversation ready", func(v conversation.View) bool { return v.Status == "idle" })
}

func (c *sandboxChat) sandboxWait(what string, check func(conversation.View) bool) {
	c.t.Helper()
	waitConsole(c.t, c.eventsCh, what, func() bool {
		var v conversation.View
		c.get(c.path, &v)
		if v.Status == "error" {
			c.t.Fatal(v.Error)
		}
		return check(v)
	})
}

func (c *sandboxChat) sandboxSend(word string) {
	c.t.Helper()
	c.call("POST", c.path+"/messages", map[string]string{"text": word}, 200)
}

func (c *sandboxChat) sandboxReply(word string) string {
	c.t.Helper()
	var result string
	c.sandboxWait("reply to "+word, func(v conversation.View) bool {
		for _, item := range v.Items {
			if text, ok := strings.CutPrefix(item.Text, word+" "); ok && item.Kind == "assistant" {
				result = text
				return true
			}
		}
		if v.Pending != nil {
			c.t.Fatalf("%s needs permission: %s %s", word, v.Pending.Target, v.Pending.Reason)
		}
		return false
	})
	return result
}

func (c *sandboxChat) sandboxPending() conversation.Pending {
	c.t.Helper()
	var pending conversation.Pending
	c.sandboxWait("permission question", func(v conversation.View) bool {
		if v.Pending == nil {
			return false
		}
		pending = *v.Pending
		return true
	})
	return pending
}

func (c *sandboxChat) sandboxAnswer(p conversation.Pending, decision string) {
	c.t.Helper()
	c.call("POST", fmt.Sprintf("%s/permissions/%s", c.path, p.ID), map[string]string{"decision": decision}, 200)
}
