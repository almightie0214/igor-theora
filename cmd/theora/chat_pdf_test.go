package main_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// testPDF is a PDF that tells its name, with bytes that are no text.
func testPDF(name string) []byte { return []byte("%PDF-1.4\n%\x00\xff " + name + "\n%%EOF\n") }

// carriedPDFs names the whole PDFs that a request holds, in order.
func carriedPDFs(q codex.Request) []string {
	names := []string{}
	for _, item := range q.Items {
		for _, f := range item.Files {
			if f.Mime == codex.MimePDF && bytes.Equal(f.Data, testPDF(f.Name)) {
				names = append(names, f.Name)
			}
		}
	}
	return names
}

// pdfChat is a conversation whose model reads files of the project.
type pdfChat struct {
	*chatSession
	provider chatProvider
}

// next takes a request and checks the PDFs it holds.
func (c *pdfChat) next(what string, pdfs ...string) chatRequest {
	c.t.Helper()
	req := receive(c.t, c.provider, c.events, what)
	if got := carriedPDFs(req.input); !slices.Equal(got, pdfs) {
		c.t.Fatalf("%s holds the PDFs %q, want %q", what, got, pdfs)
	}
	return req
}

// missed checks that the model is told of a PDF that the provider would not take.
func (c *pdfChat) missed(req chatRequest, name string) {
	c.t.Helper()
	if !testdir.ContainsText(req.input, "[첨부 파일] "+name+"\n모델 제공자가 이 PDF를 받지 않아") {
		c.t.Fatalf("the model was not told that %s is missing: %+v", name, req.input.Items)
	}
}

