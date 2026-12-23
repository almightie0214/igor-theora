package main_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type chatSession struct {
	*testConsole
	events consoleEvents
	path   string
}

func chatConnect(t *testing.T, home, profile, repo string, answer testdir.Answer, env ...string) *chatSession {
	t.Helper()
	c := startConsole(t, home, profile, testdir.ModelServer(t, answer), env...)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	s := &chatSession{testConsole: c, events: c.events(ctx, "")}
	s.path = c.createConversation(repo, "Hello")
	return s
}

func chatOpen(t *testing.T, home, profile, repo string, answer testdir.Answer, env ...string) *chatSession {
	t.Helper()
	s := chatConnect(t, home, profile, repo, answer, env...)
	s.chatFinish("Hello")
	return s
}

func chatControlled(t *testing.T, repo string, provider chatProvider) *chatSession {
	t.Helper()
	home, profile := configuredHome(t)
	s := chatConnect(t, home, profile, repo, provider.chatServe)
	s.chatReady(provider)
	return s
}

func (s *chatSession) chatReady(provider chatProvider) {
	s.t.Helper()
	receive(s.t, provider, s.events, "opening request").reply <- testdir.Text("Ready.")
	s.chatFinish("Hello")
}

func chatStart(t *testing.T, repo string, answer testdir.Answer) *chatSession {
	t.Helper()
	home, profile := configuredHome(t)
	return chatOpen(t, home, profile, repo, answer)
}

func (s *chatSession) chatFinish(question string) conversation.View {
	s.t.Helper()
	var v conversation.View
	title, _, _ := strings.Cut(question, "\n")
	waitConsole(s.t, s.events, "reply to "+title, func() bool {
		v = s.view(s.path)
		if v.Status != "idle" {
			return false
		}
		asked := slices.IndexFunc(v.Items, func(i conversation.Item) bool { return i.Kind == "human" && i.Text == question })
		return asked >= 0 && slices.ContainsFunc(v.Items[asked+1:], func(i conversation.Item) bool { return i.Kind == "assistant" })
	})
	return v
}

func (s *chatSession) chatAnswer(question string, words ...string) {
	s.t.Helper()
	v := s.chatFinish(question)
	for _, i := range slices.Backward(v.Items) {
		if i.Kind == "human" && i.Text == question {
			break
		}
		if i.Kind == "assistant" {
			for _, w := range words {
				if !strings.Contains(i.Text, w) {
					s.t.Fatalf("reply to %q = %q, want %q", question, i.Text, w)
				}
			}
			return
		}
	}
	s.t.Fatalf("missing reply to %q", question)
}

func chatPicture(t *testing.T) codex.Image {
	t.Helper()
	picture := image.NewRGBA(image.Rect(0, 0, 1, 1))
	picture.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, picture); err != nil {
		t.Fatal(err)
	}
	return codex.Image{Mime: "image/png", Data: buf.Bytes()}
}

func (s *chatSession) chatPicture(question string, pic codex.Image) {
	s.t.Helper()
	s.call("POST", s.path+"/messages", map[string]any{"text": question, "files": s.attach(s.path, codex.File{Name: "picture", Data: pic.Data})}, 200)
}

// Behavior 1: browsing project folders shows selectable repositories and refuses links to protected folders.
func TestChatBrowseProjects(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	repo := projectRepo(t)
	parent := filepath.Dir(repo)
	alias := filepath.Join(parent, "private")
	target := filepath.Join(profile, ".theora", "secrets")
	linkFolder(t, alias, target)
	c := startConsole(t, home, profile, "")
	var list conversation.FolderList
	c.get("/api/folders?path="+url.QueryEscape(parent), &list)
	if !slices.ContainsFunc(list.Folders, func(f conversation.Folder) bool { return f.Path == repo && f.Git }) {
		t.Fatalf("missing repository in %+v", list.Folders)
	}
	c.call("GET", "/api/folders?path="+url.QueryEscape(alias), nil, 400)
}

