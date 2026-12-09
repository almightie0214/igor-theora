package main_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 2: a message receives a reply in the same conversation.
func TestSRTConversationReply(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	const question = "What color is the cover?"
	const answer = "The cover is blue."
	model := testdir.ModelServer(t, func(_ *http.Request, req codex.Request) (codex.Response, error) {
		text := "Ready."
		if testdir.HasMessage(req, "user", question) {
			text = answer
		}
		return testdir.Text(text), nil
	})
	home, profile := configuredHome(t)
	repo := projectRepo(t)
	console := startConsole(t, home, profile, model)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events := console.events(ctx, "")
	path := console.createConversation(repo, "Hello")
	waitConsole(t, events, "first turn to finish", func() bool {
		v := console.view(path)
		return v.Status == "idle"
	})
	console.sendMessage(path, question)
	waitConsole(t, events, "reply to the cover question", func() bool {
		v := console.view(path)
		for _, item := range v.Items {
			if item.Kind == "assistant" && item.Text == answer {
				return true
			}
		}
		return false
	})
}
