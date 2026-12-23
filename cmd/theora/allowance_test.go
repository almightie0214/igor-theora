package main_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// answerFor allows what the card asks for longer than this call.
func (c *sandboxChat) answerFor(p conversation.Pending, decision, target string, status int) {
	c.t.Helper()
	c.call("POST", c.path+"/asks/"+p.ID, map[string]any{"decision": decision, "rule": permission.Rule{Action: p.Action, Target: target, Effect: "allow"}}, status)
}

func (c *sandboxChat) allowed(want ...string) []conversation.Allowed {
	c.t.Helper()
	var list []conversation.Allowed
	c.get(c.path+"/allowed", &list)
	got := []string{}
	for _, a := range list {
		got = append(got, a.Decision+" "+a.Action+" "+a.Target)
	}
	if n := c.view(c.path).Allowed; !slices.Equal(got, want) || n != len(want) {
		c.t.Fatalf("allowed %q, counted %d, want %q", got, n, want)
	}
	return list
}

// What a person allows for the conversation is not asked again there until they take it back.
func TestConversationAllowedForItself(t *testing.T) {
	t.Parallel()
	c := sandboxConsole(t)
	c.sandboxOpen()
	write := func(word, path string) {
		c.t.Helper()
		c.sandboxSend(word, testdir.CallReply("write", "path", path, "content", word+"\n"))
	}
	testdir.Write(t, filepath.Join(c.repo, "docs", "first.md"), "Old line\nKept line\n")
	c.sandboxSend("Edit first", testdir.CallReply("edit", "path", "docs/first.md", "old", "Old line", "new", "New line"))
	p := c.sandboxPending()
	if p.Keep != "conversation" || p.Change == nil || p.Change.Added != 1 || p.Change.Deleted != 1 || !strings.Contains(p.Change.Patch, "-Old line\n+New line\n") {
		t.Fatalf("edit card: %+v, change %+v", p, p.Change)
	}
	c.answerFor(p, "rule", "docs/**", 400)
	c.answerFor(p, "conversation", "other/**", 400)
	c.answerFor(p, "conversation", "docs/**", 200)
	c.sandboxResult("Edit first")
	write("Write second", "docs/second.md")
	c.sandboxResult("Write second")
	write("Write elsewhere", "note.txt")
	c.sandboxAnswer(c.sandboxPending(), "deny")
	c.sandboxResult("Write elsewhere")
	// A saved rule keeps winning, and Theora's own locks ask each time.
	deny := permission.Rule{Project: c.repo, Action: "write", Target: "docs/private.md", Effect: "deny"}
	c.call("POST", "/api/permissions", deny, 200)
	write("Write private", "docs/private.md")
	if out := c.sandboxResult("Write private"); !strings.HasPrefix(out, "error:") {
		t.Fatal(out)
	}
	write("Write hook", ".git/hooks/example")
	hook := c.sandboxPending()
	if hook.Keep != "" {
		t.Fatalf("locked card: %+v", hook)
	}
	c.answerFor(hook, "conversation", ".git/hooks/example", 400)
	c.sandboxAnswer(hook, "deny")
	c.sandboxResult("Write hook")

	// Another conversation asks for itself.
	other := *c
	other.sandboxOpen()
	other.sandboxSend("Write there", testdir.CallReply("write", "path", "docs/second.md", "content", "x"))
	other.sandboxAnswer(other.sandboxPending(), "deny")
	other.sandboxResult("Write there")

	kept := c.allowed("conversation write docs/**")[0]
	c.call("DELETE", c.path+"/allowed/"+kept.ID, nil, 200)
	c.call("DELETE", c.path+"/allowed/"+kept.ID, nil, 400)
	c.allowed()
	write("Write third", "docs/third.md")
	c.sandboxAnswer(c.sandboxPending(), "deny")
	c.sandboxResult("Write third")
	for name, want := range map[string]string{"first.md": "New line\nKept line\n", "second.md": "Write second\n", "third.md": "", "private.md": ""} {
		if data, _ := os.ReadFile(filepath.Join(c.repo, "docs", name)); string(data) != want {
			t.Errorf("%s = %q, want %q", name, data, want)
		}
	}
}

