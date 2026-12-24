package main_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Each request stays in flight until the provider answers or the user interrupts.
type chatRequest struct {
	input codex.Request
	reply chan codex.Response
	// refuse answers the request as a provider that will not take it.
	refuse chan *testdir.HTTPError
}

type chatProvider chan chatRequest

func (p chatProvider) chatServe(r *http.Request, req codex.Request) (codex.Response, error) {
	call := chatRequest{input: req, reply: make(chan codex.Response, 1), refuse: make(chan *testdir.HTTPError, 1)}
	select {
	case p <- call:
	case <-r.Context().Done():
		return codex.Response{}, r.Context().Err()
	}
	select {
	case response := <-call.reply:
		return response, nil
	case refusal := <-call.refuse:
		return codex.Response{}, refusal
	case <-r.Context().Done():
		return codex.Response{}, r.Context().Err()
	}
}

func (s *chatSession) chatQueue(text string, later bool) {
	s.t.Helper()
	s.call("POST", s.path+"/messages", map[string]any{"text": text, "later": later}, 200)
}

func (s *chatSession) chatDelivery(text, choice string) {
	s.t.Helper()
	for _, w := range s.view(s.path).Waiting {
		if w.Body == text {
			s.call("PUT", fmt.Sprintf("%s/words/%d", s.path, w.Seq), map[string]string{"delivery": choice}, 200)
			return
		}
	}
	s.t.Fatalf("%q is missing from the waiting list", text)
}

func (s *chatSession) chatInterrupt() {
	s.t.Helper()
	s.call("POST", s.path+"/interrupt", nil, 200)
	waitConsole(s.t, s.events, "interrupted conversation to return to idle", func() bool { return s.view(s.path).Status == "idle" })
}

// using gives a reply the tokens its provider reports.
func using(r codex.Response, input, cached, output int) codex.Response {
	r.Usage = codex.Usage{Input: input, CachedInput: cached, Output: output}
	return r
}

// Behavior 4: the assistant receives words at the chosen time and end-of-turn words stay queued after interruption.
func TestSRTChatChooseDelivery(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	provider := make(chatProvider)
	s := chatControlled(t, projectRepo(t), provider)
	s.sendMessage(s.path, "Read the project contract.")
	working := receive(t, provider, s.events, "conversation request")
	const now = "Check the title as you read."
	const later = "Discuss the cover afterwards."
	s.chatQueue(now, true)
	s.chatDelivery(now, "now")
	s.chatQueue(later, false)
	s.chatDelivery(later, "later")
	working.reply <- testdir.CallReply("read", "path", "CLAUDE.md")
	during := receive(t, provider, s.events, "conversation request")
	if !testdir.HasMessage(during.input, "user", now) || testdir.HasMessage(during.input, "user", later) {
		t.Fatal("the in-progress turn received the wrong words")
	}
	const finished = "The contract review is complete."
	during.reply <- testdir.Text(finished)
	after := receive(t, provider, s.events, "conversation request")
	if !testdir.HasMessage(after.input, "assistant", finished) || !testdir.HasMessage(after.input, "user", later) {
		t.Fatal("the deferred word did not reach the turn after the review")
	}
	after.reply <- testdir.CallReply("read", "path", "CLAUDE.md")
	receive(t, provider, s.events, "conversation request")
	const held = "Send the cover estimate after this turn."
	s.chatQueue(held, true)
	s.chatInterrupt()
	for _, w := range s.view(s.path).Waiting {
		if w.Body == held && w.Delivery == "later" {
			return
		}
	}
	t.Fatal("the interrupted turn lost the deferred word")
}

// Behavior 5: a waiting word the person withdraws never arrives, and the others arrive in the order and the words they give
// them. To put them in order, each is written over the place of another, so none may be lost.
func TestSRTChatChangeWaitingWords(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	provider := make(chatProvider)
	s := chatControlled(t, projectRepo(t), provider)
	s.sendMessage(s.path, "Read this draft.")
	working := receive(t, provider, s.events, "conversation request")
	const withdrawn = "Discard the entire draft."
	s.chatQueue(withdrawn, true)
	s.chatDelivery(withdrawn, "withdrawn")
	const keep, last = "Keep the draft and summarize it.", "List the open questions."
	s.chatQueue(keep, true)
	s.chatQueue(last, true)
	waiting := s.view(s.path).Waiting
	s.call("PUT", s.path+"/words", map[string][]int{"order": {waiting[1].Seq, waiting[0].Seq}}, 200)
	// The words moved: the one to summarize the draft has the later number now.
	word := fmt.Sprintf("%s/words/%d", s.path, waiting[1].Seq)
	s.call("PUT", word, map[string]bool{"rewording": true}, 200)
	working.reply <- testdir.Text("I have read it.")
	next := receive(t, provider, s.events, "conversation request")
	if !testdir.HasMessage(next.input, "user", last) || testdir.HasMessage(next.input, "user", keep) || testdir.HasMessage(next.input, "user", withdrawn) {
		t.Fatal("the next request did not get the first of the remaining words alone")
	}
	next.reply <- testdir.Text("No open questions.")
	const changed = "Keep the draft and shorten it."
	s.call("PUT", word, map[string]string{"was": keep, "text": changed}, 200)
	after := receive(t, provider, s.events, "conversation request")
	if !testdir.HasMessage(after.input, "user", changed) || testdir.HasMessage(after.input, "user", keep) {
		t.Fatal("the word did not arrive as the person changed it")
	}
	after.reply <- testdir.Text("A shorter draft.")
}
