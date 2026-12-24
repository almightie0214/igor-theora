package main_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// notes is what the model answers when Theora asks it to write down the older messages.
func notes(decision string) codex.Response {
	return testdir.Text(`{"plan":"","remaining":[],"findings":[],"blockers":[],"discarded":[],"decisions":["` + decision + `"],"title":"Covers","decision":"Chosen","history":"","instructions":[]}`)
}

func isMemo(req codex.Request) bool {
	return strings.HasPrefix(req.Items[len(req.Items)-1].Text, "작업 메모를 JSON")
}

func lines(v conversation.View, kind string) (found []conversation.Item) {
	for _, i := range v.Items {
		if i.Kind == kind {
			found = append(found, i)
		}
	}
	return found
}

// A person has the conversation compacted. The model goes on with notes in the place of the older messages, and nothing
// the person said is lost when the compaction is stopped or cannot be done.
func TestChatCompact(t *testing.T) {
	t.Parallel()
	provider := make(chatProvider)
	s := chatControlled(t, projectRepo(t), provider)
	const linen = "Cover it in linen."
	s.sendMessage(s.path, linen)
	receive(t, provider, s.events, linen).reply <- using(testdir.Text("Covered."), 40000, 0, 10)
	s.chatFinish(linen)
	const keep = "The spine stays blue."
	s.call("POST", s.path+"/compact", map[string]any{"keep": keep}, 200)
	noted := receive(t, provider, s.events, "notes")
	if !isMemo(noted.input) || !testdir.ContainsText(noted.input, keep) {
		t.Fatal("the compaction asked for no notes, or did not say what they are to keep")
	}
	noted.reply <- notes("Covers are linen.")
	waitConsole(t, s.events, "the compaction", func() bool { v := s.view(s.path); return v.Status == "idle" && len(lines(v, "compact")) == 1 })
	const ask = "Read the contract."
	s.sendMessage(s.path, ask)
	req := receive(t, provider, s.events, ask)
	if !testdir.ContainsText(req.input, "Covers are linen.") || !testdir.ContainsText(req.input, keep) || testdir.HasMessage(req.input, "assistant", "Ready.") {
		t.Fatal("the request does not hold the notes, with what the person had them keep, in the place of the older messages")
	}
	req.reply <- using(testdir.Text("Read."), 8000, 0, 10)
	s.chatFinish(ask)
	stoppedCompact(t, s, provider)
	blockedCompact(t, s, provider)
}

// stoppedCompact stops the compaction that a turn begins with. The model still gets every word that opened the turn.
func stoppedCompact(t *testing.T, s *chatSession, provider chatProvider) {
	t.Helper()
	const first, second, third = "Choose the paper.", "Choose the thread.", "Now the glue."
	s.sendMessage(s.path, "Wait for me.")
	working := receive(t, provider, s.events, "request before the words that wait")
	s.chatQueue(first, true)
	s.chatQueue(second, true)
	s.call("POST", s.path+"/compact", map[string]any{}, 200)
	working.reply <- using(testdir.Text("Waiting."), 8100, 0, 10)
	if noted := receive(t, provider, s.events, "notes the turn begins with"); !isMemo(noted.input) {
		t.Fatal("the turn began without the compaction")
	}
	s.chatInterrupt()
	s.sendMessage(s.path, third)
	after := receive(t, provider, s.events, "request after the stop")
	for _, word := range []string{first, second, third} {
		if !testdir.HasMessage(after.input, "user", word) {
			t.Errorf("the model did not get %q", word)
		}
	}
	after.reply <- using(testdir.Text("Bone glue."), 8000, 0, 10)
	s.chatFinish(third)
}

// blockedCompact begins a turn that has no room without notes while no account can write them. It stops with nothing lost.
func blockedCompact(t *testing.T, s *chatSession, provider chatProvider) {
	t.Helper()
	const count, signatures = "Count the pages.", "And the signatures?"
	s.sendMessage(s.path, count)
	receive(t, provider, s.events, count).reply <- using(testdir.Text("Ninety."), 85000, 0, 10)
	s.chatFinish(count)
	packed := len(lines(s.view(s.path), "compact"))
	s.sendMessage(s.path, signatures)
	receive(t, provider, s.events, "notes the turn needs").refuse <- &testdir.HTTPError{Status: http.StatusTooManyRequests, Body: `{"error":{"code":"insufficient_quota"}}`, Header: http.Header{"Retry-After": {"0"}}}
	var v conversation.View
	waitConsole(t, s.events, "the turn to stop", func() bool { s.get(s.path, &v); return v.Status == "error" })
	if len(lines(v, "compact")) != packed {
		t.Fatal("compacted without notes")
	}
	s.call("POST", s.path+"/retry", nil, 200)
	receive(t, provider, s.events, "notes once an account answers").reply <- notes("There are ninety pages.")
	req := receive(t, provider, s.events, signatures)
	if !testdir.ContainsText(req.input, "There are ninety pages.") || !testdir.HasMessage(req.input, "user", signatures) {
		t.Fatal("the turn did not go on with the notes")
	}
	req.reply <- using(testdir.Text("Six."), 8000, 0, 10)
	s.chatFinish(signatures)
}
