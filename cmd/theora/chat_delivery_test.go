package main_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/store"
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

// toJudge tells a request to judge from one of the conversation: with no judge set, the chat's own model gets both.
func toJudge(req codex.Request) bool {
	return len(req.Tools) == 1 && req.Tools[0].Name == "submit_scores"
}

// chatServe hands the conversation's requests to the test. It takes no command for one that only reads and gives no other
// scores, so what needs a ruling is asked of the person or refused.
func (p chatProvider) chatServe(r *http.Request, req codex.Request) (codex.Response, error) {
	if toJudge(req) {
		if bytes.Contains(req.Tools[0].Parameters, []byte(`"read_only"`)) {
			return testdir.CallReply("submit_scores", "read_only", 0), nil
		}
		return testdir.Text("No scores."), nil
	}
	return p.hand(r, req)
}

// hand gives the test a request of any kind and answers with what it replies.
func (p chatProvider) hand(r *http.Request, req codex.Request) (codex.Response, error) {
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
	receive(t, provider, s.events, "conversation request")
	const now = "Check the title as you read."
	const later = "Discuss the cover afterwards."
	s.chatQueue(later, true)
	s.chatQueue(now, true)
	s.chatDelivery(now, "now")
	during := receive(t, provider, s.events, "conversation request, with the one before unanswered")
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

// Words to be heard now do not wait for the answer being written: it ends there, and what the person read of it stays.
func TestChatNowDuringAnswer(t *testing.T) {
	t.Parallel()
	const ask, half, now = "Explain the binding.", "The binding is sewn", "In one line."
	home, profile := configuredHome(t)
	provider := make(chatProvider)
	answer := testdir.ModelHandler(t, provider.chatServe)
	model := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			req, err := testdir.ReadModelRequest(r)
			if err == nil && !toJudge(req) && testdir.HasMessage(req, "user", ask) && !testdir.HasMessage(req, "user", now) {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":%q}\n\n", half)
				_ = http.NewResponseController(w).Flush()
				<-r.Context().Done()
				return
			}
		}
		answer(w, r)
	})
	c := startConsole(t, home, profile, model)
	s := &chatSession{testConsole: c, events: c.events(t.Context(), "")}
	s.path = c.createConversation(projectRepo(t), ask)
	waitConsole(t, s.events, "half an answer", func() bool { return s.streamText(s.path) == half })
	s.chatQueue(now, false)
	next := receive(t, provider, s.events, "request with the word")
	if !testdir.HasMessage(next.input, "assistant", half) || !testdir.HasMessage(next.input, "user", now) {
		t.Fatalf("the model did not get its half answer and the word: %+v", next.input.Items)
	}
	next.reply <- testdir.Text("Sewn.")
	if got := said(s.chatFinish(now)); !slices.Equal(got, []string{ask, half, now, "Sewn."}) {
		t.Fatalf("conversation: %q", got)
	}
}

