package main_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type sandboxChat struct {
	*testConsole
	home, profile, repo, path string
	mode                      string
	eventsCh                  <-chan consoleEvent
	provider                  chatProvider
}

func sandboxConsole(t *testing.T, env ...string) *sandboxChat {
	t.Helper()
	return actionConsole(t, nil, env...)
}

func (c *sandboxChat) sandboxOpen() {
	c.t.Helper()
	c.path = c.createConversationWithMode(c.repo, "Hello", c.mode)
	s := chatSession{testConsole: c.testConsole, events: c.eventsCh, path: c.path}
	s.chatReady(c.provider)
}

func (c *sandboxChat) sandboxSend(word string, response codex.Response) {
	c.t.Helper()
	c.sendMessage(c.path, word)
	receive(c.t, c.provider, c.eventsCh, word).reply <- response
}

func (c *sandboxChat) sandboxWait(what string, check func(conversation.View) bool) {
	c.t.Helper()
	waitConsole(c.t, c.eventsCh, what, func() bool {
		v := c.view(c.path)
		return check(v)
	})
}

func (c *sandboxChat) sandboxResult(word string) string {
	c.t.Helper()
	for {
		if p := c.view(c.path).Pending; p != nil {
			c.t.Fatalf("%s needs permission: %s %s", word, p.Target, p.Reason)
		}
		select {
		case req := <-c.provider:
			out := testdir.ToolOutput(req.input, "")
			req.reply <- testdir.Text(word + " finished.")
			s := chatSession{testConsole: c.testConsole, events: c.eventsCh, path: c.path}
			s.chatFinish(word)
			return out
		case _, ok := <-c.eventsCh:
			if !ok {
				c.t.Fatalf("event stream closed while waiting for tool result for %s", word)
			}
		case <-time.After(30 * time.Second):
			c.t.Fatalf("no progress waiting for tool result for %s", word)
		}
	}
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
	c.call("POST", fmt.Sprintf("%s/asks/%s", c.path, p.ID), map[string]string{"decision": decision}, 200)
}
