package main_test

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func (s *chatSession) chatAskPath(tool string) string {
	s.t.Helper()
	var p *conversation.Pending
	waitConsole(s.t, s.events, tool+" card", func() bool {
		p = s.view(s.path).Pending
		return p != nil && p.Tool == tool
	})
	return s.path + "/asks/" + p.ID
}

func (s *chatSession) chatStopEvent() string {
	s.t.Helper()
	for {
		e := receive(s.t, s.events, nil, "the stop notice")
		if e.Kind != "turn" {
			continue
		}
		var turn struct {
			Conversation, Role string
			Data               struct{ Text string }
		}
		if err := json.Unmarshal([]byte(e.Data), &turn); err != nil {
			s.t.Fatal(err)
		}
		if "/api/conversations/"+turn.Conversation == s.path && turn.Role == "notice" && strings.Contains(turn.Data.Text, "멈춤") {
			return turn.Data.Text
		}
	}
}

func (s *chatSession) chatStopNotice() string {
	s.t.Helper()
	notice := s.chatStopEvent()
	detail := s.view(s.path)
	if len(detail.Tasks) != 1 || detail.Tasks[0].Status != "stopped" || !strings.Contains(notice, detail.Tasks[0].ID) {
		s.t.Fatalf("stop notice %q does not match the commissioned Task", notice)
	}
	count := 0
	for _, item := range detail.Items {
		if item.Kind == "notice" && item.Text == notice {
			count++
		}
	}
	if count != 1 {
		s.t.Fatalf("stop notice appears %d times in the conversation history", count)
	}
	return notice
}

type commissioned struct {
	*chatSession
	provider        chatProvider
	home, profile   string
	model           string
	notice          string
	register, write codex.Item
}

// commissionStoppingTask registers a Task that stops at its first check while the turn that
// registered it still waits on a permission card.
func commissionStoppingTask(t *testing.T) commissioned {
	repo := projectRepo(t)
	// The definition is valid for registration, but the detached Task will fail its first check.
	const command = "echo cover-check-tail && git show HEAD:cover-missing.txt"
	testdir.Write(t, filepath.Join(repo, "theora.gate.json"), `{"checks":[{"run":"`+command+`"}]}`)
	if _, err := testdir.Git(repo, "commit", "-am", "Require a missing cover"); err != nil {
		t.Fatal(err)
	}
	c := commissioned{provider: make(chatProvider)}
	c.home, c.profile = configuredHome(t)
	c.model = testdir.ModelServer(t, testdir.ByModel(map[string]testdir.Answer{
		"chat":   c.provider.chatServe,
		"review": testdir.Turns(testdir.CallReply("verdict", "missing", []string{})),
	}))
	console := startConsole(t, c.home, c.profile, c.model)
	c.chatSession = &chatSession{testConsole: console, events: console.events(t.Context(), "")}
	c.path = console.createConversation(projectRepo(t), "Hello")
	c.chatReady(c.provider)
	c.sendMessage(c.path, "Register the cover Task and write a handover note.")
	c.register = testdir.Call("task_add", "title", "Book cover", "repo", repo, "base", "main", "outcome", "Produce a cover",
		"criteria", []map[string]string{{"text": "The cover is ready", "verify": "review"}},
		"out_of_scope", []string{"Printing"})
	c.write = testdir.Call("write", "path", "handover.txt", "content", "Cover commissioned.")
	receive(t, c.provider, c.events, "conversation request").reply <- testdir.Reply(c.register, c.write)
	allow := map[string]string{"decision": "allow_once"}
	c.call("POST", c.chatAskPath("task_add"), allow, 200)
	c.notice = c.chatStopNotice()
	if !strings.Contains(c.notice, command) || !strings.Contains(c.notice, "fatal:") {
		t.Fatalf("stop notice lacked command or output: %s", c.notice)
	}
	tasks := c.view(c.path).Tasks
	var detail store.ConsoleDetail
	c.get("/api/tasks/"+tasks[0].ID, &detail)
	if detail.Summary.Stop == nil || !strings.Contains(*detail.Summary.Stop, "fatal:") || len(detail.Sessions) != 0 {
		t.Fatalf("expected a stop before any Task session: %+v", detail)
	}
	c.chatAskPath("write")
	return c
}

// report checks that the notice alone opens a turn and that its answer follows the notice.
func (c commissioned) report(t *testing.T, s *testConsole, events <-chan consoleEvent) {
	t.Helper()
	request := receive(t, c.provider, events, "report request")
	items := request.input.Items
	count := 0
	outputs := map[string]bool{}
	for _, item := range items {
		if item.Kind == "function_call_output" {
			outputs[item.CallID] = true
		}
		if item.Role == "user" && item.Text == c.notice {
			if !outputs[c.register.CallID] || !outputs[c.write.CallID] {
				t.Fatal("notice arrived before the outstanding tool results")
			}
			count++
		}
	}
	if last := items[len(items)-1]; count != 1 || last.Role != "user" || last.Text != c.notice {
		t.Fatalf("expected the report turn to open with one notice and no human word, got %d notices and %+v", count, last)
	}
	request.reply <- testdir.Text("The cover Task stopped: its check could not find cover-missing.txt.")
	waitConsole(t, events, "the report after the stop notice", func() bool {
		v := s.view(c.path)
		at := slices.IndexFunc(v.Items, func(i conversation.Item) bool { return i.Kind == "notice" && i.Text == c.notice })
		return v.Status == "idle" && at >= 0 && slices.ContainsFunc(v.Items[at+1:], func(i conversation.Item) bool {
			return i.Kind == "assistant" && strings.Contains(i.Text, "cover-missing.txt")
		})
	})
}

// Behavior 18: a Task's landing or stop notice appears in the conversation that commissioned it,
// and the assistant reports it as soon as its turn ends, without waiting for the person's next word.
func TestSRTChatTaskNotice(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	c := commissionStoppingTask(t)
	c.call("POST", c.path+"/interrupt", nil, 200)
	c.report(t, c.testConsole, c.events)
}

// A notice that came while no console ran is reported when the next console starts.
func TestSRTChatTaskNoticeAfterRestart(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	c := commissionStoppingTask(t)
	c.stop()
	next := startConsole(t, c.home, c.profile, c.model)
	c.report(t, next, next.events(t.Context(), ""))
}
