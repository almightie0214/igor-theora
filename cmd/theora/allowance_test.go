package main_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
	c := actionConsole(t, testdir.Steps(denied, denied, denied))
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
	c.call("POST", fmt.Sprintf("%s/steps/%d/allow", c.path, blocked()[1].ID), nil, 200)
	receive(t, c.provider, c.eventsCh, "second turn").reply <- testdir.Text("No need any more.")
	c.sandboxWait("end of the second turn", func(v conversation.View) bool {
		return v.Status == "idle" && slices.ContainsFunc(v.Items, func(i conversation.Item) bool { return i.Text == "No need any more." })
	})
	c.sandboxSend("Replace it again", write("again"))
	c.sandboxResult("Replace it again")
	saved("after")
	c.call("POST", fmt.Sprintf("%s/steps/%d/allow", c.path, toolSteps(c.view(c.path))[1].ID), nil, 400)
}
