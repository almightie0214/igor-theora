package main_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// handing opens a console in which the model chat has the model other to hand work to. Both answer through the provider.
func handing(t *testing.T) (*chatSession, chatProvider, string, func() *chatSession) {
	t.Helper()
	home, profile := configuredHome(t)
	roles := allRoles(modelTarget("openai", "chat"))
	roles.Implementer = []config.Target{modelTarget("openai", "other")}
	writeSettings(t, home, roles)
	provider := make(chatProvider)
	model := testdir.ModelServer(t, provider.chatServe)
	start := func() *chatSession {
		c := startConsole(t, home, profile, model)
		return &chatSession{testConsole: c, events: c.events(t.Context(), "")}
	}
	return start(), provider, projectRepo(t), start
}

// from takes the next request, which must be of that model.
func (s *chatSession) from(provider chatProvider, model string) chatRequest {
	s.t.Helper()
	r := receive(s.t, provider, s.events, "request of "+model)
	if r.input.Model != model {
		s.t.Fatalf("request of %s, not of %s: %+v", r.input.Model, model, r.input.Items)
	}
	return r
}

// heldOpen takes the next request of the model, which comes before the conversation rests.
func (s *chatSession) heldOpen(provider chatProvider) chatRequest {
	s.t.Helper()
	for {
		select {
		case r := <-provider:
			return r
		case <-s.events.stream:
			if s.view(s.path).Status == "idle" {
				s.t.Fatal("the reply ended with the work held")
			}
		}
	}
}

func handOver(text string, more ...any) codex.Response {
	return testdir.CallReply("delegate", append([]any{"title", "Number the pages", "text", text}, more...)...)
}

// The model of a conversation hands work to the one the person chose for it, which knows nothing of the conversation, and
// reads what came of it. What the other does is asked of the person, shown, counted and taken back like its own.
func TestChatHandsWorkOver(t *testing.T) {
	t.Parallel()
	const ask = "Number the book."
	s, provider, repo, _ := handing(t)
	s.path = s.createConversation(repo, ask)
	numberPages(t, s, provider, ask)
	view := s.chatFinish(ask)
	checkHandedSteps(t, s, view)

	var usage store.UsageReport
	s.get("/api/usage?by=role", &usage)
	if i := slices.IndexFunc(usage.Rows, func(r store.UsageRow) bool { return r.Key == "implementer" }); i < 0 || usage.Rows[i].Usage.Calls != 3 || usage.Rows[i].Usage.Output != 5 {
		t.Fatalf("usage of the other model: %+v", usage.Rows)
	}
	checkHandedFork(t, s, provider, view)
	if s.goBack(s.path, view.Words[0].Seq, "files", 200); !absent(filepath.Join(repo, "pages.txt")) {
		t.Fatal("going back left the file that the other model wrote")
	}
	// A model that would hand work to itself does it.
	s.call("PUT", s.path+"/model", modelTarget("openai", "other"), 200)
	s.sendMessage(s.path, "And now?")
	r := s.from(provider, "other")
	if testdir.HasTool(r.input, "delegate") {
		t.Fatal("the model can hand work to itself")
	}
	r.reply <- testdir.Text("Now nothing.")
	s.chatFinish("And now?")
}

// numberPages has the other model write two numbers, and then asks it for a third.
func numberPages(t *testing.T, s *chatSession, provider chatProvider, ask string) {
	t.Helper()
	const text, report = "Write pages.txt with the numbers 1 and 2.", "Both numbers are in pages.txt."
	r := s.from(provider, "chat")
	if !testdir.HasTool(r.input, "delegate") || !strings.Contains(r.input.Instructions, "delegate") {
		t.Fatal("the model was not told that it can hand work over")
	}
	r.reply <- handOver(text)
	r = s.from(provider, "other")
	if !testdir.HasMessage(r.input, "user", text) || !testdir.ContainsText(r.input, "Check the project files.") || testdir.ContainsText(r.input, ask) || testdir.HasTool(r.input, "delegate") {
		t.Fatalf("what the other model got: %+v", r.input)
	}
	r.reply <- testdir.CallReply("write", "path", "pages.txt", "content", "1\n2\n")
	s.call("POST", s.chatAskPath("write"), conversation.Answer{Decision: "allow_once"}, 200)
	s.from(provider, "other").reply <- using(testdir.Text(report), 50, 0, 5)

	r = s.from(provider, "chat")
	if out := testdir.ToolOutput(r.input, ""); !strings.Contains(out, report) || !strings.Contains(out, "pages.txt +2 -0") || !strings.Contains(out, "other") {
		t.Fatalf("what came back: %q", out)
	}
	r.reply <- handOver("Add 3 as well.", "continue", 1)
	r = s.from(provider, "other")
	if !testdir.HasMessage(r.input, "user", text) || !testdir.HasMessage(r.input, "assistant", report) || !testdir.HasMessage(r.input, "user", "Add 3 as well.") {
		t.Fatalf("the other model does not go on with its work: %+v", r.input.Items)
	}
	r.reply <- testdir.Text("There is no third page.")
	s.from(provider, "chat").reply <- testdir.Text("Numbered.")
}

