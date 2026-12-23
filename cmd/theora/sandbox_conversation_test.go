package main_test

import (
	"context"
	"fmt"
	"strings"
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
	eventsCh                  consoleEvents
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
		ctx, cancel := testdir.IdleContext[struct{}](c.t.Context(), nil, 30*time.Second, c.activity)
		select {
		case req := <-c.provider:
			cancel()
			out := testdir.ToolOutput(req.input, "")
			req.reply <- testdir.Text(word + " finished.")
			s := chatSession{testConsole: c.testConsole, events: c.eventsCh, path: c.path}
			s.chatFinish(word)
			return out
		case _, ok := <-c.eventsCh.stream:
			cancel()
			if !ok {
				c.t.Fatalf("event stream closed while waiting for tool result for %s", word)
			}
		case <-ctx.Done():
			cancel()
			c.t.Fatalf("waiting for tool result for %s: %v", word, context.Cause(ctx))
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

// sandboxChange checks that the card shows the one line the call would add, before anything is written.
func (c *sandboxChat) sandboxChange(p conversation.Pending, deleted int, patch string) {
	c.t.Helper()
	if p.Change == nil || p.Change.Added != 1 || p.Change.Deleted != deleted || !strings.Contains(p.Change.Patch, patch) {
		c.t.Errorf("lines the call would change: %+v", p.Change)
	}
}

func (c *sandboxChat) sandboxAnswer(p conversation.Pending, decision string) {
	c.t.Helper()
	c.call("POST", fmt.Sprintf("%s/asks/%s", c.path, p.ID), map[string]string{"decision": decision}, 200)
}
