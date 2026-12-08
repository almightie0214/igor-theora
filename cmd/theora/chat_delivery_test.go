package main_test

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Each request stays in flight until the provider answers or the user interrupts.
type chatRequest struct {
	input codex.Request
	reply chan codex.Response
}

type chatProvider chan chatRequest

func (p chatProvider) chatServe(r *http.Request, req codex.Request) (codex.Response, error) {
	if chatLast(req).Text == "Hello" {
		return chatText("Ready."), nil
	}
	call := chatRequest{input: req, reply: make(chan codex.Response, 1)}
	select {
	case p <- call:
	case <-r.Context().Done():
		return codex.Response{}, r.Context().Err()
	}
	select {
	case response := <-call.reply:
		return response, nil
	case <-r.Context().Done():
		return codex.Response{}, r.Context().Err()
	}
}

func (p chatProvider) chatNext(t *testing.T) chatRequest {
	t.Helper()
	select {
	case call := <-p:
		return call
	case <-time.After(15 * time.Second):
		t.Fatal("no conversation request reached the provider")
	}
	return chatRequest{}
}

func chatContains(req codex.Request, role, text string) bool {
	return slices.ContainsFunc(req.Items, func(i codex.Item) bool { return i.Role == role && i.Text == text })
}

func (s *chatSession) chatQueue(text string, later bool) {
	s.t.Helper()
	s.call("POST", s.path+"/messages", map[string]any{"text": text, "later": later}, 200)
}

func (s *chatSession) chatDelivery(text, choice string) {
	s.t.Helper()
	for _, w := range s.chatView().Waiting {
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
	waitConsole(s.t, s.events, "interrupted conversation to return to idle", func() bool { return s.chatView().Status == "idle" })
}

// Behavior 4: the assistant receives words at the chosen time and end-of-turn words stay queued after interruption.
func TestChatChooseDelivery(t *testing.T) {
	t.Parallel()
	provider := make(chatProvider)
	s := chatStart(t, chatRepo(t), provider.chatServe)
	s.chatSend("Read the project contract.")
	working := provider.chatNext(t)
	const now = "Check the title as you read."
	const later = "Discuss the cover afterwards."
	s.chatQueue(now, true)
	s.chatDelivery(now, "now")
	s.chatQueue(later, false)
	s.chatDelivery(later, "later")
	working.reply <- testdir.TaskReply(testdir.TaskCall("read", "path", "CLAUDE.md"))
	during := provider.chatNext(t)
	if !chatContains(during.input, "user", now) || chatContains(during.input, "user", later) {
		t.Fatal("the in-progress turn received the wrong words")
	}
	const finished = "The contract review is complete."
	during.reply <- chatText(finished)
	after := provider.chatNext(t)
	if !chatContains(after.input, "assistant", finished) || !chatContains(after.input, "user", later) {
		t.Fatal("the deferred word did not reach the turn after the review")
	}
	const held = "Send the cover estimate after this turn."
	s.chatQueue(held, true)
	s.chatInterrupt()
	for _, w := range s.chatView().Waiting {
		if w.Body == held && w.Delivery == "later" {
			return
		}
	}
	t.Fatal("the interrupted turn lost the deferred word")
}

// Behavior 5: withdrawing a waiting word leaves it out of the next conversation request.
func TestChatWithdrawWord(t *testing.T) {
	t.Parallel()
	provider := make(chatProvider)
	s := chatStart(t, chatRepo(t), provider.chatServe)
	s.chatSend("Read this draft.")
	working := provider.chatNext(t)
	const withdrawn = "Discard the entire draft."
	s.chatQueue(withdrawn, true)
	s.chatDelivery(withdrawn, "withdrawn")
	const keep = "Keep the draft and summarize it."
	s.chatQueue(keep, true)
	working.reply <- chatText("I have read it.")
	next := provider.chatNext(t)
	if !chatContains(next.input, "user", keep) || chatContains(next.input, "user", withdrawn) {
		t.Fatal("next request did not preserve the remaining word alone")
	}
	next.reply <- chatText("Draft summary.")
}

// Behavior 6: stopping a reply cancels the work in progress and the conversation returns to idle.
func TestChatInterruptReply(t *testing.T) {
	t.Parallel()
	provider := make(chatProvider)
	s := chatStart(t, chatRepo(t), provider.chatServe)
	s.chatSend("Draft a long reply.")
	provider.chatNext(t)
	s.chatInterrupt()
}
