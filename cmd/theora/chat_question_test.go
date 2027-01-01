package main_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/store"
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

// Behavior D1-D3: the assistant's question appears in the conversation and its waiting
// list entry, rejected answers leave it open, and selections and a written answer
// reach the next model request and remain in the history.
func TestSRTChatAnswerQuestion(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	provider := make(chatProvider)
	s := chatControlled(t, projectRepo(t), provider)
	told := make(chan notice, 1)
	app := json.NewDecoder(s.desktopRequest("GET", "events").Body)
	go func() {
		var event struct{ Notice *notice }
		for event.Notice == nil {
			if app.Decode(&event) != nil {
				return
			}
		}
		told <- *event.Notice
	}()
	s.sendMessage(s.path, "Choose the next step.")
	req := receive(t, provider, s.events, "model request")
	// A question brings back at once the conversation the person put off.
	s.call("PUT", s.path+"/snooze", map[string]any{"until": time.Now().Add(time.Hour)}, 200)
	if list := s.atWork(); len(list) != 1 || list[0].Kind != "turn" {
		t.Fatalf("work while it answers: %+v", list)
	}
	req.reply <- testdir.CallReply("ask_human", "questions", cardQuestions())
	path := s.chatAskPath("ask_human")
	// The lists tell what answers while the first turn still goes on.
	if got, chosen := s.answeredBy(s.path), s.view(s.path).Model.Provider; !slices.Equal(got, []string{chosen}) {
		t.Fatalf("what answers in the first turn: %v, want %s", got, chosen)
	}
	if list := s.atWork(); len(list) != 1 || list[0].Kind != "ask" || list[0].Line != "어떤 표지로 할까요?" {
		t.Fatalf("work while it asks: %+v", list)
	}
	checkQuestionCard(t, s, receive(t, told, s.events, "notice of the question"))
	rejectAnswers(t, s, path)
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

type notice struct{ Path, Title, Body string }

func checkQuestionCard(t *testing.T, s *chatSession, told notice) {
	t.Helper()
	v := s.view(s.path)
	p := v.Pending
	if v.Status != "asking" || p == nil || p.Kind != "question" || p.Action != "" || !reflect.DeepEqual(p.Questions, cardQuestions()) {
		t.Fatalf("question card: %+v", p)
	}
	at := s.waitAttention(s.events, s.path, "wait")
	if at.Ask != p.ID || at.Kind != "question" || at.Line != "어떤 표지로 할까요?" {
		t.Fatalf("list: %+v", at)
	}
	// Looking at the conversation does not settle a question.
	s.call("POST", "/api/seen", map[string]any{"ids": []string{v.ID}}, 200)
	if again := s.waitAttention(s.events, s.path, "wait"); again != at {
		t.Fatalf("list after a look: %+v", again)
	}
	// Archiving many at once leaves it out.
	if out := s.call("POST", "/api/archives", map[string]any{"ids": []string{v.ID}}, 200); string(bytes.TrimSpace(out)) != `{"done":[],"sides":0}` {
		t.Fatalf("archived a question: %s", out)
	}
	if told != (notice{"/c/" + v.ID, "답을 기다림 · " + v.Title, at.Line}) {
		t.Fatalf("notice outside the console: %+v", told)
	}
	askEvent(t, v, "question", p.ID, "")
}

func rejectAnswers(t *testing.T, s *chatSession, path string) {
	t.Helper()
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

// Behavior: an answer of one's own takes files, which the model reads right after it. What the person writes in the
// message box meanwhile stays.
func TestSRTChatAnswerWithFiles(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	s, provider, path := openQuestion(t)
	var note store.WordFile
	if err := json.Unmarshal(s.call("POST", path+"/files?name=list.txt", []byte("a map and an index"), 200), &note); err != nil {
		t.Fatal(err)
	}
	box := map[string]any{"text": "half written", "files": s.attach(s.path, codex.File{Name: "own.txt", Data: []byte("kept")})}
	s.call("PUT", s.path+"/drafts", map[string]any{"input": box}, 200)
	qs := cardQuestions()
	s.call("POST", path, conversation.Answer{Decision: "answer", Answers: map[string][]string{qs[0].Question: {"이 그림처럼"}, qs[1].Question: {}},
		Files: map[string][]store.WordFile{qs[1].Question: {note}}}, 200)
	next := receive(t, provider, s.events, "answered request")
	if !strings.Contains(testdir.ToolOutput(next.input, ""), "직접 씀: 이 그림처럼") || !strings.Contains(next.input.Items[len(next.input.Items)-1].Text, "a map and an index") {
		t.Fatalf("the model did not get the answer with its file: %+v", next.input.Items)
	}
	next.reply <- testdir.Text("인쇄하겠습니다.")
	s.waitReply(s.events, s.path, "인쇄하겠습니다.")
	if d := s.drafts(s.path).Input; d.Text != "half written" || len(d.Files) != 1 || string(s.call("GET", s.path+"/drafts/files/"+d.Files[0].Stored, nil, 200)) != "kept" {
		t.Fatalf("message box after the answer: %+v", d)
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
		{"one option", func(q []conversation.Question) []conversation.Question { q[0].Options = q[0].Options[:1]; return q }},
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
	for _, tool := range []string{"ask_human", "shell", "search"} {
		t.Run(tool, func(t *testing.T) {
			t.Parallel()
			testdir.SRT(t)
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