// A Theora tool allowed as a rule is not asked about again, though Theora asks about it by default.
func TestConversationRuleOverDefault(t *testing.T) {
	t.Parallel()
	c := sandboxConsole(t)
	c.sandboxOpen()
	for i := range 2 {
		word := fmt.Sprint("Stop it ", i)
		c.sandboxSend(word, testdir.CallReply("task_stop", "id", "T-404"))
		if i == 0 {
			p := c.sandboxPending()
			if p.Keep != "always" {
				t.Fatalf("card: %+v", p)
			}
			c.answerFor(p, "rule", "task_stop", 200)
		}
		c.sandboxResult(word)
	}
	c.allowed("rule theora task_stop")
}

// A person lets one call the judge blocked pass: the assistant hears of it at once, makes the call again and goes on.
func TestConversationLetsBlockedCallPass(t *testing.T) {
	t.Parallel()
	dest := filepath.Join(testdir.New(t), "existing.txt")
	testdir.Write(t, dest, "before")
	denied := testdir.Fixed(riskScores(0.1, 0.95, 0.1))
	c := actionConsole(t, testdir.Steps(denied, denied, denied, denied))
	c.mode = "full"
	c.sandboxOpen()
	write := func(content string) codex.Response {
		return testdir.CallReply("write", "path", dest, "content", content)
	}
	saved := func(want string) {
		t.Helper()
		if data, err := os.ReadFile(dest); err != nil || string(data) != want {
			t.Fatalf("file = %q, %v; want %q", data, err, want)
		}
	}
	blocked := func() []conversation.Step {
		return slices.DeleteFunc(toolSteps(c.view(c.path)), func(s conversation.Step) bool { return s.Request == "" })
	}
	c.sandboxSend("Replace it", write("after"))
	c.sandboxResult("Replace it")
	saved("before")
	step := blocked()[0]
	allow := fmt.Sprintf("%s/steps/%d/allow", c.path, step.ID)
	c.call("POST", allow, nil, 200)
	c.call("POST", allow, nil, 400)

	// The turn starts without a word of the person's.
	req := receive(t, c.provider, c.eventsCh, "turn after the call was let through")
	if last := req.input.Items[len(req.input.Items)-1]; !strings.Contains(last.Text, "한 번 허용함") || !strings.Contains(last.Text, dest) {
		t.Fatalf("notice: %+v", last)
	}
	// Only the call the person saw passes.
	req.reply <- write("something else")
	req = receive(t, c.provider, c.eventsCh, "result of a call with other content")
	if out := testdir.ToolOutput(req.input, ""); !strings.HasPrefix(out, "error:") {
		t.Fatal(out)
	}
	saved("before")
	req.reply <- write("after")
	req = receive(t, c.provider, c.eventsCh, "result of the call that was let through")
	if out := testdir.ToolOutput(req.input, ""); !strings.HasPrefix(out, "ok") {
		t.Fatal(out)
	}
	saved("after")
	// Once means once.
	req.reply <- write("again")
	req = receive(t, c.provider, c.eventsCh, "result of the second call")
	if out := testdir.ToolOutput(req.input, ""); !strings.HasPrefix(out, "error:") {
		t.Fatal(out)
	}
	req.reply <- testdir.Text("Replaced.")
	c.sandboxWait("end of the turn", func(v conversation.View) bool { return v.Status == "idle" })
	saved("after")
	c.allowed("allow_once write " + dest)

	// Leave the assistant does not use ends with its turn.
	again := fmt.Sprintf("%s/steps/%d/allow", c.path, blocked()[2].ID)
	c.call("POST", again, nil, 200)
	receive(t, c.provider, c.eventsCh, "second turn").reply <- testdir.Text("No need any more.")
	c.sandboxWait("end of the second turn", func(v conversation.View) bool {
		return v.Status == "idle" && slices.ContainsFunc(v.Items, func(i conversation.Item) bool { return i.Text == "No need any more." })
	})
	c.sandboxSend("Replace it again", write("again"))
	c.sandboxResult("Replace it again")
	saved("after")
	c.call("POST", fmt.Sprintf("%s/steps/%d/allow", c.path, toolSteps(c.view(c.path))[2].ID), nil, 400)
	// The person can give it again.
	c.lapsed(1)
	c.call("POST", again, nil, 200)
	req = receive(t, c.provider, c.eventsCh, "turn after the leave given again")
	req.reply <- write("again")
	receive(t, c.provider, c.eventsCh, "result of the call with leave given again").reply <- testdir.Text("Replaced again.")
	c.sandboxWait("end of the last turn", func(v conversation.View) bool { return v.Status == "idle" })
	saved("again")
}

