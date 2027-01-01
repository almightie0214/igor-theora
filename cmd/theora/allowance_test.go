package main_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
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
	// Going back in the conversation neither gives again what was taken back nor keeps what was allowed since.
	for _, before := range []string{"Write hook", "Write fourth"} {
		c.goBack(c.path, startedTurn(t, c.view(c.path), before), "talk", 200)
		c.allowed()
		write("Write fourth", "docs/fourth.md")
		p = c.sandboxPending()
		c.answerFor(p, "conversation", "docs/**", 200)
		c.sandboxResult("Write fourth")
		c.allowed("conversation write docs/**")
	}
	// Neither does a conversation that forks off have it.
	view := c.view(c.path)
	var fork struct{ ID string }
	if err := json.Unmarshal(c.call("POST", c.path+"/fork", map[string]int64{"answer": lines(view, "assistant")[len(lines(view, "assistant"))-1].ID}, 200), &fork); err != nil {
		t.Fatal(err)
	}
	other.path = "/api/conversations/" + fork.ID
	other.allowed()
	other.sandboxSend("Write from there", testdir.CallReply("write", "path", "docs/fifth.md", "content", "x"))
	other.sandboxAnswer(other.sandboxPending(), "deny")
	other.sandboxResult("Write from there")
	other.allowed()
	c.comparedApart()
}

// comparedApart sees that those that got the same words to be compared do not give each other what a person allowed one of them.
func (c *sandboxChat) comparedApart() {
	c.t.Helper()
	targets := []config.Target{modelTarget("openai", "chat"), modelTarget("openai", "other")}
	c.call("POST", "/api/conversations", map[string]any{"project": c.repo, "text": "Compare", "model": targets[0], "mode": c.mode, "apart": map[string]any{"models": targets}}, 200)
	for range targets {
		receive(c.t, c.provider, c.eventsCh, "both to begin").reply <- testdir.CallReply("write", "path", "docs/sixth.md", "content", "x")
	}
	var rows []conversation.ListEntry
	c.get("/api/conversations", &rows)
	rows = slices.DeleteFunc(rows, func(r conversation.ListEntry) bool { return r.Worktree == nil || r.Worktree.Compared == "" })
	if len(rows) != 2 {
		c.t.Fatalf("compared: %+v", rows)
	}
	one, other := *c, *c
	one.path, other.path = "/api/conversations/"+rows[0].ID, "/api/conversations/"+rows[1].ID
	asked := other.sandboxPending()
	one.answerFor(one.sandboxPending(), "conversation", "docs/**", 200)
	one.sandboxResult("Compare")
	other.allowed()
	if p := other.sandboxPending(); p.ID != asked.ID {
		c.t.Fatalf("asked %+v, now %+v", asked, p)
	}
	other.sandboxAnswer(asked, "deny")
	other.sandboxResult("Compare")
	if _, err := os.Lstat(filepath.Join(rows[1].Folder, "docs", "sixth.md")); !errors.Is(err, os.ErrNotExist) {
		c.t.Fatal("written without leave", err)
	}
}

// A person lets one call the judge blocked pass: the assistant hears of it at once, makes the call again and goes on.
func TestConversationLetsBlockedCallPass(t *testing.T) {
	t.Parallel()
	dest := filepath.Join(testdir.New(t), "existing.txt")
	testdir.Write(t, dest, "before")
	denied := testdir.Fixed(writeScores(0.1, 0.1, 0.95))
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
	// The person can give it again. It also ends, though the assistant has not heard of it, when the person stops the answer,
	// the console is killed or the person goes back in the conversation.
	c.lapsed(1)
	all := blocked()
	again = fmt.Sprintf("%s/steps/%d/allow", c.path, all[len(all)-1].ID)
	for i, end := range []func(){
		(&chatSession{testConsole: c.testConsole, events: c.eventsCh, path: c.path}).chatInterrupt,
		func() {
			c.kill()
			c.testConsole = startConsole(t, c.home, c.profile, testdir.ModelServer(t, testdir.ByModel(map[string]testdir.Answer{"chat": c.provider.chatServe, "action-judge": denied})))
			c.eventsCh = c.events(t.Context(), "")
		},
		func() { c.goBack(c.path, startedTurn(t, c.view(c.path), "Wait 2"), "talk", 200) },
	} {
		word := fmt.Sprint("Wait ", i)
		c.sendMessage(c.path, word)
		receive(t, c.provider, c.eventsCh, word)
		c.call("POST", again, nil, 200)
		end()
		c.lapsed(min(2+i, 3)) // Going back takes the leave with it.
	}
	c.sandboxSend("Replace it at last", write("again"))
	c.sandboxResult("Replace it at last")
	saved("after")
}

