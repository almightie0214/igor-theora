package main_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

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

// Behavior 18: a Task's landing or stop notice appears in the conversation that commissioned it.
func TestSRTChatTaskNotice(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	repo := projectRepo(t)
	// The definition is valid for registration, but the detached Task will fail its first check.
	const command = "echo cover-check-tail && git show HEAD:cover-missing.txt"
	testdir.Write(t, filepath.Join(repo, "theora.gate.json"), `{"checks":[{"run":"`+command+`"}]}`)
	if _, err := testdir.Git(repo, "commit", "-am", "Require a missing cover"); err != nil {
		t.Fatal(err)
	}
	provider := make(chatProvider)
	home, profile := configuredHome(t)
	s := chatConnect(t, home, profile, projectRepo(t), testdir.ByModel(map[string]testdir.Answer{
		"chat":   provider.chatServe,
		"review": testdir.Turns(testdir.CallReply("verdict", "missing", []string{})),
	}))
	s.chatReady(provider)
	s.sendMessage(s.path, "Register the cover Task and write a handover note.")
	register := testdir.Call("task_add", "title", "Book cover", "repo", repo, "base", "main", "outcome", "Produce a cover",
		"criteria", []map[string]string{{"text": "The cover is ready", "verify": "review"}},
		"out_of_scope", []string{"Printing"})
	write := testdir.Call("write", "path", "handover.txt", "content", "Cover commissioned.")
	receive(t, provider, s.events, "conversation request").reply <- testdir.Reply(register, write)
	allow := map[string]string{"decision": "allow_once"}
	s.call("POST", s.chatAskPath("task_add"), allow, 200)
	notice := s.chatStopNotice()
	if !strings.Contains(notice, command) || !strings.Contains(notice, "fatal:") {
		t.Fatalf("stop notice lacked command or output: %s", notice)
	}
	tasks := s.view(s.path).Tasks
	var detail store.ConsoleDetail
	s.get("/api/tasks/"+tasks[0].ID, &detail)
	if detail.Summary.Stop == nil || !strings.Contains(*detail.Summary.Stop, "fatal:") || len(detail.Sessions) != 0 {
		t.Fatalf("expected a stop before any Task session: %+v", detail)
	}
	const followup = "What happened to the cover Task?"
	s.chatAskPath("write")
	s.sendMessage(s.path, followup)
	next := receive(t, provider, s.events, "conversation request")
	count := 0
	outputs := map[string]bool{}
	for _, item := range next.input.Items {
		if item.Kind == "function_call_output" {
			outputs[item.CallID] = true
		}
		if item.Role == "user" && item.Text == notice {
			if !outputs[register.CallID] || !outputs[write.CallID] {
				t.Fatal("notice arrived before the outstanding tool results")
			}
			count++
		}
	}
	if count != 1 || !testdir.HasMessage(next.input, "user", followup) {
		t.Fatalf("expected the follow-up and one notice, got %d notices", count)
	}
	next.reply <- testdir.Text("The cover Task stopped.")
	s.chatAnswer(followup, "stopped")
}
