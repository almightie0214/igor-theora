package main_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 2: a message receives a reply in the same conversation.
func TestConversationReply(t *testing.T) {
	t.Parallel()
	const question = "What color is the cover?"
	const answer = "The cover is blue."
	model := testdir.ModelServer(t, func(_ *http.Request, req codex.Request) (codex.Response, error) {
		text := "Ready."
		for _, item := range req.Items {
			if item.Role == "user" && item.Text == question {
				text = answer
			}
		}
		return codex.Response{Items: []codex.Item{{Kind: "message", Role: "assistant", Text: text}}}, nil
	})
	home, profile := testdir.Home(t)
	chatConfig(t, home, profile)
	repo := chatRepo(t)
	console := startConsole(t, home, profile, model)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events := console.events(ctx, "")
	path := console.createConversation(repo, "Hello")
	waitConsole(t, events, "first turn to finish", func() bool {
		var v conversation.View
		console.get(path, &v)
		if v.Status == "error" {
			t.Fatal(v.Error)
		}
		return v.Status == "idle"
	})
	console.call("POST", path+"/messages", map[string]string{"text": question}, 200)
	waitConsole(t, events, "reply to the cover question", func() bool {
		var v conversation.View
		console.get(path, &v)
		if v.Status == "error" {
			t.Fatal(v.Error)
		}
		for _, item := range v.Items {
			if item.Kind == "assistant" && item.Text == answer {
				return true
			}
		}
		return false
	})
}