// Words to be heard now do not wait for a command either. It goes on in the background to its end, which the model hears,
// and a call that had not begun does not run.
func TestSRTChatNowDuringCommand(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	repo := projectRepo(t)
	testdir.Write(t, filepath.Join(repo, "press.cjs"), `const fs = require("node:fs")
console.log("Press started")
const timer = setInterval(() => {
  if (!fs.existsSync("finish")) return
  clearInterval(timer)
  console.log("Press finished")
  process.exitCode = 7
}, 50)
`)
	provider := make(chatProvider)
	s := chatControlled(t, repo, provider)
	s.sendMessage(s.path, "Print the book.")
	press, late := testdir.Call("shell", "command", "node press.cjs"), testdir.Call("write", "path", "late.txt", "content", "late")
	receive(t, provider, s.events, "the command").reply <- testdir.Reply(press, late)
	s.call("POST", s.chatAskPath("shell"), conversation.Answer{Decision: "allow_once"}, 200)
	for i := 0; ; i++ {
		v := s.view(s.path)
		if c := v.Progress.Command; c != nil && c.Last == "Press started" {
			t.Logf("seen after %d", i)
			break
		}
		if i%20 == 10 || i > 200 {
			data, _ := json.Marshal(v.Progress)
			n := len(v.Items)
			tail, _ := json.Marshal(v.Items[max(0, n-4):])
			ps, _ := exec.Command("powershell", "-NoProfile", "-Command", "Get-CimInstance Win32_Process | Where-Object { $_.Name -match 'node|bash|sh.exe|theora|srt' } | ForEach-Object { '{0} <- {1} {2} | {3}' -f $_.ProcessId,$_.ParentProcessId,$_.Name,$_.CommandLine }").Output()
			t.Logf("%d status=%s pending=%v progress=%s jobs=%+v\nitems=%s\n%s", i, v.Status, v.Pending != nil, data, v.Jobs, tail, ps)
		}
		if i > 200 {
			t.Fatal("no output")
		}
		time.Sleep(300 * time.Millisecond)
	}
	const now = "Use the thick paper."
	s.chatQueue(now, false)
	next := receive(t, provider, s.events, "request with the word")
	if out := testdir.ToolOutput(next.input, press.CallID); !testdir.HasMessage(next.input, "user", now) || !strings.HasPrefix(out, "id=1\n") {
		t.Fatalf("the command that was left: %q", out)
	}
	if out := testdir.ToolOutput(next.input, late.CallID); !strings.HasPrefix(out, "error: ") {
		t.Fatalf("the call that had not begun: %q", out)
	}
	if v := s.view(s.path); v.Pending != nil || len(v.Jobs) != 1 {
		t.Fatalf("the command does not go on: %+v", v.Jobs)
	}
	// Waiting for its output is no reason to wait either.
	next.reply <- testdir.CallReply("shell_output", "id", 1)
	next = receive(t, provider, s.events, "the output so far")
	if out := testdir.ToolOutput(next.input, ""); !strings.Contains(out, "running") || !strings.Contains(out, "Press started") {
		t.Fatalf("output so far: %q", out)
	}
	next.reply <- testdir.CallReply("shell_output", "id", 1)
	waitConsole(t, s.events, "the wait for output", func() bool { return s.view(s.path).Progress.Activity != "" })
	const again = "And number the pages."
	s.chatQueue(again, false)
	next = receive(t, provider, s.events, "request with the second word")
	if out := testdir.ToolOutput(next.input, ""); !testdir.HasMessage(next.input, "user", again) || !strings.Contains(out, "running") {
		t.Fatalf("output when the second word came: %q", out)
	}
	testdir.Write(t, filepath.Join(repo, "finish"), "")
	waitConsole(t, s.events, "the end of the command", func() bool { return len(s.view(s.path).Jobs) == 0 })
	next.reply <- testdir.CallReply("read", "path", "CLAUDE.md")
	next = receive(t, provider, s.events, "the end of the command")
	if !testdir.ContainsText(next.input, "Press finished") || !testdir.ContainsText(next.input, "exit_code=7") {
		t.Fatalf("the model did not hear how the command ended: %+v", next.input.Items)
	}
	if _, err := os.Stat(filepath.Join(repo, "late.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the call that had not begun ran: %v", err)
	}
	next.reply <- testdir.Text("Printed.")
	s.chatFinish(again)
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

// Words that go at a time outlive the console, also those that begin a conversation. What came due a moment ago goes. What
// has long been due does not go by itself: it waits for the person, who is told.
func TestChatAtTime(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	provider := make(chatProvider)
	model := testdir.ModelServer(t, provider.chatServe)
	c := startConsole(t, home, profile, model)
	c.listChatModels()
	const soon, late = "Water the basil.", "Close the shop."
	at := time.Now().Add(time.Hour)
	var made struct{ ID string }
	if err := json.Unmarshal(c.call("POST", "/api/conversations", map[string]any{"project": projectRepo(t), "text": soon, "model": modelTarget("openai", "chat"), "at": at}, 200), &made); err != nil {
		t.Fatal(err)
	}
	path := "/api/conversations/" + made.ID
	c.call("POST", path+"/messages", map[string]any{"text": late, "at": at.Add(time.Hour)}, 200)
	c.call("POST", path+"/messages", map[string]any{"text": "Too late.", "at": time.Now().Add(-time.Second)}, 400)
	if v := c.view(path); v.Status != "idle" || len(v.Waiting) != 2 || len(v.Items) != 0 {
		t.Fatalf("before its time: %+v", v)
	}
	c.stop()
	if _, err := policyDB(t, home).Exec("UPDATE timed SET at=iif(seq=1,?,?)", store.Timed(time.Now().Add(-time.Minute)), store.Timed(time.Now().Add(-time.Hour))); err != nil {
		t.Fatal(err)
	}
	c = startConsole(t, home, profile, model)
	s := &chatSession{testConsole: c, events: c.events(t.Context(), ""), path: path}
	request := receive(t, provider, s.events, "the word whose time came")
	if !testdir.HasMessage(request.input, "user", soon) || testdir.HasMessage(request.input, "user", late) {
		t.Fatalf("after the restart the model heard %+v", request.input.Items)
	}
	request.reply <- testdir.Text("Watered.")
	s.chatAnswer(soon, "Watered")
	var list []struct{ Attention conversation.Attention }
	c.call("POST", "/api/seen", map[string]any{"ids": []string{made.ID}}, 200)
	c.get("/api/conversations", &list)
	if w := c.view(path).Waiting; len(w) != 1 || w[0].Body != late || !w[0].Missed || list[0].Attention.State != "wait" || list[0].Attention.Kind != "late" {
		t.Fatalf("the word that missed its time: %+v, %+v", w, list[0].Attention)
	}
	s.chatDelivery(late, "now")
	receive(t, provider, s.events, "the word that the person sent").reply <- testdir.Text("Closed.")
	s.chatAnswer(late, "Closed")
	s.goesOnOnce(home, profile, model, provider)
}

// goesOnOnce has a turn stop at a limit, which goes on when the person chose, not when a word of theirs is due before that, and
// not again after it stopped once more.
func (s *chatSession) goesOnOnce(home, profile, model string, provider chatProvider) {
	s.t.Helper()
	db, at := policyDB(s.t, home), time.Now().Add(time.Hour)
	limit := &testdir.HTTPError{Status: http.StatusTooManyRequests, Body: `{"error":{"type":"usage_limit_reached"}}`}
	now := func() (v conversation.View) { s.get(s.path, &v); return v }
	stopped := func() bool { return now().Status == "error" }
	// came starts the console again after the times of the word or of the turn, which is the word 0, are here.
	came := func(which string) {
		s.testConsole.stop()
		if _, err := db.Exec("UPDATE timed SET at=? WHERE "+which, store.Timed(time.Now().Add(-time.Minute))); err != nil {
			s.t.Fatal(err)
		}
		s.testConsole = startConsole(s.t, home, profile, model)
		s.events = s.testConsole.events(s.t.Context(), "")
	}
	s.chatQueue("Count the stock.", false)
	receive(s.t, provider, s.events, "the turn that stops").refuse <- limit
	waitConsole(s.t, s.events, "the limit", stopped)
	if _, err := db.Exec("UPDATE events SET data=json_set(data,'$.accounts[0].opens_at',?) WHERE role='error' AND kind='status'", store.Timed(at)); err != nil {
		s.t.Fatal(err)
	}
	s.call("PUT", s.path+"/retry", nil, 200)
	s.call("POST", s.path+"/messages", map[string]any{"text": "Order more.", "at": at.Add(time.Hour)}, 200)
	came("seq<>0")
	waitConsole(s.t, s.events, "the word that waits for the turn", func() bool { return now().Waiting[0].At == "" })
	came("seq=0")
	request := receive(s.t, provider, s.events, "the turn that goes on")
	if !testdir.HasMessage(request.input, "user", "Order more.") {
		s.t.Fatalf("the turn went on without the word: %+v", request.input.Items)
	}
	request.refuse <- limit
	waitConsole(s.t, s.events, "the second stop", stopped)
	if n := policyRows(s.t, db, "SELECT count(*) FROM timed"); n != 0 {
		s.t.Fatalf("%d times to go on after the second stop", n)
	}
}