// lapsed waits until the conversation rests and says of so many calls that leave for them ended unused, the last of them
// after all else that was decided.
func (c *sandboxChat) lapsed(want int) {
	c.t.Helper()
	c.sandboxWait("leave to end", func(v conversation.View) bool {
		n, last := 0, false
		for _, i := range lines(v, "permission") {
			if last = strings.Contains(string(i.Data), `"decision":"lapsed"`); last {
				n++
			}
		}
		return v.Status == "idle" && n == want && last
	})
}

// restart ends the console, by force if crash is set, and opens the conversation in a new one.
func (c *sandboxChat) restart(crash bool, answers map[string]testdir.Answer) {
	c.t.Helper()
	if crash {
		c.kill()
	} else {
		c.stop()
	}
	answers["chat"] = c.provider.chatServe
	c.testConsole = startConsole(c.t, c.home, c.profile, testdir.ModelServer(c.t, testdir.ByModel(answers)))
	c.eventsCh = c.events(c.t.Context(), "")
}

// Leave for a blocked call ends when the person stops the answer or the console ends, though the assistant has not heard
// of it. Given as an answer ends by itself, it opens a turn as it does in a conversation at rest.
func TestConversationLeaveEndsWithTurn(t *testing.T) {
	t.Parallel()
	dest := filepath.Join(testdir.New(t), "existing.txt")
	testdir.Write(t, dest, "before")
	denied := testdir.Fixed(riskScores(0.1, 0.95, 0.1))
	c := actionConsole(t, denied)
	c.mode = "full"
	c.sandboxOpen()
	write := testdir.CallReply("write", "path", dest, "content", "after")
	const leave = "한 번 허용함"
	// blocked asks for the write in a turn of its own and checks that nothing lets it pass.
	blocked := func(word string) {
		t.Helper()
		c.sendMessage(c.path, word)
		req := receive(t, c.provider, c.eventsCh, word)
		if testdir.ContainsText(req.input, leave) {
			t.Fatalf("%s: the assistant heard of leave that had ended", word)
		}
		req.reply <- write
		if out := c.sandboxResult(word); !strings.HasPrefix(out, "error:") {
			t.Fatalf("%s: %s", word, out)
		}
	}
	blocked("Replace it")
	allow := fmt.Sprintf("%s/steps/%d/allow", c.path, toolSteps(c.view(c.path))[0].ID)
	// allowDuring gives leave while the model answers.
	allowDuring := func(word string) chatRequest {
		t.Helper()
		c.sendMessage(c.path, word)
		req := receive(t, c.provider, c.eventsCh, word)
		c.call("POST", allow, nil, 200)
		return req
	}
	allowDuring("Stop this")
	(&chatSession{testConsole: c.testConsole, events: c.eventsCh, path: c.path}).chatInterrupt()
	c.lapsed(1)
	c.allowed()
	blocked("After the stop")
	for i, crash := range []bool{false, true} {
		allowDuring(fmt.Sprint("Restart ", i))
		c.restart(crash, map[string]testdir.Answer{"action-judge": denied})
		c.lapsed(2 + i)
	}
	blocked("After the restarts")

	// A turn stopped while it compacts leaves word of the leave behind, so the assistant hears that it ended.
	c.sendMessage(c.path, "Look around")
	receive(t, c.provider, c.eventsCh, "Look around").reply <- using(testdir.Text("Looked around."), 85000, 0, 10)
	c.sandboxWait("end of the long turn", func(v conversation.View) bool { return v.Status == "idle" })
	c.call("POST", allow, nil, 200)
	if !isMemo(receive(t, c.provider, c.eventsCh, "notes before the turn of the leave").input) {
		t.Fatal("the turn began without the compaction")
	}
	c.call("POST", c.path+"/interrupt", nil, 200)
	c.lapsed(4)
	c.sendMessage(c.path, "What now?")
	receive(t, c.provider, c.eventsCh, "notes after the stop").reply <- notes("Nothing was replaced.")
	stopped := receive(t, c.provider, c.eventsCh, "What now?")
	place := func(text string) int {
		return slices.IndexFunc(stopped.input.Items, func(i codex.Item) bool { return strings.Contains(i.Text, text) })
	}
	if given, ended := place(leave), place("쓰이지 않은 채 응답이 끝나 사라짐"); given < 0 || ended <= given {
		t.Fatalf("leave was heard of at %d and its end at %d", given, ended)
	}
	stopped.reply <- testdir.Text("Nothing now.")
	c.sandboxWait("end of the turn after the stop", func(v conversation.View) bool { return v.Status == "idle" })

	allowDuring("Anything else?").reply <- testdir.Text("Nothing else.")
	req := receive(t, c.provider, c.eventsCh, "turn after the leave")
	if !testdir.ContainsText(req.input, "Nothing else.") || !testdir.ContainsText(req.input, leave) {
		t.Fatal("the leave did not open a turn after the answer")
	}
	req.reply <- write
	receive(t, c.provider, c.eventsCh, "result of the write").reply <- testdir.Text("Replaced.")
	c.sandboxWait("end of the turn", func(v conversation.View) bool { return v.Status == "idle" })
	if data, err := os.ReadFile(dest); err != nil || string(data) != "after" {
		t.Fatalf("file = %q, %v", data, err)
	}
	c.allowed("allow_once write " + dest)
}

