package main_test

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 2: a message receives a reply in the same conversation.
func TestSRTConversationReply(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	const question = "What color is the cover?"
	const answer = "The cover is blue."
	provider := make(chatProvider)
	model := testdir.ModelServer(t, provider.chatServe)
	home, profile := configuredHome(t)
	repo := projectRepo(t)
	console := startConsole(t, home, profile, model)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events := console.events(ctx, "")
	path := console.createConversation(repo, "Hello")
	receive(t, provider, events, "opening request").reply <- testdir.Text("Ready.")
	waitConsole(t, events, "first turn to finish", func() bool {
		v := console.view(path)
		return v.Status == "idle"
	})
	console.sendMessage(path, question)
	req := receive(t, provider, events, "cover question")
	if !testdir.HasMessage(req.input, "user", question) {
		t.Fatal("the model did not receive the cover question")
	}
	req.reply <- testdir.Text(answer)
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
