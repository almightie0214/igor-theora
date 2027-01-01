package main_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// plainCard waits for the card of a word until it says in plain words what it asks.
func (c *sandboxChat) plainCard() conversation.Pending {
	c.t.Helper()
	var p conversation.Pending
	c.sandboxWait("plain words", func(v conversation.View) bool {
		if v.Pending != nil {
			p = *v.Pending
		}
		return p.Plain != nil && !p.Plain.Writing
	})
	return p
}

// line is what the list of conversations says of the latest.
func (c *sandboxChat) line() string {
	c.t.Helper()
	var list []struct{ Attention conversation.Attention }
	if err := json.Unmarshal(c.call("GET", "/api/conversations", nil, 200), &list); err != nil || len(list) == 0 {
		c.t.Fatalf("list of conversations: %v", err)
	}
	return list[0].Attention.Line
}

// Behavior: every card asks a question that a person answers who reads no code, and says whether going back takes it back.
// A model apart from the conversation writes it for a command and a change of a file, from what these do, the scripts that
// they run and what was said right before. The lists and the record have the question too.
func TestConversationPlainCards(t *testing.T) {
	t.Parallel()
	judge := testdir.Fixed(scoreReply("read_only", 0.1))
	c := actionConsole(t, testdir.Steps(judge, judge, judge))
	for path, text := range map[string]string{"tool.py": "print('makes photos smaller')", "tidy.py": "shutil.rmtree('out')", ".gitignore": "out/\n", "out/list.txt": "only here"} {
		testdir.Write(t, filepath.Join(c.repo, path), text)
	}
	c.sandboxOpen()
	answered := func(word string, p conversation.Pending, decision, ask string) {
		t.Helper()
		if got := c.line(); got != ask {
			t.Errorf("%s: the list says %q, want %q", word, got, ask)
		}
		c.sandboxAnswer(p, decision)
		c.sandboxResult(word)
		if view := string(c.call("GET", c.path, nil, 200)); !strings.Contains(view, ask) {
			t.Errorf("%s: the record does not say %q", word, ask)
		}
	}
	// What the backup leaves out is told, and that it may not come back where the command or its script names it.
	for command, want := range map[string]conversation.Plain{
		"python tool.py": {Undo: "all", Undoing: "바뀐 파일을 실행하기 전으로 되돌릴 수 있습니다. 백업하지 않는 폴더(out)는 빠집니다."},
		"rm -rf out":     {Undo: "some", Undoing: "백업하지 않는 폴더(out)에서 지워지거나 바뀐 것은 되돌리지 못할 수 있습니다. 다른 곳에서 바뀐 파일은 실행하기 전으로 되돌릴 수 있습니다."},
		"python tidy.py": {Undo: "some", Undoing: "백업하지 않는 폴더(out)에서 지워지거나 바뀐 것은 되돌리지 못할 수 있습니다. 다른 곳에서 바뀐 파일은 실행하기 전으로 되돌릴 수 있습니다."},
	} {
		c.sandboxSend("Run "+command, testdir.Reply(codex.Item{Kind: "message", Role: "assistant", Text: "The page loads slowly."}, testdir.Call("shell", "command", command)))
		p := c.plainCard()
		want.Ask, want.Does = "May it: "+command, "The page loads slowly."
		if script, ok := strings.CutPrefix(command, "python "); ok {
			want.Changes = map[string]string{"tool.py": "print('makes photos smaller')", "tidy.py": "shutil.rmtree('out')"}[script]
		}
		if *p.Plain != want || !p.Ease {
			t.Errorf("card of %s: %+v, want %+v", command, *p.Plain, want)
		}
		answered("Run "+command, p, "deny", want.Ask)
	}

	c.sandboxSend("Write it", testdir.CallReply("write", "path", "out/hours.txt", "content", "nine to five"))
	p := c.plainCard()
	if p.Plain.Ask != "May it: out/hours.txt" || p.Plain.Undo != "all" || p.Plain.Undoing != "이 파일을 지금 상태로 되돌릴 수 있습니다." || !p.Ease {
		t.Errorf("card of a file: %+v", p.Plain)
	}
	// The person has it stop asking of what can be taken back.
	c.call("PUT", c.path+"/mode", map[string]string{"mode": "auto"}, 200)
	answered("Write it", p, "allow_once", p.Plain.Ask)
	hours := filepath.Join(c.repo, "out", "hours.txt")
	checkOutside(t, "allowed", map[string]string{hours: "nine to five"})
	c.sandboxSend("Change it", testdir.CallReply("edit", "path", "out/hours.txt", "old", "nine", "new", "ten"))
	c.sandboxResult("Change it")
	checkOutside(t, "without a card", map[string]string{hours: "ten to five"})

	// What a page says changes nothing here, and Theora can ask about it by itself.
	c.sandboxSend("Look it up", testdir.CallReply("web_read", "url", "https://bread.test/hours", "question", "When does it open?"))
	p = c.sandboxPending()
	if w := p.Plain; w.Writing || w.Ask != "bread.test의 글을 읽어도 될까요?" || w.Does != "찾는 것: When does it open?" || w.Undo != "" || p.Ease {
		t.Errorf("card of a page: %+v", w)
	}
	answered("Look it up", p, "deny", p.Plain.Ask)
}

