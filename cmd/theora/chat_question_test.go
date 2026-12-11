package main_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func cardQuestions() []conversation.Question {
	return []conversation.Question{
		{Header: "표지", Question: "어떤 표지로 할까요?", Options: []conversation.QuestionOption{{Label: "파랑", Description: "파란 표지", Preview: "파란 시안"}, {Label: "초록", Description: "초록 표지"}}},
		{Header: "인쇄", Question: "무엇을 인쇄할까요?", MultiSelect: true, Options: []conversation.QuestionOption{{Label: "지도", Description: "지도 한 장"}, {Label: "목차", Description: "목차 한 장"}}},
	}
}

func (s *chatSession) modelCall(provider chatProvider, call codex.Item) {
	s.t.Helper()
	s.sendMessage(s.path, "Choose the next step.")
	req := receive(s.t, provider, s.events, "model request")
	if !testdir.HasTool(req.input, call.Name) {
		s.t.Fatalf("missing tool %s", call.Name)
	}
	req.reply <- testdir.Reply(call)
}

func openQuestion(t *testing.T) (*chatSession, chatProvider, string) {
	t.Helper()
	provider := make(chatProvider)
	s := chatControlled(t, projectRepo(t), provider)
	s.modelCall(provider, testdir.Call("ask_human", "questions", cardQuestions()))
	return s, provider, s.chatAskPath("ask_human")
}

type cardEvent struct {
	ID  string
	Seq int
	conversation.Answer
}

func askEvent(t *testing.T, view conversation.View, kind, id, decision string) cardEvent {
	t.Helper()
	for _, item := range view.Items {
		if item.Kind != kind {
			continue
		}
		var data cardEvent
		if err := json.Unmarshal(item.Data, &data); err != nil {
			t.Fatal(err)
		}
		if data.ID == id && data.Decision == decision {
			return data
		}
	}
	t.Fatalf("missing %s event for %s (%s)", kind, id, decision)
	return cardEvent{}
}

// Behavior D1: the assistant's question appears in the conversation and its waiting list entry.
func TestSRTChatQuestionCard(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	s, _, _ := openQuestion(t)
	v := s.view(s.path)
	p := v.Pending
	if v.Status != "asking" || p == nil || p.Kind != "question" || p.Action != "" || !reflect.DeepEqual(p.Questions, cardQuestions()) {
		t.Fatalf("question card: %+v", p)
	}
	var rows []conversation.ListEntry
	s.get("/api/conversations", &rows)
	if len(rows) != 1 || rows[0].Status != "asking" || rows[0].AskID != p.ID || rows[0].AskKind != "question" || rows[0].AskSummary != "표지 · 인쇄" {
		t.Fatalf("list: %+v", rows)
	}
	askEvent(t, v, "question", p.ID, "")
}

// Behavior D2: selections and a written answer reach the next model request and remain in the history.
func TestSRTChatAnswerQuestion(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	s, provider, path := openQuestion(t)
	qs := cardQuestions()
	answers := map[string][]string{qs[0].Question: {"파랑"}, qs[1].Question: {"지도", "목차", "색인도 한 장"}}
	s.call("POST", path, conversation.Answer{Decision: "answer", Answers: answers}, 200)
	next := receive(t, provider, s.events, "answered request")
	want := "사람의 답:\n- \"어떤 표지로 할까요?\" = \"파랑\"\n- \"무엇을 인쇄할까요?\" = \"지도, 목차, 직접 씀: 색인도 한 장\""
	if testdir.ToolOutput(next.input, "") != want {
		t.Fatal(testdir.ToolOutput(next.input, ""))
	}
	next.reply <- testdir.Text("인쇄하겠습니다.")
	s.waitReply(s.events, s.path, "인쇄하겠습니다.")
	v := s.view(s.path)
	a := askEvent(t, v, "question", filepath.Base(path), "answer")
	if v.Pending != nil || !reflect.DeepEqual(a.Answers, answers) {
		t.Fatalf("recorded answer: %+v", a)
	}
}