// Behavior 3: asking about an attached image gets a visual answer, the earlier message
// links the original image, and oversized attachments are rejected.
func TestSRTChatImageQuestion(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	pic := chatPicture(t)
	provider := make(chatProvider)
	s := chatControlled(t, projectRepo(t), provider)
	const q = "What color is the pixel?"
	s.chatPicture(q, pic)
	req := receive(t, provider, s.events, "image question")
	if !slices.ContainsFunc(req.input.Items, func(item codex.Item) bool {
		return item.Role == "user" && item.Text == q && slices.ContainsFunc(item.Images, func(img codex.Image) bool {
			p, err := png.Decode(bytes.NewReader(img.Data))
			return err == nil && color.RGBAModel.Convert(p.At(0, 0)) == (color.RGBA{R: 255, A: 255})
		})
	}) {
		t.Fatal("the model did not receive the red pixel")
	}
	req.reply <- testdir.Text("It is red.")
	s.chatAnswer(q, "red")
	items := s.view(s.path).Items
	asked := slices.IndexFunc(items, func(i conversation.Item) bool { return i.Kind == "human" && i.Text == q })
	if asked < 0 || len(items[asked].Images) == 0 {
		t.Fatal("no image link on the earlier message")
	}
	if got := s.call("GET", items[asked].Images[0], nil, 200); !bytes.Equal(got, pic.Data) {
		t.Fatal("attachment differs from the original PNG")
	}
	var large bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.NoCompression}
	if err := encoder.Encode(&large, image.NewGray16(image.Rect(0, 0, 2560, 2048))); err != nil {
		t.Fatal(err)
	}
	s.call("POST", s.path+"/drafts/files?name=large.png", large.Bytes(), 400)
}