// Behavior: a card that no model could put in plain words tells why, and the lists and the record name the command itself. In
// a folder without Git it tells that new files stay.
func TestConversationCardWithoutWords(t *testing.T) {
	t.Parallel()
	assistant := make(chatProvider)
	home, profile := configuredHome(t)
	console := startConsole(t, home, profile, testdir.ProviderServer(t, testdir.ModelHandler(t, assistant.chatServe)))
	c := &sandboxChat{testConsole: console, home: home, profile: profile, repo: testdir.New(t), eventsCh: console.events(t.Context(), ""), provider: assistant}
	c.sandboxOpen()
	c.sandboxSend("Write it", testdir.CallReply("shell", "command", "echo bread > hours.txt"))
	p := c.plainCard()
	if p.Plain.Failed == "" || p.Plain.Ask == "" || p.Plain.Undo != "some" || !strings.Contains(p.Plain.Undoing, "새로 생긴 파일은 직접 지워야 합니다") {
		t.Errorf("card: %+v", p.Plain)
	}
	if got := c.line(); got != "echo bread > hours.txt" {
		t.Errorf("the list says %q", got)
	}
	c.sandboxAnswer(p, "deny")
	c.sandboxResult("Write it")
}

// Behavior: the phone hears of a card once it is in plain words. It hears of it all the same when these do not come.
func TestConversationCardNotice(t *testing.T) {
	t.Parallel()
	assistant := make(chatProvider)
	explain, pushed := make(chan struct{}), make(chan struct{}, 8)
	model := testdir.ModelHandler(t, assistant.chatServe)
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "push.example.test" {
			w.WriteHeader(http.StatusCreated)
			pushed <- struct{}{}
			return
		}
		data, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(data))
		if bytes.Contains(data, []byte("submit_explanation")) {
			select {
			case <-explain:
			case <-r.Context().Done():
				return
			}
		}
		model(w, r)
	})
	home, profile := configuredHome(t)
	console := startConsole(t, home, profile, server)
	c := &sandboxChat{testConsole: console, home: home, profile: profile, repo: projectRepo(t), eventsCh: console.events(t.Context(), ""), provider: assistant}
	c.call("POST", "/api/push/subscribe", map[string]string{"endpoint": "https://push.example.test/phone"}, 200)
	c.sandboxOpen()
	told := func() (body string) {
		t.Helper()
		var notices []struct{ Body string }
		c.get("/api/push/notices", &notices)
		for _, n := range notices {
			body += n.Body
		}
		return body
	}
	ask := func(word string) conversation.Pending {
		t.Helper()
		c.sandboxSend(word, testdir.CallReply("shell", "command", "echo bread > hours.txt"))
		p := c.sandboxPending()
		if got := told(); got != "" {
			t.Fatalf("the phone heard before the card was in plain words: %q", got)
		}
		return p
	}
	p := ask("Write it")
	explain <- struct{}{}
	receive(t, pushed, c.eventsCh, "the notice in plain words")
	if got := told(); got != "May it: echo bread > hours.txt" {
		t.Errorf("notice: %q", got)
	}
	c.sandboxAnswer(p, "deny")
	c.sandboxResult("Write it")
	p = ask("Write it again")
	receive(t, pushed, c.eventsCh, "the notice without them")
	if got := told(); got != "이 명령을 실행해도 될까요?" {
		t.Errorf("late notice: %q", got)
	}
	c.sandboxAnswer(p, "deny")
	c.sandboxResult("Write it again")
}
