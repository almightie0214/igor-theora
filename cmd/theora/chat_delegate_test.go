package main_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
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

// The conversation model reads the harness record of what the work model actually did, corrects the work through the
// checkpoint pause, and can stop it explicitly.
func TestChatWorkCheckpointRecord(t *testing.T) {
	t.Parallel()
	s, provider, repo, _ := handing(t)
	s.path = s.createConversation(repo, "Do the work.")
	r := s.from(provider, "chat")
	if !testdir.HasTool(r.input, "delegate_record") {
		t.Fatal("the conversation model was not given delegate_record")
	}
	r.reply <- handOver("Do it.", "checkpoint", 2)
	s.from(provider, "other").reply <- testdir.CallReply("read", "path", "CLAUDE.md")
	s.from(provider, "other").reply <- testdir.CallReply("write", "path", "pages.txt", "content", "1\n2\n")
	s.call("POST", s.chatAskPath("write"), conversation.Answer{Decision: "allow_once"}, 200)
	r = s.from(provider, "chat")
	checkText(t, testdir.ToolOutput(r.input, ""), "중간 점검", "하네스 기록: 도구 호출 2회", "pages.txt +2 -0")
	r.reply <- testdir.CallReply("delegate_record", "work", 1)
	r = s.from(provider, "chat")
	list := testdir.ToolOutput(r.input, "")
	checkText(t, list, "pages.txt", "write")
	n := stepNumber(t, list, "write")
	r.reply <- testdir.CallReply("delegate_record", "work", 1, "step", n)
	r = s.from(provider, "chat")
	checkText(t, testdir.ToolOutput(r.input, ""), "입력:", "pages.txt", "출력:")
	// Correcting the instruction continues the paused work in the same session.
	r.reply <- handOver("Use another name.", "continue", 1)
	r2 := s.from(provider, "other")
	if !testdir.HasMessage(r2.input, "user", "Use another name.") {
		t.Fatalf("the corrected instruction did not reach the work model: %+v", r2.input.Items)
	}
	r2.reply <- testdir.Text("Changed.")
	r = s.from(provider, "chat")
	checkText(t, testdir.ToolOutput(r.input, ""), "Changed.")
	r.reply <- testdir.Text("Finished.")
	s.chatFinish("Do the work.")
}

// checkText fails when text lacks any of the wanted parts.
func checkText(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in %q", want, text)
		}
	}
}

// stepNumber reads the event number of the newest execution of a tool from a delegate_record list.
func stepNumber(t *testing.T, list, tool string) int {
	t.Helper()
	for _, line := range strings.Split(list, "\n") {
		if rest, ok := strings.CutPrefix(line, "#"); ok && strings.Contains(line, tool) {
			id, _, _ := strings.Cut(rest, " ")
			n, err := strconv.Atoi(id)
			if err != nil {
				t.Fatal(err)
			}
			return n
		}
	}
	t.Fatalf("no step of %s in %q", tool, list)
	return 0
}

// Choosing to work directly in the conversation model leaves no delegate tool or guidance, and keeps that choice when the model
// changes, while another conversation keeps its own.
func TestChatDirectWorkChoice(t *testing.T) {
	t.Parallel()
	s, provider, repo, _ := handing(t)
	s.path = s.createConversation(repo, "Directly.")
	var view struct {
		Model config.ChatTarget `json:"model"`
	}
	s.get(s.path, &view)
	if view.Model.Delegate != nil {
		t.Fatalf("default choice should follow the roles: %+v", view.Model.Delegate)
	}
	// A new conversation inherits the last conversation's choice whether to hand work over.
	s.call("PUT", s.path+"/model", config.ChatTarget{Target: modelTarget("openai", "chat"), Delegate: new(bool)}, 200)
	s.get(s.path, &view)
	if view.Model.Delegate == nil || *view.Model.Delegate {
		t.Fatalf("the conversation's choice: %+v", view.Model.Delegate)
	}
	// The running turn still gets its tools from the conversation's current choice.
	s.from(provider, "chat").reply <- testdir.Text("Done.")
	s.chatFinish("Directly.")
	s.sendMessage(s.path, "Check.")
	r := s.from(provider, "chat")
	if testdir.HasTool(r.input, "delegate") || testdir.HasTool(r.input, "delegate_record") || strings.Contains(r.input.Instructions, "delegate") {
		t.Fatalf("direct mode still offers delegation: %+v", r.input.Tools)
	}
	r.reply <- testdir.Text("Checked.")
	s.chatFinish("Check.")
	// A new conversation in the same project keeps the last choice, and the existing one keeps its own.
	second := s.createConversation(repo, "New one.")
	var next struct {
		Model config.ChatTarget `json:"model"`
	}
	s.get(second, &next)
	if next.Model.Delegate == nil || *next.Model.Delegate {
		t.Fatalf("the new conversation did not keep the last choice: %+v", next.Model.Delegate)
	}
	first := s.path
	s.path = second
	s.from(provider, "chat").reply <- testdir.Text("New done.")
	s.chatFinish("New one.")
	s.call("PUT", first+"/model", config.ChatTarget{Target: modelTarget("openai", "chat"), Delegate: new(true)}, 200)
	s.call("PUT", second+"/model", modelTarget("openai", "chat"), 200)
	view.Model = config.ChatTarget{}
	s.get(second, &view)
	if view.Model.Delegate == nil || *view.Model.Delegate {
		t.Fatalf("changing the model lost the conversation's choice: %+v", view.Model.Delegate)
	}
}