func absent(path string) bool {
	_, err := os.Lstat(path)
	return errors.Is(err, os.ErrNotExist)
}

func checkHandedSteps(t *testing.T, s *chatSession, view conversation.View) {
	t.Helper()
	var steps []string
	for _, c := range toolSteps(view) {
		steps = append(steps, c.Name+" "+c.Target+" "+c.Model)
		if c.Work != 1 {
			t.Fatalf("step of no work: %+v", c)
		}
	}
	if want := []string{"write pages.txt ", "delegate Number the pages other", "delegate Number the pages other"}; !slices.Equal(steps, want) {
		t.Fatalf("steps: %q", steps)
	}
	if d := s.toolStep(s.path, toolSteps(view)[0].ID); !strings.Contains(d.Patch, "+1\n+2") {
		t.Fatalf("what the other model wrote: %+v", d)
	}
	// The time went to what the other model did, and not once more to the wait for it.
	var took conversation.Spans
	s.get(s.path+"/spans", &took)
	spent := map[string]int{}
	for _, p := range took.Spans {
		spent[p.Kind+" "+p.Act]++
	}
	if spent["model delegate"] != 3 || spent["command edit"] != 1 || spent["command delegate"] != 0 {
		t.Fatalf("where the time went: %v", spent)
	}
}

// checkHandedFork has a fork know what came of the work, but not go on with it.
func checkHandedFork(t *testing.T, s *chatSession, provider chatProvider, view conversation.View) {
	t.Helper()
	var made struct{ ID string }
	if err := json.Unmarshal(s.call("POST", s.path+"/fork", map[string]int64{"answer": lines(view, "assistant")[0].ID}, 200), &made); err != nil {
		t.Fatal(err)
	}
	f := &chatSession{testConsole: s.testConsole, events: s.events, path: "/api/conversations/" + made.ID}
	if steps := toolSteps(f.view(f.path)); len(steps) != 2 || steps[0].Name != "delegate" {
		t.Fatalf("steps of the fork: %+v", steps)
	}
	f.sendMessage(f.path, "Go on here.")
	f.from(provider, "chat").reply <- handOver("Add 4.", "continue", 1)
	r := f.from(provider, "chat")
	if out := testdir.ToolOutput(r.input, ""); !strings.HasPrefix(out, "error: ") {
		t.Fatalf("the fork goes on with work of the other conversation: %q", out)
	}
	r.reply <- handOver("Add 4.")
	f.from(provider, "other").reply <- testdir.Text("Added.")
	r = f.from(provider, "chat")
	if steps := toolSteps(f.view(f.path)); steps[len(steps)-1].Work != 2 {
		t.Fatalf("number of new work in the fork: %+v", steps)
	}
	r.reply <- testdir.Text("Added here.")
	f.chatFinish("Go on here.")
}

