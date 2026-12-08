package main_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func (s *chatSession) chatPermissionPath(tool string) string {
	s.t.Helper()
	var p *conversation.Pending
	waitConsole(s.t, s.events, tool+" permission", func() bool {
		p = s.view(s.path).Pending
		return p != nil && p.Tool == tool
	})
	return s.path + "/permissions/" + p.ID
}

func (s *chatSession) chatStopEvent() string {
	s.t.Helper()
	for {
		select {
		case e, ok := <-s.events:
			if !ok {
				s.t.Fatal("console event stream closed before the stop notice")
			}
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
		case <-time.After(15 * time.Second):
			s.t.Fatal("no progress waiting for the stop notice")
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
func TestChatTaskNotice(t *testing.T) {
	t.Parallel()
	repo := projectRepo(t)
	// The detached Task stops during preparation, before it needs a sandbox worker.
	testdir.Write(t, filepath.Join(repo, "theora.gate.json"), `{"checks":[]}`)
	if _, err := testdir.Git(repo, "commit", "-am", "Remove all checks"); err != nil {
		t.Fatal(err)
	}
	provider := make(chatProvider)
	s := chatStart(t, repo, provider.chatServe)
	s.sendMessage(s.path, "Register the cover Task and write a handover note.")
	register := testdir.Call("task_add", "base", "main", "outcome", "Produce a cover",
		"criteria", []map[string]string{{"text": "The cover is ready", "verify": "review"}},
		"out_of_scope", []string{"Printing"})
	write := testdir.Call("write", "path", "handover.txt", "content", "Cover commissioned.")
	receive(t, provider, "conversation request").reply <- testdir.Reply(register, write)
	receive(t, provider, "conversation request").reply <- testdir.CallReply("verdict", "missing", []string{})
	allow := map[string]string{"decision": "allow_once"}
	s.call("POST", s.chatPermissionPath("task_add"), allow, 200)
	notice := s.chatStopNotice()
	const followup = "What happened to the cover Task?"
	s.sendMessage(s.path, followup)
	s.call("POST", s.chatPermissionPath("write"), allow, 200)
	next := receive(t, provider, "conversation request")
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
