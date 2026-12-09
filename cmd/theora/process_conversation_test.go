package main_test

import (
	"net/http"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 100: speaking again after a console restart delivers the pending word once in the next turn.
func TestSRTProcessPendingConversation(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := configuredHome(t)
	entered := make(chan struct{}, 1)
	first := testdir.ModelServer(t, func(r *http.Request, _ codex.Request) (codex.Response, error) {
		entered <- struct{}{}
		<-r.Context().Done()
		return codex.Response{}, r.Context().Err()
	})
	repo := projectRepo(t)
	c := startConsole(t, home, profile, first)
	events := c.events(t.Context(), "")
	path := c.createConversation(repo, "Plan the booklet")
	receive(t, entered, events, "first turn")
	const pending = "Use a blue cover"
	c.sendMessage(path, pending)
	c.stop()
	next := make(chan codex.Request, 1)
	model := testdir.ModelServer(t, func(r *http.Request, q codex.Request) (codex.Response, error) {
		select {
		case next <- q:
		case <-r.Context().Done():
			return codex.Response{}, r.Context().Err()
		}
		return testdir.Text("Understood."), nil
	})
	c = startConsole(t, home, profile, model)
	events = c.events(t.Context(), "")
	const followup = "Finish the booklet"
	c.sendMessage(path, followup)
	req := receive(t, next, events, "next turn after restart")
	for _, word := range []string{pending, followup} {
		count := 0
		for _, item := range req.Items {
			if item.Role == "user" && item.Text == word {
				count++
			}
		}
		if count != 1 {
			t.Errorf("received %q %d times", word, count)
		}
	}
}
