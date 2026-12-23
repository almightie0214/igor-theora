package main_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// notes is what the model answers when Theora asks it to write down the older messages.
func notes(decision string) codex.Response {
	return testdir.Text(`{"plan":"","remaining":[],"findings":[],"blockers":[],"discarded":[],"decisions":["` + decision + `"],"title":"Covers","decision":"Chosen","history":"","instructions":[]}`)
}

func isMemo(req codex.Request) bool {
	return strings.HasPrefix(req.Items[len(req.Items)-1].Text, "작업 메모를 JSON")
}

// compact asks for a compaction and checks whether it waits for the next request.
func (s *chatSession) compact(later bool) {
	s.t.Helper()
	var answer struct{ Later bool }
	if err := json.Unmarshal(s.call("POST", s.path+"/compact", nil, 200), &answer); err != nil {
		s.t.Fatal(err)
	}
	if answer.Later != later {
		s.t.Fatalf("the compaction waits: %t, want %t", answer.Later, later)
	}
}

func (s *chatSession) fills(want *session.ContextSize) {
	s.t.Helper()
	got := s.view(s.path).Context
	if (got == nil) != (want == nil) || got != nil && *got != *want {
		s.t.Fatalf("context %+v, want %+v", got, want)
	}
}

func lines(v conversation.View, kind string) (found []conversation.Item) {
	for _, i := range v.Items {
		if i.Kind == kind {
			found = append(found, i)
		}
	}
	return found
}

// The conversation shows how full the model is. The person may compact it: at once while it waits for them, where they
// may also stop it, and before the next request while it works. Without usable notes everything stays as it was.
func TestChatCompact(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	provider := make(chatProvider)
	s := chatConnect(t, home, profile, projectRepo(t), provider.chatServe)
	next := func(what string) chatRequest { t.Helper(); return receive(t, provider, s.events, what) }
	opening := next("opening request")
	if refused := string(s.call("POST", s.path+"/compact", nil, 400)); !strings.Contains(refused, "압축할 대화가 없음") {
		t.Fatal(refused)
	}
	opening.reply <- using(testdir.Text("Ready."), 40000, 0, 10)
	s.chatFinish("Hello")
	s.fills(&session.ContextSize{Tokens: 40000, Window: 100000, Limit: 80000})
	var parts session.Transcript
	s.get(s.path+"/context", &parts)
	if *parts.ContextTokens != 40000 || parts.CompactLimit != 80000 || parts.TailBytes == 0 || parts.Head.ToolBytes == 0 {
		t.Fatalf("parts %+v", parts)
	}

	s.compact(false)
	if stopped := next("notes to be stopped"); !isMemo(stopped.input) {
		t.Fatal("the compaction asked for no notes")
	}
	waitConsole(t, s.events, "the compaction to show", func() bool { v := s.view(s.path); return v.Status == "working" && v.Compacting })
	const held = "Then bind them."
	s.chatQueue(held, true)
	s.call("POST", s.path+"/interrupt", nil, 200)
	next("the word that waited").reply <- using(testdir.Text("Bound."), 41000, 0, 10)
	s.chatFinish(held)

	s.compact(false)
	next("notes to be unusable").reply <- testdir.Text("no notes")
	waitConsole(t, s.events, "word of the failure", func() bool {
		failed := lines(s.view(s.path), "notice")
		return len(failed) == 1 && strings.Contains(failed[0].Text, "컨텍스트를 압축하지 못함")
	})
	s.fills(&session.ContextSize{Tokens: 41000, Window: 100000, Limit: 80000})

	s.compact(false)
	next("notes").reply <- notes("Covers are linen.")
	waitConsole(t, s.events, "the compaction", func() bool { v := s.view(s.path); return v.Status == "idle" && len(lines(v, "compact")) == 1 })
	if packed := lines(s.view(s.path), "compact")[0].Compacted; packed.From != 41000 || packed.To != nil {
		t.Fatalf("compaction %+v", packed)
	}
	s.fills(nil)

	const ask = "Read the contract."
	s.sendMessage(s.path, ask)
	working := next("request after the compaction")
	if !testdir.ContainsText(working.input, "Covers are linen.") || testdir.HasMessage(working.input, "assistant", "Ready.") {
		t.Fatal("the request does not hold the notes in the place of the older messages")
	}
	working.reply <- using(testdir.CallReply("read", "path", "CLAUDE.md"), 9000, 0, 10)
	reading := next("request with the file")
	s.fills(&session.ContextSize{Tokens: 9000, Window: 100000, Limit: 80000})
	s.compact(true)
	reading.reply <- using(testdir.CallReply("read", "path", "theora.gate.json"), 9500, 0, 10)
	if noted := next("notes during the turn"); !isMemo(noted.input) {
		t.Fatal("the turn went on without the compaction")
	} else {
		noted.reply <- notes("The contract is read.")
	}
	next("request after the second compaction").reply <- using(testdir.Text("Read."), 8000, 0, 10)
	s.chatFinish(ask)
	if v := s.view(s.path); len(lines(v, "compact")) != 2 || *lines(v, "compact")[1].Compacted.To != 8000 {
		t.Fatalf("compactions %+v", lines(v, "compact"))
	}
	stoppedCompact(t, s, provider)
	blockedCompact(t, s, provider)
	restartedCompact(t, s, home, profile, provider)
}