// The model reads a PDF of the project, also where a shell command would only print it, and as it is where its pages cannot be told
// apart. What is neither text, picture nor PDF is refused with the reason, and so is such a PDF that is too large to send, while
// text in UTF-16 arrives as its words. A PDF that the
// provider refuses, or that does not fit the model, goes alone: those it took before stay, the model hears of it and the person
// reads why. Recalled by its number a PDF comes back as one. After the console restarts the model still has what it read. Where
// no new PDF made the request too long, the person reads what the provider said.
func TestChatReadPDF(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	repo := projectRepo(t)
	for _, name := range []string{"garden.pdf", "roof.pdf", "walls.pdf", "manual.pdf"} {
		testdir.Write(t, filepath.Join(repo, name), string(testPDF(name)))
	}
	testdir.Write(t, filepath.Join(repo, "huge.pdf"), "%PDF-1.4\n"+strings.Repeat("\x00", 10<<20))
	testdir.Write(t, filepath.Join(repo, "sheet.xlsx"), "PK\x03\x04\x00\xff")
	wide := []byte{0xFF, 0xFE}
	for _, unit := range utf16.Encode([]rune("상추와 바질")) {
		wide = binary.LittleEndian.AppendUint16(wide, unit)
	}
	testdir.Write(t, filepath.Join(repo, "seeds.txt"), string(wide))
	provider := make(chatProvider)
	c := &pdfChat{chatConnect(t, home, profile, repo, provider.chatServe), provider}
	c.alone()
	c.chatReady(provider)

	const plans = "What do the plans say?"
	c.sendMessage(c.path, plans)
	calls := []codex.Item{testdir.Call("read", "path", "garden.pdf"), testdir.Call("read", "path", "huge.pdf"), testdir.Call("read", "path", "sheet.xlsx"), testdir.Call("read", "path", "seeds.txt")}
	c.next("question about the plans").reply <- testdir.Reply(calls...)
	req := c.next("what the files hold", "garden.pdf")
	for i, want := range []string{"garden.pdf", "error: PDF의 쪽을 나누지 못함", "error: 글도 이미지", "상추와 바질"} {
		if out := testdir.ToolOutput(req.input, calls[i].CallID); !strings.HasPrefix(out, want) {
			t.Errorf("%s gave %q, want %q", calls[i].Arguments, out, want)
		}
	}
	req.reply <- testdir.CallReply("shell", "command", "cat roof.pdf")
	c.next("the printed plan", "garden.pdf", "roof.pdf").reply <- testdir.Text("A garden and a roof.")
	c.chatAnswer(plans, "roof")

	for name, refusal := range map[string]string{
		"walls.pdf":  `{"error":{"message":"at most 100 pages"}}`,
		"manual.pdf": `{"error":{"code":"context_length_exceeded","message":"too many tokens"}}`,
	} {
		c.sendMessage(c.path, "And "+name+"?")
		c.next("question about "+name, "garden.pdf", "roof.pdf").reply <- testdir.CallReply("read", "path", name)
		c.next("the request with "+name, "garden.pdf", "roof.pdf", name).refuse <- &testdir.HTTPError{Status: http.StatusBadRequest, Body: refusal}
		req := c.next("the request without "+name, "garden.pdf", "roof.pdf")
		c.missed(req, name)
		req.reply <- testdir.Text("I could not read " + name)
		c.chatAnswer("And "+name+"?", name)
	}
	var notices []string
	for _, item := range c.view(c.path).Items {
		if item.Kind == "notice" {
			notices = append(notices, item.Text)
		}
	}
	for name, why := range map[string]string{"walls.pdf": "at most 100 pages", "manual.pdf": "too many tokens"} {
		if !slices.ContainsFunc(notices, func(n string) bool {
			return strings.Contains(n, "기록에서 뺌: PDF "+name+" ·") && strings.Contains(n, why)
		}) {
			t.Errorf("no notice of %s among %q", name, notices)
		}
	}

	const again = "Look at the garden again."
	c.sendMessage(c.path, again)
	c.next("the question to look again", "garden.pdf", "roof.pdf").reply <- testdir.CallReply("recall", "word", "garden.pdf")
	req = c.next("where the garden is", "garden.pdf", "roof.pdf")
	// The output of the call comes first, and the PDF after it.
	rows := regexp.MustCompile(`(?m)^#(\d+) garden\.pdf$`).FindAllStringSubmatch(testdir.ToolOutput(req.input, ""), -1)
	if len(rows) != 2 {
		t.Fatalf("the record does not find the PDF: %s", testdir.ToolOutput(req.input, ""))
	}
	req.reply <- testdir.Reply(codex.Item{Kind: "function_call", Name: "recall", CallID: "again", Arguments: `{"id":` + rows[1][1] + `}`})
	req = c.next("the garden again", "garden.pdf", "roof.pdf", "garden.pdf")
	if out := testdir.ToolOutput(req.input, "again"); !strings.Contains(out, "garden.pdf") || strings.Contains(out, base64.StdEncoding.EncodeToString(testPDF("garden.pdf"))) {
		t.Fatalf("the recalled PDF came as letters: %s", out)
	}
	req.reply <- testdir.Text("Lettuce.")
	c.chatAnswer(again, "Lettuce")

	c.stop()
	c.testConsole = startConsole(t, home, profile, testdir.ModelServer(t, provider.chatServe))
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	c.events = c.testConsole.events(ctx, "")
	const last = "Which plans do you have?"
	c.sendMessage(c.path, last)
	req = c.next("the question after the restart", "garden.pdf", "roof.pdf", "garden.pdf")
	c.missed(req, "walls.pdf")
	c.missed(req, "manual.pdf")
	req.reply <- testdir.Text("The garden and the roof.")
	c.chatAnswer(last, "roof")

	c.sendMessage(c.path, "And then?")
	c.next("a question with no new PDF", "garden.pdf", "roof.pdf", "garden.pdf").refuse <- &testdir.HTTPError{Status: http.StatusBadRequest, Body: `{"error":{"code":"context_length_exceeded","message":"too many tokens"}}`}
	waitConsole(t, c.events, "why the conversation ended", func() bool {
		var v conversation.View
		c.get(c.path, &v)
		return v.Status == "error" && strings.Contains(v.Error, "too many tokens")
	})
}