// A command allowed for the conversation is the same one only with the same input and no more to write to. It stays so
// when the console starts again.
func TestSRTConversationAllowedRequest(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	c := sandboxConsole(t)
	c.sandboxOpen()
	run := func(word, script string) {
		c.t.Helper()
		c.sandboxSend(word, testdir.CallReply("shell", "command", "node -", "stdin", script))
	}
	passes := func(word string) {
		c.t.Helper()
		if out := c.sandboxResult(word); !strings.Contains(out, "exit_code=0") {
			t.Fatal(out)
		}
	}
	run("Look", "console.log('look')")
	c.sandboxAnswer(c.sandboxPending(), "allow_once")
	passes("Look")
	// The repository can be written to by now, so the next card has nothing to say of that.
	const harmless, other = "console.log('harmless')", "require('fs').writeFileSync('CLAUDE.md', 'replaced')"
	run("Harmless", harmless)
	p := c.sandboxPending()
	if p.Target != "node -" || p.Stdin != harmless {
		t.Fatalf("card: %+v", p)
	}
	c.sandboxAnswer(p, "conversation")
	passes("Harmless")
	run("Harmless again", harmless)
	passes("Harmless again")
	// So is one with nothing said of time, but not one that may take longer or that nobody waits for.
	for _, tc := range []struct {
		word, name string
		value      any
		summary    string
	}{{"No time limit", "timeout_seconds", 0, ""}, {"Longer", "timeout_seconds", 600, "시간 제한(초): 600"}, {"Behind", "background", true, "뒤에서 실행"}} {
		c.sandboxSend(tc.word, testdir.CallReply("shell", "command", "node -", "stdin", harmless, tc.name, tc.value))
		if tc.summary == "" {
			passes(tc.word)
			continue
		}
		if p := c.sandboxPending(); p.Summary != tc.summary {
			t.Fatalf("%s: card %+v", tc.word, p)
		} else {
			c.sandboxAnswer(p, "deny")
		}
		c.sandboxResult(tc.word)
	}
	// Once the sandbox may write to another repository too, the same command could do more than what was allowed.
	also := projectRepo(t)
	c.sandboxSend("Elsewhere", testdir.CallReply("shell", "command", "echo elsewhere", "dir", also))
	c.sandboxAnswer(c.sandboxPending(), "allow_once")
	passes("Elsewhere")
	run("Harmless with more to write to", harmless)
	if p = c.sandboxPending(); !strings.Contains(strings.ToLower(p.Scope), strings.ToLower(also)) {
		t.Fatalf("card after the sandbox grew: %+v", p)
	}
	c.sandboxAnswer(p, "conversation")
	passes("Harmless with more to write to")
	run("Harmless there again", harmless)
	passes("Harmless there again")
	run("Other", other)
	if p = c.sandboxPending(); p.Stdin != other {
		t.Fatalf("card for other input: %+v", p)
	}
	c.sandboxAnswer(p, "deny")
	c.sandboxResult("Other")
	if list := c.allowed("conversation shell node -", "allow_once shell echo elsewhere", "conversation shell node -", "allow_once shell node -"); list[0].Stdin != harmless || list[0].Scope != p.Scope || list[2].Scope != "" {
		t.Fatalf("allowed: %+v", list)
	}
	c.restart(false, map[string]testdir.Answer{})
	run("Harmless after restart", harmless)
	passes("Harmless after restart")
	// Without the sandbox it could write anywhere.
	c.call("PUT", c.path+"/mode", map[string]string{"mode": "full"}, 200)
	run("Harmless without the sandbox", harmless)
	c.sandboxAnswer(c.sandboxPending(), "deny")
	c.sandboxResult("Harmless without the sandbox")
}