// Work that was handed over stays where the person's words or their stop end it, and goes on from there when it is told to,
// also after the console ended. A reply does not end with it left like that by mistake.
func TestChatHandedWorkGoesOn(t *testing.T) {
	t.Parallel()
	const ask, text, now = "Number the book.", "Write pages.txt.", "How far is it?"
	s, provider, repo, start := handing(t)
	testdir.Write(t, filepath.Join(repo, "press.cjs"), `const fs = require("node:fs")
console.log("Press started")
const timer = setInterval(() => {
  if (!fs.existsSync("finish")) return
  clearInterval(timer)
  console.log("Press finished")
}, 50)
`)
	s.path = s.createConversationWithMode(repo, ask, "full")
	holdHandedWork(t, s, provider, repo, text, now)

	s.sendMessage(s.path, "Finish it.")
	s.from(provider, "chat").reply <- handOver("Write it now.", "continue", 1)
	if r := s.from(provider, "other"); !testdir.HasMessage(r.input, "user", "Go on.") || !testdir.HasMessage(r.input, "user", "Write it now.") {
		t.Fatalf("the other model after a stop: %+v", r.input.Items)
	}
	s.stop()
	path := s.path
	s = start()
	s.path = path
	s.sendMessage(s.path, "Once more.")
	s.from(provider, "chat").reply <- handOver("Say what you have.", "continue", 1)
	r := s.from(provider, "other")
	if !testdir.HasMessage(r.input, "user", text) || !testdir.HasMessage(r.input, "user", "Write it now.") || !testdir.HasMessage(r.input, "user", "Say what you have.") {
		t.Fatalf("the other model after the console ended: %+v", r.input.Items)
	}
	r.reply <- testdir.Text("Nothing is written yet.")
	r = s.from(provider, "chat")
	if out := testdir.ToolOutput(r.input, ""); !strings.Contains(out, "Nothing is written yet.") {
		t.Fatalf("what came back after the console ended: %q", out)
	}
	r.reply <- testdir.Text("Not yet.")
	s.chatFinish("Once more.")

	// The archive has what the other model did.
	s.waitCleanup()
	s.call("POST", s.path+"/archive", nil, 200)
	s.waitPack(filepath.Base(s.path))
	steps := toolSteps(s.view(s.path))
	read := slices.IndexFunc(steps, func(c conversation.Step) bool { return c.Name == "read" })
	if d := s.toolStep(s.path, steps[read].ID); !strings.Contains(d.Output, "Check the project files.") {
		t.Fatalf("what the other model read, from the archive: %+v", d)
	}
}

// holdHandedWork has words of the person come while a command of the other model runs, then lets the work go on and stops it.
func holdHandedWork(t *testing.T, s *chatSession, provider chatProvider, repo, text, now string) {
	t.Helper()
	s.from(provider, "chat").reply <- handOver(text)
	press := testdir.Call("shell", "command", "node press.cjs")
	r := s.from(provider, "other")
	if got := s.view(s.path).Activity; !strings.HasSuffix(got, " · Number the pages") {
		t.Fatalf("what the person sees meanwhile: %q", got)
	}
	r.reply <- testdir.Reply(press)
	s.call("POST", s.chatAskPath("shell"), conversation.Answer{Decision: "allow_once"}, 200)
	waitConsole(t, s.events, "output of the command", func() bool {
		c := s.view(s.path).Progress.Command
		return c != nil && c.Last == "Press started"
	})
	s.chatQueue(now, false)
	r = s.from(provider, "chat")
	if out := testdir.ToolOutput(r.input, ""); !testdir.HasMessage(r.input, "user", now) || strings.HasPrefix(out, "error: ") || !strings.Contains(out, "continue=1") {
		t.Fatalf("the work when words came: %q", out)
	}
	r.reply <- testdir.Text("It has begun.")
	r = s.heldOpen(provider)
	if last := r.input.Items[len(r.input.Items)-1]; !strings.Contains(last.Text, "continue=1") {
		t.Fatalf("the reply ends with the work held: %+v", last)
	}
	if jobs := s.view(s.path).Jobs; len(jobs) != 1 {
		t.Fatalf("the command of the held work does not go on: %+v", jobs)
	}
	r.reply <- handOver("Go on.", "continue", 1)
	r = s.from(provider, "other")
	if out := testdir.ToolOutput(r.input, press.CallID); !strings.HasPrefix(out, "id=1\n") || !testdir.HasMessage(r.input, "user", "Go on.") {
		t.Fatalf("the other model does not go on: %+v", r.input.Items)
	}
	testdir.Write(t, filepath.Join(repo, "finish"), "")
	waitConsole(t, s.events, "the end of the command", func() bool { return len(s.view(s.path).Jobs) == 0 })
	r.reply <- testdir.CallReply("read", "path", "CLAUDE.md")
	if r = s.from(provider, "other"); !testdir.ContainsText(r.input, "Press finished") {
		t.Fatalf("the other model did not hear how its command ended: %+v", r.input.Items)
	}
	s.chatInterrupt()
}