// Behavior D3: rejected answers leave the same question open.
func TestSRTChatRejectQuestionAnswer(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	s, _, path := openQuestion(t)
	qs := cardQuestions()
	for _, a := range []conversation.Answer{
		{Decision: "allow_once"}, {Decision: "answer", Answers: map[string][]string{qs[0].Question: {"파랑"}}},
		{Decision: "answer", Answers: map[string][]string{qs[0].Question: {"파랑", "초록"}, qs[1].Question: {"지도"}}},
		{Decision: "answer", Answers: map[string][]string{qs[0].Question: {" "}, qs[1].Question: {"지도"}}},
	} {
		s.call("POST", path, a, 400)
		v := s.view(s.path)
		if v.Pending == nil || v.Pending.ID != filepath.Base(path) || v.Status != "asking" {
			t.Fatal("rejected reply closed card")
		}
	}
}

// Behavior D4: each invalid question returns a tool error without publishing a card.
func TestSRTChatInvalidQuestion(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	provider := make(chatProvider)
	s := chatControlled(t, projectRepo(t), provider)
	s.sendMessage(s.path, "Prepare questions.")
	req := receive(t, provider, s.events, "model request")
	for _, tc := range []struct {
		name   string
		change func([]conversation.Question) []conversation.Question
	}{
		{"no questions", func(q []conversation.Question) []conversation.Question { return q[:0] }},
		{"five questions", func(q []conversation.Question) []conversation.Question { return slices.Repeat(q[:1], 5) }},
		{"empty question", func(q []conversation.Question) []conversation.Question { q[0].Question = " "; return q }},
		{"duplicate questions", func(q []conversation.Question) []conversation.Question { q[1].Question = q[0].Question; return q }},
		{"empty header", func(q []conversation.Question) []conversation.Question { q[0].Header = ""; return q }},
		{"long header", func(q []conversation.Question) []conversation.Question {
			q[0].Header = strings.Repeat("가", 13)
			return q
		}},
		{"one option", func(q []conversation.Question) []conversation.Question { q[0].Options = q[0].Options[:1]; return q }},
		{"five options", func(q []conversation.Question) []conversation.Question {
			q[0].Options = slices.Repeat(q[0].Options[:1], 5)
			return q
		}},
		{"empty label", func(q []conversation.Question) []conversation.Question { q[0].Options[0].Label = ""; return q }},
		{"empty description", func(q []conversation.Question) []conversation.Question { q[0].Options[0].Description = ""; return q }},
		{"duplicate label", func(q []conversation.Question) []conversation.Question {
			q[0].Options[1].Label = q[0].Options[0].Label
			return q
		}},
		{"other", func(q []conversation.Question) []conversation.Question { q[0].Options[0].Label = "기타"; return q }},
		{"write in", func(q []conversation.Question) []conversation.Question {
			q[0].Options[0].Label = "직접 쓰기"
			return q
		}},
		{"long question", func(q []conversation.Question) []conversation.Question {
			q[0].Question = strings.Repeat("가", 301)
			return q
		}},
		{"long label", func(q []conversation.Question) []conversation.Question {
			q[0].Options[0].Label = strings.Repeat("가", 41)
			return q
		}},
		{"long description", func(q []conversation.Question) []conversation.Question {
			q[0].Options[0].Description = strings.Repeat("가", 301)
			return q
		}},
		{"long preview", func(q []conversation.Question) []conversation.Question {
			q[0].Options[0].Preview = strings.Repeat("가", 4001)
			return q
		}},
	} {
		req.reply <- testdir.CallReply("ask_human", "questions", tc.change(cardQuestions()))
		req = receive(t, provider, s.events, tc.name)
		v := s.view(s.path)
		if !strings.HasPrefix(testdir.ToolOutput(req.input, ""), "error: ") || v.Pending != nil || slices.ContainsFunc(v.Items, func(i conversation.Item) bool { return i.Kind == "question" }) {
			t.Fatal(tc.name)
		}
	}
	req.reply <- testdir.Text("Finished.")
}

