package main_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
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
// Each turn tells what it took, and that the person stopped it.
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
	working.reply <- using(testdir.CallReply("read", "path", "CLAUDE.md"), 900, 600, 30)
	during := receive(t, provider, s.events, "conversation request")
	if !testdir.HasMessage(during.input, "user", now) || testdir.HasMessage(during.input, "user", later) {
		t.Fatal("the in-progress turn received the wrong words")
	}
	const finished = "The contract review is complete."
	during.reply <- using(testdir.Text(finished), 1000, 900, 12)
	after := receive(t, provider, s.events, "conversation request")
	if !testdir.HasMessage(after.input, "assistant", finished) || !testdir.HasMessage(after.input, "user", later) {
		t.Fatal("the deferred word did not reach the turn after the review")
	}
	const held = "Send the cover estimate after this turn."
	s.chatQueue(held, true)
	s.chatInterrupt()
	v := s.view(s.path)
	var took []conversation.Spent
	for _, i := range v.Items {
		if i.Spent != nil {
			took = append(took, *i.Spent)
		}
	}
	if len(took) != 3 {
		t.Fatalf("turns told: %+v", took)
	}
	full, stopped := took[1], took[2]
	full.Milliseconds, stopped.Milliseconds = 0, 0
	want := conversation.Spent{Provider: v.Model.Provider, Model: v.Model.Model, Effort: v.Model.Effort, Stopped: true}
	if stopped != want {
		t.Errorf("the stopped turn took %+v, want %+v", stopped, want)
	}
	want.Stopped, want.NewInput, want.CachedInput, want.Output = false, 400, 1500, 42
	if full != want {
		t.Errorf("the finished turn took %+v, want %+v", full, want)
	}
	for _, w := range v.Waiting {
		if w.Body == held && w.Delivery == "later" {
			return
		}
	}
	t.Fatal("the interrupted turn lost the deferred word")
}

// A provider with too much to do makes the turn wait. The screen says until when, and the turn goes on by itself.
func TestChatBusyProvider(t *testing.T) {
	t.Parallel()
	provider := make(chatProvider)
	s := chatControlled(t, projectRepo(t), provider)
	const q = "Weigh the paper."
	s.sendMessage(s.path, q)
	receive(t, provider, s.events, "conversation request").refuse <- &testdir.HTTPError{Status: http.StatusServiceUnavailable, Body: "busy", Header: http.Header{"Retry-After": {"1"}}}
	var wait *codex.Retry
	waitConsole(t, s.events, "the wait before the next try", func() bool { wait = s.view(s.path).Retry; return wait != nil })
	if !wait.Busy || wait.Try != 1 || wait.Of != 5 || time.Until(wait.At) > time.Second {
		t.Errorf("wait: %+v", wait)
	}
	again := receive(t, provider, s.events, "conversation request")
	waitConsole(t, s.events, "the wait to end", func() bool { return s.view(s.path).Retry == nil })
	again.reply <- testdir.Text("120 g/m2.")
	s.chatFinish(q)
}

// Behavior 5: withdrawing a waiting word leaves it out of the next conversation request.
func TestSRTChatWithdrawWord(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	provider := make(chatProvider)
	s := chatControlled(t, projectRepo(t), provider)
	s.sendMessage(s.path, "Read this draft.")
	working := receive(t, provider, s.events, "conversation request")
	const withdrawn = "Discard the entire draft."
	s.chatQueue(withdrawn, true)
	s.chatDelivery(withdrawn, "withdrawn")
	const keep = "Keep the draft and summarize it."
	s.chatQueue(keep, true)
	working.reply <- testdir.Text("I have read it.")
	next := receive(t, provider, s.events, "conversation request")
	if !testdir.HasMessage(next.input, "user", keep) || testdir.HasMessage(next.input, "user", withdrawn) {
		t.Fatal("next request did not preserve the remaining word alone")
	}
	next.reply <- testdir.Text("Draft summary.")
}