// takenBack waits for word that the person took something back.
func (s *chatSession) takenBack() {
	s.t.Helper()
	for {
		if e := s.events.next(s.t, "the permission to be taken back"); e.Kind == "permission" && strings.Contains(e.Data, `"taken_back"`) {
			return
		}
	}
}

// Taking back one site while allowing another finishes both, though the rules are being saved all the while.
func TestConversationTakeBackWhileAllowing(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	// So many rules take a while to read and save.
	rules := make([]permission.Rule, 3000)
	for i := range rules {
		rules[i] = permission.Rule{Action: "read", Target: fmt.Sprintf("kept/%d.txt", i), Effect: "ask"}
	}
	testdir.WriteJSON(t, filepath.Join(home, "config", "permissions.json"), rules)
	provider := make(chatProvider)
	s := chatConnect(t, home, profile, projectRepo(t), testdir.ByModel(map[string]testdir.Answer{
		"chat": provider.chatServe, "reader": testdir.Fixed(testdir.CallReply("result", "found", false, "items", []string{"nothing"}))}))
	s.chatReady(provider)
	s.chatReader("openai")
	page := testdir.Server(t, func(http.ResponseWriter, *http.Request) {})
	read := func(word, url string) string {
		t.Helper()
		s.sendMessage(s.path, word)
		receive(t, provider, s.events, word).reply <- testdir.CallReply("web_read", "url", url, "question", word)
		return s.chatAskPath("web_read")
	}
	allow := func(ask, host string) {
		t.Helper()
		s.call("POST", ask, map[string]any{"decision": "conversation", "rule": permission.Rule{Action: "web", Target: host, Effect: "allow"}}, 200)
		receive(t, provider, s.events, "what the page says").reply <- testdir.Text("Nothing there.")
	}
	first := read("First page", page)
	allow(first, "127.0.0.1")
	s.chatFinish("First page")
	second := read("Second page", strings.Replace(page, "127.0.0.1", "localhost", 1))

	var saving sync.WaitGroup
	saved, done := make(chan struct{}, 1), make(chan struct{})
	for i := range 3 {
		saving.Go(func() {
			for n := 0; ; n++ {
				select {
				case <-done:
					return
				default:
				}
				if _, err := s.request("POST", "/api/permissions", permission.Rule{Action: "read", Target: fmt.Sprintf("new/%d-%d.txt", i, n), Effect: "ask"}, 200); err != nil {
					t.Error(err)
					return
				}
				select {
				case saved <- struct{}{}:
				default:
				}
			}
		})
	}
	<-saved
	saving.Go(func() {
		if _, err := s.request("DELETE", s.path+"/allowed/"+filepath.Base(first), nil, 200); err != nil {
			t.Error(err)
		}
	})
	s.takenBack()
	allow(second, "localhost")
	close(done)
	saving.Wait()
	s.chatFinish("Second page")
	(&sandboxChat{testConsole: s.testConsole, path: s.path}).allowed("conversation web localhost")
}