// Behavior D5: immediate words answer questions, deny commands and end a search at its first file prompt.
func TestSRTChatImmediateWordsCloseCard(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	for _, tool := range []string{"ask_human", "shell", "search"} {
		t.Run(tool, func(t *testing.T) {
			repo := projectRepo(t)
			provider := make(chatProvider)
			s := chatControlled(t, repo, provider)
			call := testdir.Call("ask_human", "questions", cardQuestions())
			kind, output := "question", "사람이 고르지 않고 말을 보냄. 바로 뒤의 사람 말을 답으로 읽는다."
			if tool != "ask_human" {
				kind, output = "permission", "error: 사람이 허락하지 않고 말을 보냄. 바로 뒤의 사람 말을 읽는다."
				call = testdir.Call("shell", "command", "echo denied > marker.txt")
			}
			if tool == "search" {
				for _, name := range []string{"a.txt", "b.txt"} {
					testdir.Write(t, filepath.Join(repo, name), "needle")
					s.call("POST", "/api/permissions", map[string]string{"project": repo, "action": "read", "target": name, "effect": "ask"}, 200)
				}
				call = testdir.Call("search", "path", ".", "glob", "*.txt", "pattern", "needle")
			}
			s.modelCall(provider, call)
			path := s.chatAskPath(tool)
			if kind == "permission" {
				s.call("POST", path, conversation.Answer{Decision: "answer"}, 400)
			}
			if tool == "search" {
				s.chatQueue("Change plans.", true)
				s.chatDelivery("Change plans.", "now")
			} else {
				s.chatQueue("Change plans.", false)
			}
			next := receive(t, provider, s.events, "next request after words")
			if !strings.Contains(testdir.ToolOutput(next.input, ""), output) || !testdir.HasMessage(next.input, "user", "Change plans.") {
				t.Fatalf("%s: wrong tool result or missing words", tool)
			}
			v := s.view(s.path)
			if v.Pending != nil || v.Status != "working" {
				t.Fatalf("after words: %s", v.Status)
			}
			a := askEvent(t, v, kind, filepath.Base(path), "words")
			if !slices.ContainsFunc(v.Items, func(it conversation.Item) bool {
				return it.Kind == "human" && it.Text == "Change plans." && it.Seq == a.Seq
			}) {
				t.Fatal("answer does not point to the delivered word")
			}
			if _, err := os.Stat(filepath.Join(repo, "marker.txt")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("refused command: %v", err)
			}
			next.reply <- testdir.Text("Changed.")
		})
	}
}

// Behavior D6: end-of-turn words stay queued while either kind of card is open.
func TestSRTChatDeferredWordsKeepCard(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	for _, tc := range []struct {
		call          codex.Item
		kind, summary string
	}{
		{testdir.Call("ask_human", "questions", cardQuestions()), "question", "표지 · 인쇄"},
		{testdir.Call("write", "path", "note.txt", "content", "note"), "permission", "파일 쓰기 note.txt · 허락 묻기"},
	} {
		provider := make(chatProvider)
		s := chatControlled(t, projectRepo(t), provider)
		s.modelCall(provider, tc.call)
		path := s.chatAskPath(tc.call.Name)
		s.chatQueue("Afterwards.", true)
		v := s.view(s.path)
		if v.Status != "asking" || v.Pending == nil || v.Pending.ID != filepath.Base(path) || len(v.Waiting) != 1 || v.Waiting[0].Delivery != "later" {
			t.Fatal("deferred word changed the card or left the queue")
		}
		if !slices.ContainsFunc(v.Items, func(it conversation.Item) bool { return it.Kind == tc.kind && it.Text == tc.summary }) {
			t.Errorf("conversation history is missing %q", tc.summary)
		}
	}
}

// Behavior D7: interrupting a question cancels the card and ends the turn.
func TestSRTChatStopQuestion(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	s, provider, path := openQuestion(t)
	s.chatInterrupt()
	v := s.view(s.path)
	if v.Pending != nil {
		t.Fatal("stopped question is still open")
	}
	askEvent(t, v, "question", filepath.Base(path), "canceled")
	s.sendMessage(s.path, "Start again.")
	next := receive(t, provider, s.events, "next turn")
	if !strings.Contains(testdir.ToolOutput(next.input, ""), "error: 사람이 멈춤") {
		t.Fatal("missing interrupted tool result")
	}
	next.reply <- testdir.Text("OK.")
}
