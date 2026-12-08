package main_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func processReceive[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case value, ok := <-ch:
		if !ok {
			t.Fatalf("stream closed while waiting for %s", what)
		}
		return value
	case <-time.After(20 * time.Second):
		t.Fatalf("no progress waiting for %s", what)
		var zero T
		return zero
	}
}

// Behavior 100: speaking again after a console restart delivers the pending word once in the next turn.
func TestProcessPendingConversation(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	chatConfig(t, home, profile)
	entered := make(chan struct{}, 1)
	first := testdir.ModelServer(t, func(r *http.Request, _ codex.Request) (codex.Response, error) {
		entered <- struct{}{}
		<-r.Context().Done()
		return codex.Response{}, r.Context().Err()
	})
	c := startConsole(t, home, profile, first)
	path := c.createConversation(chatRepo(t), "Plan the booklet")
	processReceive(t, entered, "first turn")
	const pending = "Use a blue cover"
	c.call("POST", path+"/messages", map[string]string{"text": pending}, 200)
	c.stop()
	next := make(chan codex.Request, 1)
	model := testdir.ModelServer(t, func(r *http.Request, q codex.Request) (codex.Response, error) {
		select {
		case next <- q:
		case <-r.Context().Done():
			return codex.Response{}, r.Context().Err()
		}
		return testdir.TaskReply(codex.Item{Kind: "message", Role: "assistant", Text: "Understood."}), nil
	})
	c = startConsole(t, home, profile, model)
	const followup = "Finish the booklet"
	c.call("POST", path+"/messages", map[string]string{"text": followup}, 200)
	req := processReceive(t, next, "next turn after restart")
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
