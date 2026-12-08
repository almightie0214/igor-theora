package main_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type chatAnswer func(*http.Request, codex.Request) (codex.Response, error)

type chatSession struct {
	*testConsole
	events <-chan consoleEvent
	path   string
}

func chatOpen(t *testing.T, home, profile, repo string, answer chatAnswer) *chatSession {
	t.Helper()
	c := startConsole(t, home, profile, testdir.ModelServer(t, answer))
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	s := &chatSession{testConsole: c, events: c.events(ctx, "")}
	s.path = c.createConversation(repo, "Hello")
	s.chatFinish("Hello")
	return s
}

func chatStart(t *testing.T, repo string, answer chatAnswer) *chatSession {
	t.Helper()
	home, profile := testdir.Home(t)
	chatConfig(t, home, profile)
	return chatOpen(t, home, profile, repo, answer)
}

func chatText(text string) codex.Response {
	return testdir.TaskReply(codex.Item{Kind: "message", Role: "assistant", Text: text})
}

func chatLast(req codex.Request) codex.Item { return req.Items[len(req.Items)-1] }

func chatEcho(_ *http.Request, req codex.Request) (codex.Response, error) {
	return chatText("Received: " + chatLast(req).Text), nil
}

func (s *chatSession) chatView() conversation.View {
	s.t.Helper()
	var v conversation.View
	s.get(s.path, &v)
	if v.Status == "error" {
		s.t.Fatal(v.Error)
	}
	return v
}

func (s *chatSession) chatSend(text string) {
	s.t.Helper()
	s.call("POST", s.path+"/messages", map[string]string{"text": text}, 200)
}

func (s *chatSession) chatFinish(question string) conversation.View {
	s.t.Helper()
	var v conversation.View
	title, _, _ := strings.Cut(question, "\n")
	waitConsole(s.t, s.events, "reply to "+title, func() bool {
		v = s.chatView()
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

func (s *chatSession) chatPicture(question string, pic codex.Image, want int) {
	s.t.Helper()
	s.call("POST", s.path+"/messages", map[string]any{"text": question, "images": []codex.Image{pic}}, want)
}

// Behavior 1: browsing project folders shows selectable repositories and refuses links to protected folders.
func TestChatBrowseProjects(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	repo := chatRepo(t)
	parent := filepath.Dir(repo)
	alias := filepath.Join(parent, "private")
	target := filepath.Join(profile, ".theora", "secrets")
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/d", "/c", "mklink", "/J", alias, target).CombinedOutput(); err != nil {
			t.Fatalf("junction: %s: %v", out, err)
		}
	} else if err := os.Symlink(target, alias); err != nil {
		t.Fatal(err)
	}
	c := startConsole(t, home, profile, "")
	var list conversation.FolderList
	c.get("/api/folders?path="+url.QueryEscape(parent), &list)
	if !slices.ContainsFunc(list.Folders, func(f conversation.Folder) bool { return f.Path == repo && f.Git }) {
		t.Fatalf("missing repository in %+v", list.Folders)
	}
	c.call("GET", "/api/folders?path="+url.QueryEscape(alias), nil, 400)
}

// Behavior 3: asking about an attached image gets a visual answer and oversized attachments are rejected.
func TestChatImageQuestion(t *testing.T) {
	t.Parallel()
	pic := chatPicture(t)
	s := chatStart(t, chatRepo(t), func(_ *http.Request, req codex.Request) (codex.Response, error) {
		for _, img := range chatLast(req).Images {
			p, err := png.Decode(bytes.NewReader(img.Data))
			if err == nil && color.RGBAModel.Convert(p.At(0, 0)) == (color.RGBA{R: 255, A: 255}) {
				return chatText("It is red."), nil
			}
		}
		return chatText("No color recognized."), nil
	})
	const q = "What color is the pixel?"
	s.chatPicture(q, pic, 200)
	s.chatAnswer(q, "red")
	var large bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.NoCompression}
	if err := encoder.Encode(&large, image.NewGray16(image.Rect(0, 0, 2560, 2048))); err != nil {
		t.Fatal(err)
	}
	s.chatPicture(q, codex.Image{Mime: "image/png", Data: large.Bytes()}, 400)
}

// Behavior 7: editing the conversation's to-do list shows the updated list when reopened.
func TestChatEditTodos(t *testing.T) {
	t.Parallel()
	s := chatStart(t, chatRepo(t), chatEcho)
	put := func(items ...map[string]string) { s.call("PUT", s.path+"/todos", map[string]any{"items": items}, 200) }
	put(map[string]string{"body": "Read the brief", "status": "todo"})
	put(map[string]string{"body": "Read the brief", "status": "done"}, map[string]string{"body": "Draw the cover", "status": "doing"})
	got := s.chatView().Todos
	if len(got) != 2 || got[0].Body != "Read the brief" || got[0].Status != "done" || got[1].Body != "Draw the cover" || got[1].Status != "doing" {
		t.Fatalf("reopened to-dos = %+v", got)
	}
}

// Behavior 14: reopening an earlier conversation shows what the person and assistant said.
func TestChatReopenHistory(t *testing.T) {
	t.Parallel()
	repo := chatRepo(t)
	s := chatStart(t, repo, chatEcho)
	const q = "Can we use a linen cover?"
	s.chatSend(q)
	s.chatFinish(q)
	original := s.path
	s.path = s.createConversation(repo, "A different conversation")
	s.chatFinish("A different conversation")
	s.path = original
	items := s.chatView().Items
	human := slices.IndexFunc(items, func(i conversation.Item) bool { return i.Kind == "human" && i.Text == q })
	if human < 0 || !slices.ContainsFunc(items[human+1:], func(i conversation.Item) bool { return i.Kind == "assistant" && i.Text == "Received: "+q }) {
		t.Fatalf("missing exchange in %+v", items)
	}
}

// Behavior 15: opening an earlier image attachment returns the original image.
func TestChatOpenOriginalImage(t *testing.T) {
	t.Parallel()
	s := chatStart(t, chatRepo(t), chatEcho)
	pic := chatPicture(t)
	const q = "Keep this swatch."
	s.chatPicture(q, pic, 200)
	for _, i := range s.chatFinish(q).Items {
		if i.Kind == "human" && i.Text == q && len(i.Images) > 0 {
			if got := s.call("GET", i.Images[0], nil, 200); !bytes.Equal(got, pic.Data) {
				t.Fatal("attachment differs from the original PNG")
			}
			return
		}
	}
	t.Fatal("no image link on the earlier message")
}

// Behavior 16: marking a new reply as seen clears the conversation's unread indicator.
func TestChatMarkRead(t *testing.T) {
	t.Parallel()
	s := chatStart(t, chatRepo(t), chatEcho)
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
	s.chatSend(q)
	s.chatFinish(q)
	if !unread() {
		t.Fatal("new reply is missing its unread indicator")
	}
	seen()
	if unread() {
		t.Fatal("conversation still marked unread")
	}
}