// stoppedCompact stops the compaction that a turn begins with. The model still gets every word that opened the turn.
func stoppedCompact(t *testing.T, s *chatSession, provider chatProvider) {
	t.Helper()
	const first, second, third = "Choose the paper.", "Choose the thread.", "Now the glue."
	s.sendMessage(s.path, "Wait for me.")
	working := receive(t, provider, s.events, "request before the words that wait")
	s.chatQueue(first, true)
	s.chatQueue(second, true)
	s.compact(true)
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

// blockedCompact asks for notes when no account can answer. Only what cannot do without them stops, and nothing is lost.
func blockedCompact(t *testing.T, s *chatSession, provider chatProvider) {
	t.Helper()
	next := func(what string, memo bool) chatRequest {
		t.Helper()
		req := receive(t, provider, s.events, what)
		if isMemo(req.input) != memo {
			t.Fatalf("%s: asks for notes: %t", what, !memo)
		}
		return req
	}
	block := func(req chatRequest) {
		req.refuse <- &testdir.HTTPError{Status: http.StatusTooManyRequests, Body: `{"error":{"code":"insufficient_quota"}}`, Header: http.Header{"Retry-After": {"0"}}}
	}
	packed := len(lines(s.view(s.path), "compact"))
	told := len(lines(s.view(s.path), "notice"))
	const count, signatures = "Count the pages.", "And the signatures?"
	s.sendMessage(s.path, count)
	next(count, false).reply <- using(testdir.Text("Ninety."), 85000, 0, 10)
	s.chatFinish(count)
	s.compact(false)
	block(next("notes no account can write", true))
	waitConsole(t, s.events, "word that no account could write them", func() bool {
		v := s.view(s.path)
		return v.Status == "idle" && len(lines(v, "notice")) == told+1
	})
	s.fills(&session.ContextSize{Tokens: 85000, Window: 100000, Limit: 80000})

	// The next turn has no room without them, whether nobody is signed in or no account can go on.
	stops := func(kind string) {
		t.Helper()
		var v conversation.View
		waitConsole(t, s.events, "the turn to stop", func() bool { s.get(s.path, &v); return v.Status == "error" })
		if !strings.Contains(string(v.Failure), `"`+kind+`"`) || len(lines(v, "compact")) != packed {
			t.Fatalf("stopped by %s after %d compactions", v.Failure, len(lines(v, "compact")))
		}
	}
	s.call("DELETE", "/api/accounts/openai", nil, 200)
	s.sendMessage(s.path, signatures)
	stops("auth")
	s.call("POST", "/api/accounts", map[string]string{"provider": "openai", "key": "signed-in-again"}, 200)
	s.call("POST", s.path+"/retry", nil, 200)
	block(next("notes the turn needs", true))
	stops("credit")
	s.call("POST", s.path+"/retry", nil, 200)
	next("notes once an account answers", true).reply <- notes("There are ninety pages.")
	req := next(signatures, false)
	if !testdir.ContainsText(req.input, "There are ninety pages.") || !testdir.HasMessage(req.input, "user", signatures) {
		t.Fatal("the turn did not go on with the notes")
	}
	req.reply <- using(testdir.CallReply("read", "path", "CLAUDE.md"), 65000, 0, 10)

	// Notes written ahead of need are not worth the turn that goes on beside them.
	ahead, beside := receive(t, provider, s.events, "one of two requests"), receive(t, provider, s.events, "the other request")
	if !isMemo(ahead.input) {
		ahead, beside = beside, ahead
	}
	block(ahead)
	beside.reply <- using(testdir.Text("Six."), 8000, 0, 10)
	s.chatAnswer(signatures, "Six.")
	const thanks = "Thank you."
	s.sendMessage(s.path, thanks)
	next(thanks, false).reply <- using(testdir.Text("Gladly."), 8000, 0, 10)
	s.chatAnswer(thanks, "Gladly.")
}

// restartedCompact asks a console that started again, which waits for the person's next word.
func restartedCompact(t *testing.T, s *chatSession, home, profile string, provider chatProvider) {
	t.Helper()
	s.stop()
	s.testConsole = startConsole(t, home, profile, testdir.ModelServer(t, provider.chatServe))
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	s.events = s.testConsole.events(ctx, "")
	s.fills(&session.ContextSize{Tokens: 8000, Window: 100000, Limit: 80000})
	s.compact(true)
	const again = "And the title?"
	s.sendMessage(s.path, again)
	noted := receive(t, provider, s.events, "notes after the restart")
	if !isMemo(noted.input) {
		t.Fatal("the new console forgot the compaction")
	}
	noted.reply <- notes("The title is short.")
	asked := receive(t, provider, s.events, "request after the restart")
	if !testdir.HasMessage(asked.input, "user", again) || !testdir.ContainsText(asked.input, "The title is short.") {
		t.Fatal("the word after the restart went without the notes")
	}
	asked.reply <- testdir.Text("Short.")
	s.chatAnswer(again, "Short.")
	if kinds := s.view(s.path).Items; slices.IndexFunc(kinds, func(i conversation.Item) bool { return i.Kind == "compact" }) < 0 {
		t.Fatal("no compaction line after the restart")
	}
}