// A risky mass deletion is held after permission. Continue alone does not run it, a corrected instruction checks again, only
// approve_change with the same change runs that one change, and stopping leaves the file untouched.
func TestChatRiskyDeleteNeedsApprove(t *testing.T) {
	t.Parallel()
	s, provider, repo, _ := handing(t)
	body := strings.Repeat("line\n", 40)
	testdir.Write(t, filepath.Join(repo, "keep.txt"), body)
	s.path = s.createConversation(repo, "Clean up.")
	r := s.from(provider, "chat")
	r.reply <- handOver("Clear keep.txt.")
	s.from(provider, "other").reply <- testdir.CallReply("write", "path", "keep.txt", "content", "")
	s.call("POST", s.chatAskPath("write"), conversation.Answer{Decision: "allow_once"}, 200)
	r = s.from(provider, "chat")
	checkText(t, testdir.ToolOutput(r.input, ""), "보류", "keep.txt", "approve_change=true")
	if got, err := os.ReadFile(filepath.Join(repo, "keep.txt")); err != nil || string(got) != body {
		t.Fatalf("held change ran: %v %q", err, got)
	}
	// Continue without approve does not allow the held change: the retry is held again.
	r.reply <- handOver("Go on.", "continue", 1)
	s.from(provider, "other").reply <- testdir.CallReply("write", "path", "keep.txt", "content", "")
	s.call("POST", s.chatAskPath("write"), conversation.Answer{Decision: "allow_once"}, 200)
	r = s.from(provider, "chat")
	checkText(t, testdir.ToolOutput(r.input, ""), "보류", "keep.txt")
	if got, err := os.ReadFile(filepath.Join(repo, "keep.txt")); err != nil || string(got) != body {
		t.Fatalf("continue alone ran the held change: %v %q", err, got)
	}
	// Approval of one path never grants the same deletion in another file.
	testdir.Write(t, filepath.Join(repo, "another.txt"), body)
	r.reply <- handOver("Only keep.txt.", "continue", 1, "approve_change", true)
	s.from(provider, "other").reply <- testdir.CallReply("write", "path", "another.txt", "content", "")
	s.call("POST", s.chatAskPath("write"), conversation.Answer{Decision: "allow_once"}, 200)
	r = s.from(provider, "chat")
	checkText(t, testdir.ToolOutput(r.input, ""), "보류", "another.txt")
	if got, err := os.ReadFile(filepath.Join(repo, "another.txt")); err != nil || string(got) != body {
		t.Fatalf("approval applied to another file: %v %q", err, got)
	}
	// Stopping leaves the file as it was.
	r.reply <- handOver("Stop here.", "continue", 1, "stop", true)
	r = s.from(provider, "chat")
	checkText(t, testdir.ToolOutput(r.input, ""), "중단")
	if got, err := os.ReadFile(filepath.Join(repo, "keep.txt")); err != nil || string(got) != body {
		t.Fatalf("stop changed the file: %v %q", err, got)
	}
	r.reply <- testdir.Text("Stopped.")
	s.chatFinish("Clean up.")

	// approve_change together with continue lets exactly the held change run, after the person's permission again.
	s.path = s.createConversation(repo, "Clear again.")
	r = s.from(provider, "chat")
	r.reply <- handOver("Clear keep.txt.")
	s.from(provider, "other").reply <- testdir.CallReply("write", "path", "keep.txt", "content", "")
	s.call("POST", s.chatAskPath("write"), conversation.Answer{Decision: "allow_once"}, 200)
	r = s.from(provider, "chat")
	checkText(t, testdir.ToolOutput(r.input, ""), "보류", "keep.txt")
	r.reply <- handOver("Approved.", "continue", 1, "approve_change", true)
	s.from(provider, "other").reply <- testdir.CallReply("write", "path", "keep.txt", "content", "")
	s.call("POST", s.chatAskPath("write"), conversation.Answer{Decision: "allow_once"}, 200)
	s.from(provider, "other").reply <- testdir.Text("Cleared.")
	r = s.from(provider, "chat")
	checkText(t, testdir.ToolOutput(r.input, ""), "작업 1이 끝남")
	if got, err := os.ReadFile(filepath.Join(repo, "keep.txt")); err != nil || string(got) != "" {
		t.Fatalf("approved change did not run: %v %q", err, got)
	}
	r.reply <- testdir.Text("Done.")
	s.chatFinish("Clear again.")
}