// Asking about attached files gets an answer drawn from them. A PDF reaches the model whole, a text
// file as its words whatever Unicode form it was saved in, a notebook as its cells with the picture
// an output holds. The earlier message links each file as it is kept, and after the console
// restarts the model still receives them. A file that is neither a PDF nor text, an empty one and
// text too long to send whole are refused with the reason.
func TestSRTChatFileQuestion(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := configuredHome(t)
	provider := make(chatProvider)
	s := chatConnect(t, home, profile, projectRepo(t), provider.chatServe)
	s.chatReady(provider)
	const q = "What do these files say?"
	pic := chatPicture(t)
	plan := []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n%%EOF\n")
	const seeds = "씨앗 목록\r\n상추, 바질\r\n"
	// Text as Windows tools save it: UTF-16 behind a byte order mark.
	saved := []byte{0xFF, 0xFE}
	for _, unit := range utf16.Encode([]rune(seeds)) {
		saved = binary.LittleEndian.AppendUint16(saved, unit)
	}
	notebook, err := json.Marshal(map[string]any{"nbformat": 4, "cells": []any{
		map[string]any{"cell_type": "markdown", "source": []string{"# Harvest\n", "Count the rows."}},
		map[string]any{"cell_type": "code", "source": "rows = 3\nrows * 4", "outputs": []any{
			map[string]any{"output_type": "execute_result", "data": map[string]any{"text/plain": "12"}},
			map[string]any{"output_type": "display_data", "data": map[string]any{"image/png": base64.StdEncoding.EncodeToString(pic.Data), "text/plain": "<Figure>"}},
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	s.call("POST", s.path+"/messages", map[string]any{"text": q, "files": s.attach(s.path, codex.File{Name: `C:\garden\plan.pdf`, Data: plan}, codex.File{Name: "seeds.txt", Data: saved}, codex.File{Name: "harvest.ipynb", Data: notebook})}, 200)
	received := func(req codex.Request) bool {
		return slices.ContainsFunc(req.Items, func(item codex.Item) bool {
			return item.Role == "user" && strings.HasPrefix(item.Text, q) &&
				strings.Contains(item.Text, "[첨부 파일] seeds.txt\n"+seeds) &&
				strings.Contains(item.Text, "[첨부 파일] harvest.ipynb\n[셀 1 · markdown]\n# Harvest\nCount the rows.\n[셀 2 · code]\nrows = 3\nrows * 4\n[출력]\n12\n[출력 그림 1]\n") &&
				slices.ContainsFunc(item.Files, func(f codex.File) bool {
					return f.Name == "plan.pdf" && f.Mime == codex.MimePDF && bytes.Equal(f.Data, plan)
				}) &&
				slices.ContainsFunc(item.Images, func(img codex.Image) bool { return bytes.Equal(img.Data, pic.Data) })
		})
	}
	req := receive(t, provider, s.events, "question about the files")
	if !received(req.input) {
		t.Fatalf("the model did not receive the attached files: %+v", req.input.Items)
	}
	req.reply <- testdir.Text("Twelve rows, and lettuce with basil.")
	s.chatAnswer(q, "Twelve")
	items := s.view(s.path).Items
	asked := slices.IndexFunc(items, func(i conversation.Item) bool { return i.Kind == "human" && i.Text == q })
	if asked < 0 || len(items[asked].Files) != 3 {
		t.Fatalf("file links on the earlier message: %+v", items)
	}
	for n, want := range []struct {
		name string
		data []byte
	}{{"plan.pdf", plan}, {"seeds.txt", []byte(seeds)}, {"harvest.ipynb", notebook}} {
		link := items[asked].Files[n]
		if got := s.call("GET", link.URL, nil, 200); link.Name != want.name || !bytes.Equal(got, want.data) {
			t.Errorf("kept file %d = %q %q, want %q", n, link.Name, got, want.name)
		}
	}
	for name, tc := range map[string]struct {
		data   []byte
		reason string
	}{
		"sheet.xlsx": {[]byte("PK\x03\x04\x00\xff"), "PDF도 텍스트"},
		"empty.txt":  {nil, "빈 파일"},
		"long.log":   {bytes.Repeat([]byte("a"), 256<<10+1), "256KiB"},
	} {
		if refusal := string(s.call("POST", s.path+"/drafts/files?name="+name, tc.data, 400)); !strings.Contains(refusal, name) || !strings.Contains(refusal, tc.reason) {
			t.Errorf("refusal of %s = %s", name, refusal)
		}
	}
	s.stop()
	s.testConsole = startConsole(t, home, profile, testdir.ModelServer(t, provider.chatServe))
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	s.events = s.testConsole.events(ctx, "")
	const again = "And how many rows?"
	s.sendMessage(s.path, again)
	req = receive(t, provider, s.events, "question after the restart")
	if !received(req.input) {
		t.Fatalf("the model lost the attached files over the restart: %+v", req.input.Items)
	}
	req.reply <- testdir.Text("Twelve.")
	s.chatAnswer(again, "Twelve")
	chatRefusedWhole(t, s, provider)
	chatRefusedFiles(t, s, provider, received, seeds)
	s.stop()
	s.testConsole = startConsole(t, home, profile, testdir.ModelServer(t, provider.chatServe))
	s.events = s.testConsole.events(ctx, "")
	const last = "What is left to read?"
	s.sendMessage(s.path, last)
	chatWithoutRefused(t, s, provider, "question after the second restart") <- testdir.Text("The seed list and the notebook.")
	s.chatAnswer(last, "seed list")
}

// chatCarried is what a request holds: a PDF, its pictures and the words a person sent.
func chatCarried(req codex.Request) (pdf bool, pictures int, text string) {
	for _, item := range req.Items {
		if item.Role != "user" {
			continue
		}
		pdf = pdf || slices.ContainsFunc(item.Files, func(f codex.File) bool { return f.Mime == codex.MimePDF })
		pictures += len(item.Images)
		text += item.Text + "\n"
	}
	return pdf, pictures, text
}

func chatRefuse(req chatRequest, why string) {
	req.refuse <- &testdir.HTTPError{Status: http.StatusBadRequest, Body: `{"error":{"message":"` + why + `"}}`}
}

// chatWithoutRefused takes the next request, which carries neither the refused PDF nor
// the refused picture but says in their place that they never arrived.
func chatWithoutRefused(t *testing.T, s *chatSession, provider chatProvider, what string) chan<- codex.Response {
	t.Helper()
	req := receive(t, provider, s.events, what)
	pdf, pictures, text := chatCarried(req.input)
	if pdf || pictures != 0 || !strings.Contains(text, "[첨부 파일] plan.pdf\n모델 제공자가 이 PDF를 받지 않아") || !strings.Contains(text, "장은 모델 제공자가 받지 않아") {
		t.Fatalf("%s: pdf=%t pictures=%d\n%s", what, pdf, pictures, text)
	}
	return req.reply
}

// A provider that refuses the request whatever it carries leaves the record whole,
// and its first answer shows as the conversation error.
func chatRefusedWhole(t *testing.T, s *chatSession, provider chatProvider) {
	t.Helper()
	s.sendMessage(s.path, "Is anyone there?")
	for _, what := range []string{"the whole request", "the request without the PDF", "the request without the picture", "the request without either"} {
		chatRefuse(receive(t, provider, s.events, what), "no to "+what)
	}
	waitConsole(t, s.events, "the provider's refusal as the conversation error", func() bool {
		var v conversation.View
		s.get(s.path, &v)
		return v.Status == "error" && strings.Contains(v.Error, "no to the whole request")
	})
}

// A provider that refuses an attachment: the person reads that it was refused, the
// attachment leaves the record and the turn goes on without it.
func chatRefusedFiles(t *testing.T, s *chatSession, provider chatProvider, whole func(codex.Request) bool, seeds string) {
	t.Helper()
	const third = "Which seeds were on the list?"
	s.sendMessage(s.path, third)
	req := receive(t, provider, s.events, "question the provider refuses over the PDF")
	if !whole(req.input) {
		t.Fatalf("a request refused whatever it carried changed the record: %+v", req.input.Items)
	}
	chatRefuse(req, "this model does not read files")
	req = receive(t, provider, s.events, "the same question without the PDF")
	pdf, pictures, text := chatCarried(req.input)
	if pdf || pictures == 0 || !strings.Contains(text, third) || !strings.Contains(text, "[첨부 파일] seeds.txt\n"+seeds) ||
		!strings.Contains(text, "[첨부 파일] plan.pdf\n모델 제공자가 이 PDF를 받지 않아") {
		t.Fatalf("request after the refused PDF: pdf=%t pictures=%d\n%s", pdf, pictures, text)
	}
	req.reply <- testdir.Text("Lettuce and basil.")
	s.chatAnswer(third, "Lettuce")
	// The choice of language reaches what the person reads next, and nothing the model reads.
	s.call("PUT", "/api/settings/console", map[string]string{"language": "en"}, 200)
	const fourth = "And what does the picture show?"
	s.sendMessage(s.path, fourth)
	req = receive(t, provider, s.events, "question the provider refuses over the picture")
	if pdf, _, _ := chatCarried(req.input); pdf {
		t.Fatal("the refused PDF went to the provider again")
	}
	chatRefuse(req, "this model does not see images")
	chatWithoutRefused(t, s, provider, "the same question without the picture") <- testdir.Text("I cannot see it.")
	s.chatAnswer(fourth, "cannot see")
	var notices []string
	for _, item := range s.view(s.path).Items {
		if item.Kind == "notice" {
			notices = append(notices, item.Text)
		}
	}
	for _, want := range [][]string{{"기록에서 뺌", "PDF plan.pdf", "this model does not read files"}, {"Left out of the history", "1 picture ", "this model does not see images"}} {
		if !slices.ContainsFunc(notices, func(n string) bool {
			return !slices.ContainsFunc(want, func(w string) bool { return !strings.Contains(n, w) })
		}) {
			t.Errorf("no notice with %q among %q", want, notices)
		}
	}
}

// Behavior 7: editing the conversation's to-do list shows the updated list when reopened.
func TestSRTChatEditTodos(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	s := chatStart(t, projectRepo(t), testdir.Fixed(testdir.Text("Ready.")))
	put := func(items ...map[string]string) { s.call("PUT", s.path+"/todos", map[string]any{"items": items}, 200) }
	put(map[string]string{"body": "Read the brief", "status": "todo"})
	put(map[string]string{"body": "Read the brief", "status": "done"}, map[string]string{"body": "Draw the cover", "status": "doing"})
	got := s.view(s.path).Todos
	if len(got) != 2 || got[0].Body != "Read the brief" || got[0].Status != "done" || got[1].Body != "Draw the cover" || got[1].Status != "doing" {
		t.Fatalf("reopened to-dos = %+v", got)
	}
}

// A reply that would end with to-dos left goes back to the assistant once to settle the list; what truly remains
// stays, and the turn then ends without asking again.
func TestChatTodosAtTurnEnd(t *testing.T) {
	t.Parallel()
	provider := make(chatProvider)
	s := chatControlled(t, projectRepo(t), provider)
	const ask = "Draw the cover and print it."
	todos := func(draw string) codex.Response {
		return testdir.CallReply("todo", "items", []map[string]string{{"body": "Draw the cover", "status": draw}, {"body": "Print the cover", "status": "todo"}})
	}
	s.sendMessage(s.path, ask)
	receive(t, provider, s.events, "plan").reply <- todos("doing")
	receive(t, provider, s.events, "drawing").reply <- testdir.Text("Drew the cover.")
	settle := receive(t, provider, s.events, "to-dos left at the end")
	if !testdir.ContainsText(settle.input, "할 일 2개가 끝나지 않은 채") || !testdir.ContainsText(settle.input, "- Print the cover (todo)") {
		t.Fatal("the assistant was not asked to settle its to-dos")
	}
	settle.reply <- todos("done")
	receive(t, provider, s.events, "settled").reply <- testdir.Text("Printing waits for paper.")
	s.chatAnswer(ask, "Printing waits for paper.")
	got := s.view(s.path).Todos
	if len(got) != 2 || got[0].Status != "done" || got[1].Status != "todo" {
		t.Fatalf("to-dos = %+v", got)
	}
}

// The jump list covers the whole conversation, not just the visible history page.
func TestChatWordOutline(t *testing.T) {
	t.Parallel()
	provider := make(chatProvider)
	s := chatControlled(t, projectRepo(t), provider)
	line := strings.Repeat("말", 121)
	s.sendMessage(s.path, " \r\n  둘째\t  말  \r\n다음 줄")
	req := receive(t, provider, s.events, "second message")
	s.chatQueue("거둘 말", true)
	s.chatDelivery("거둘 말", "withdrawn")
	s.chatQueue(line, false)
	s.call("POST", s.path+"/messages", map[string]any{
		"files": s.attach(s.path, codex.File{Name: "picture", Data: chatPicture(t).Data}, codex.File{Name: "note.txt", Data: []byte("note")}),
	}, 200)
	s.chatQueue("기다리는 말", true)
	req.reply <- testdir.CallReply("read", "path", "CLAUDE.md")
	next := receive(t, provider, s.events, "delivered messages")
	view := s.view(s.path + "?limit=1")
	if len(view.Items) != 1 || len(view.Words) != 4 || len(view.Waiting) != 1 {
		t.Fatalf("page: %d items, words %+v, waiting %+v", len(view.Items), view.Words, view.Waiting)
	}
	for i, text := range []string{"Hello", "둘째 말", strings.Repeat("말", 119) + "…", "이미지 1개 · 파일 1개"} {
		w := view.Words[i]
		if w.Seq != []int{1, 2, 4, 5}[i] || w.Summary != text || w.RecordedAt == "" {
			t.Fatalf("outline word %d: %+v", i, w)
		}
	}
	s.chatDelivery("기다리는 말", "withdrawn")
	next.reply <- testdir.Text("확인했습니다.")
	s.waitReply(s.events, s.path, "확인했습니다.")
	// The answer stands with the last word it was given after.
	if words := s.view(s.path).Words; words[1].Answer != "" || words[2].Answer != "" || words[3].Answer != "확인했습니다." {
		t.Fatalf("answers in the outline: %+v", words)
	}
	// A search for past words gives them whole, the latest first and the same ones once.
	id := strings.TrimPrefix(s.path, "/api/conversations/")
	s.sendMessage(s.path, "Hello")
	receive(t, provider, s.events, "repeated message").reply <- testdir.Text("다시 반갑습니다.")
	s.waitReply(s.events, s.path, "다시 반갑습니다.")
	for query, want := range map[string][]string{
		"":                                  {"Hello", "기다리는 말", line, "거둘 말", " \r\n  둘째\t  말  \r\n다음 줄"},
		"q=HEL&conversation=" + id:          {"Hello"},
		"conversation=other":                {},
		"repo=" + url.QueryEscape("/other"): {},
	} {
		var found []store.PastWord
		s.get("/api/words?"+query, &found)
		texts := []string{}
		for _, w := range found {
			texts = append(texts, w.Text)
			if w.Conversation != id {
				t.Errorf("%s: word of %s", query, w.Conversation)
			}
		}
		if !slices.Equal(texts, want) {
			t.Errorf("%s: %q, want %q", query, texts, want)
		}
	}
}

// Behavior 14: reopening an earlier conversation shows what the person and assistant said.
func TestSRTChatReopenHistory(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	repo := projectRepo(t)
	const q = "Can we use a linen cover?"
	const reply = "Received: " + q
	s := chatStart(t, repo, testdir.Steps(testdir.Fixed(testdir.Text("Ready.")),
		testdir.Check(testdir.Text(reply), func(req codex.Request) {
			if !testdir.HasMessage(req, "user", q) {
				t.Error("the model did not receive the original question")
			}
		}), testdir.Fixed(testdir.Text("A new conversation."))))
	s.sendMessage(s.path, q)
	s.chatFinish(q)
	original := s.path
	s.path = s.createConversation(repo, "A different conversation")
	s.chatFinish("A different conversation")
	s.path = original
	items := s.view(s.path).Items
	human := slices.IndexFunc(items, func(i conversation.Item) bool { return i.Kind == "human" && i.Text == q })
	if human < 0 || !slices.ContainsFunc(items[human+1:], func(i conversation.Item) bool { return i.Kind == "assistant" && i.Text == reply }) {
		t.Fatalf("missing exchange in %+v", items)
	}
}

// Behavior 16: marking a new reply as seen clears the conversation's unread indicator.
func TestSRTChatMarkRead(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	s := chatStart(t, projectRepo(t), testdir.Fixed(testdir.Text("Ready.")))
	seen := func() { s.call("POST", s.path+"/seen", nil, 200) }
	unread := func() bool {
		var list []conversation.ListEntry
		s.get("/api/conversations", &list)
		for _, c := range list {
			if "/api/conversations/"+c.ID == s.path {
				return c.Unread
			}
		}
		t.Fatal("conversation missing from list")
		return false
	}
	seen()
	const q = "Any news?"
	s.sendMessage(s.path, q)
	s.chatFinish(q)
	if !unread() {
		t.Fatal("new reply is missing its unread indicator")
	}
	seen()
	if unread() {
		t.Fatal("conversation still marked unread")
	}
}

func chatToolReply(t *testing.T, callID string, reply codex.Response, words ...string) testdir.Answer {
	t.Helper()
	return testdir.Check(reply, func(q codex.Request) {
		out := testdir.ToolOutput(q, callID)
		for _, word := range words {
			if !strings.Contains(out, word) {
				t.Errorf("tool result missing %q: %s", word, out)
			}
		}
	})
}