// lapsed waits until the conversation rests or was broken off and says of so many calls that leave for them ended unused.
func (c *sandboxChat) lapsed(want int) {
	c.t.Helper()
	waitConsole(c.t, c.eventsCh, "leave to end", func() bool {
		var v conversation.View
		c.get(c.path, &v)
		n := 0
		for _, i := range lines(v, "permission") {
			n += strings.Count(string(i.Data), `"decision":"lapsed"`)
		}
		return (v.Status == "idle" || v.Status == "error") && n == want
	})
}

// The model asks about each pull request that it merges, whatever the person allowed for the conversation.
func TestSRTConversationMergeAsksEachTime(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	c := sandboxConsole(t)
	g := newGitHub(t, c.home, c.profile)
	c.sandboxOpen()
	card := func(word, tool, keep string) conversation.Pending {
		t.Helper()
		c.sandboxSend(word, testdir.CallReply("mcp__github__"+tool, "subject", word))
		p := c.sandboxPending()
		if p.Target != "github/"+tool || p.Keep != keep {
			t.Fatalf("card: %+v", p)
		}
		return p
	}
	c.sandboxAnswer(card("Open one", "create_pull_request", "conversation"), "conversation")
	c.sandboxResult("Open one")
	merge := card("Merge it", "merge_pull_request", "")
	c.call("POST", c.path+"/asks/"+merge.ID, map[string]string{"decision": "conversation"}, 400)
	c.sandboxAnswer(merge, "allow_once")
	c.sandboxResult("Merge it")
	c.sandboxAnswer(card("Merge another", "merge_pull_request", ""), "deny")
	c.sandboxResult("Merge another")
	if want := []string{"create_pull_request", "merge_pull_request"}; !slices.Equal(g.called(), want) {
		t.Fatalf("called %q, want %q", g.called(), want)
	}
}

// A command and a host allowed for the conversation run there without asking. The command is the same one only in the same
// folder, with the same input and no more to write to, and a host that was taken back asks again.
func TestSRTConversationAllowedRequest(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	proxy := testdir.Upstream(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "fixture package") })
	c := sandboxConsole(t, proxy...)
	for _, dir := range []string{"", "copy"} {
		testdir.Write(t, filepath.Join(c.repo, dir, "download.cjs"), testdir.FetchHosts([]string{"node-dist.test"}))
	}
	c.sandboxOpen()
	download := func(word string, more ...any) {
		t.Helper()
		c.sandboxSend(word, testdir.CallReply("shell", append([]any{"command", "node download.cjs"}, more...)...))
	}
	card := func(action string) conversation.Pending {
		t.Helper()
		p := c.sandboxPending()
		if p.Action != action {
			t.Fatalf("card for %s: %+v", action, p)
		}
		return p
	}
	asksAgain := func(word, action string, more ...any) {
		t.Helper()
		download(word, more...)
		c.sandboxAnswer(card(action), "deny")
		if out := c.sandboxResult(word); strings.Contains(out, "fixture package") {
			t.Fatal(out)
		}
	}
	download("Download")
	c.sandboxAnswer(card("shell"), "conversation")
	host := card("web")
	c.answerFor(host, "conversation", host.Target, 200)
	c.sandboxResult("Download")
	download("Download again")
	if out := c.sandboxResult("Download again"); !strings.Contains(out, "fixture package") {
		t.Fatal(out)
	}
	asksAgain("Other folder", "shell", "dir", "copy")
	asksAgain("Other input", "shell", "stdin", "require('fs').writeFileSync('CLAUDE.md', 'replaced')")
	c.call("DELETE", c.path+"/allowed/"+c.allowed("conversation web node-dist.test", "conversation shell node download.cjs")[0].ID, nil, 200)
	asksAgain("Host taken back", "web")
	// Once the sandbox may write to another repository too, the same command could do more than what was allowed.
	c.sandboxSend("Elsewhere", testdir.CallReply("shell", "command", "echo elsewhere", "dir", projectRepo(t)))
	c.sandboxAnswer(card("shell"), "allow_once")
	c.sandboxResult("Elsewhere")
	asksAgain("More to write to", "shell")
}
