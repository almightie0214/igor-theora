package main_test

import (
	"bytes"
	"compress/zlib"
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// pagedPDF is a PDF whose pages tell their numbers. Each holds a picture of weight bytes that do not shrink, a link to the next
// page and, as in manuals, its place in the thread of an article, which leads through all of them.
func pagedPDF(pages, weight int) []byte {
	var out bytes.Buffer
	var at []int
	object := func(body string) {
		at = append(at, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", len(at), body)
	}
	stream := func(dict, data string) {
		object(fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dict, len(data), data))
	}
	out.WriteString("%PDF-1.4\n")
	object("<< /Type /Catalog /Pages 2 0 R >>")
	var kids strings.Builder
	for n := range pages {
		fmt.Fprintf(&kids, "%d 0 R ", 5+5*n)
	}
	object(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d /MediaBox [0 0 595 842] >>", kids.String(), pages))
	object("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	object("<< /Type /Thread /F 9 0 R >>")
	random := rand.New(rand.NewPCG(1, 2))
	for n := range pages {
		object(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /Contents %d 0 R /Resources << /Font << /F 3 0 R >> /XObject << /I %d 0 R >> >> /Annots [%d 0 R] /B [%d 0 R] >>", 6+5*n, 7+5*n, 8+5*n, 9+5*n))
		stream("", fmt.Sprintf("BT /F 24 Tf 72 700 Td (Page %d) Tj ET q 9 0 0 9 0 0 cm /I Do Q", n+1))
		picture := make([]byte, weight+1)
		for i := range picture {
			picture[i] = byte(random.Uint32())
		}
		stream("/Type /XObject /Subtype /Image /Width 1 /Height 1 /ColorSpace /DeviceGray /BitsPerComponent 8 /Filter /DCTDecode", string(picture))
		object(fmt.Sprintf("<< /Type /Annot /Subtype /Link /Rect [0 0 9 9] /A << /S /GoTo /D [%d 0 R /Fit] >> >>", 5+5*((n+1)%pages)))
		object(fmt.Sprintf("<< /T 4 0 R /P %d 0 R /N %d 0 R /V %d 0 R /R [0 0 9 9] >>", 5+5*n, 9+5*((n+1)%pages), 9+5*((n+pages-1)%pages)))
	}
	start := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(at)+1)
	for _, offset := range at {
		fmt.Fprintf(&out, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(at)+1, start)
	return out.Bytes()
}

var (
	pdfStreams = regexp.MustCompile(`(?s)stream\r?\n(.*?)endstream`)
	pageWords  = regexp.MustCompile(`\(Page (\d+)\)`)
)

// givenPages lists the PDFs a request holds as the model gets them: each by its name and the first and last page in it.
func givenPages(q codex.Request) []string {
	given := []string{}
	for _, item := range q.Items {
		for _, f := range item.Files {
			text := slices.Clone(f.Data)
			for _, s := range pdfStreams.FindAllSubmatch(f.Data, -1) {
				if r, err := zlib.NewReader(bytes.NewReader(s[1])); err == nil {
					data, _ := io.ReadAll(r)
					text = append(text, data...)
				}
			}
			var pages []int
			for _, m := range pageWords.FindAllSubmatch(text, -1) {
				n, _ := strconv.Atoi(string(m[1]))
				pages = append(pages, n)
			}
			slices.Sort(pages)
			if pages = slices.Compact(pages); len(pages) > 0 {
				given = append(given, fmt.Sprintf("%s: %d-%d of %d", f.Name, pages[0], pages[len(pages)-1], len(pages)))
			}
		}
	}
	return given
}

// A long PDF is read by its pages: the first 20 where the model names none, and then those it names, also of a PDF too large to
// send whole. It hears how many there are, and what is wrong with a range. A short one comes as it is, and one with a password
// says so.
func TestChatReadPDFPages(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	repo := projectRepo(t)
	short := pagedPDF(3, 0)
	var locked bytes.Buffer
	api.DisableConfigDir()
	conf := model.NewAESConfiguration("secret", "secret", 256)
	if err := api.Encrypt(context.Background(), bytes.NewReader(short), &locked, conf); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"long.pdf": pagedPDF(45, 0), "short.pdf": short, "heavy.pdf": pagedPDF(12, 1<<20), "locked.pdf": locked.Bytes(), "note.txt": []byte("a note"), "manual.pdf": pagedPDF(2000, 0)} {
		testdir.Write(t, filepath.Join(repo, name), string(data))
	}
	provider := make(chatProvider)
	c := &pdfChat{chatConnect(t, home, profile, repo, provider.chatServe), provider}
	c.chatReady(provider)
	given := []string{}
	for _, turn := range []struct {
		calls [][]any
		want  []string // how each call's output begins
		files []string
	}{
		{[][]any{{"path", "long.pdf"}, {"path", "long.pdf", "start_page", 41}, {"path", "long.pdf", "start_page", 21, "end_page", 22}, {"path", "short.pdf"}},
			[]string{"long.pdf\n전체 45쪽 가운데 1~20쪽.", "long.pdf\n전체 45쪽 가운데 41~45쪽.", "long.pdf\n전체 45쪽 가운데 21~22쪽.", "short.pdf\n전체 3쪽"},
			[]string{"long (1-20).pdf: 1-20 of 20", "long (41-45).pdf: 41-45 of 5", "long (21-22).pdf: 21-22 of 2", "short.pdf: 1-3 of 3"}},
		{[][]any{{"path", "heavy.pdf"}, {"path", "heavy.pdf", "start_page", 2, "end_page", 4}, {"path", "locked.pdf"}, {"path", "long.pdf", "start_page", 46}},
			[]string{"error: 1~12쪽이 10 MiB를 넘음. 전체 12쪽", "heavy.pdf\n전체 12쪽 가운데 2~4쪽.", "error: 암호가 걸린 PDF", "error: 46쪽이 없음. 전체 45쪽"},
			[]string{"heavy (2-4).pdf: 2-4 of 3"}},
		{[][]any{{"path", "long.pdf", "start_line", 1, "end_line", 50}, {"path", "note.txt", "start_page", 1}, {"path", "long.pdf", "start_page", 3, "end_page", 2}, {"path", "manual.pdf", "start_page", 3, "end_page", 4}},
			[]string{"error: PDF는 줄이 아니라", "error: 쪽 범위는 PDF에만", "error: end_page precedes", "manual.pdf\n전체 2000쪽 가운데 3~4쪽."}, []string{"manual (3-4).pdf: 3-4 of 2"}},
	} {
		ask := fmt.Sprintf("Read %v", turn.calls)
		c.sendMessage(c.path, ask)
		calls := make([]codex.Item, len(turn.calls))
		for i, args := range turn.calls {
			calls[i] = testdir.Call("read", args...)
		}
		receive(t, provider, c.events, ask).reply <- testdir.Reply(calls...)
		req := receive(t, provider, c.events, "what was read")
		for i, want := range turn.want {
			if out := testdir.ToolOutput(req.input, calls[i].CallID); !strings.HasPrefix(out, want) {
				t.Errorf("%s gave %q, want %q", calls[i].Arguments, out, want)
			}
		}
		given = append(given, turn.files...)
		if got := givenPages(req.input); !slices.Equal(got, given) {
			t.Errorf("the model has %q, want %q", got, given)
		}
		if i := slices.IndexFunc(req.input.Items, func(i codex.Item) bool { return len(i.Files) > 0 && i.Files[0].Name == "short.pdf" }); i < 0 || !bytes.Equal(req.input.Items[i].Files[0].Data, short) {
			t.Error("the short PDF is not the file as it is")
		}
		for _, item := range req.input.Items {
			for _, f := range item.Files { // What ties the pages of a manual together stays behind.
				if strings.HasPrefix(f.Name, "manual") && len(f.Data) > 10<<10 {
					t.Errorf("%s holds more than its pages: %d bytes", f.Name, len(f.Data))
				}
			}
		}
		req.reply <- testdir.Text("Done.")
		c.chatAnswer(ask, "Done.")
	}
}
