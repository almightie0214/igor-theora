package implement_test

import (
	"bytes"
	"image"
	"image/png"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/implement"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type imageWorker struct {
	worker
	data []byte
}

func (w *imageWorker) ReadFile(string, int64) ([]byte, error) { return w.data, nil }

func TestReadImage(t *testing.T) {
	for _, tc := range []struct {
		name     string
		width    int
		oversize bool
		want     string
	}{
		{"picture.PNG", 1, false, ""}, {"wide.png", 2001, false, "2000 pixels"}, {"large.png", 1, true, "5 MiB"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var pngData bytes.Buffer
			if err := png.Encode(&pngData, image.NewGray(image.Rect(0, 0, tc.width, 1))); err != nil {
				t.Fatal(err)
			}
			w := &imageWorker{data: pngData.Bytes()}
			if tc.oversize {
				w.data = append(w.data, make([]byte, 5<<20)...)
			}
			p := &provider{replies: []codex.Response{reply(call("r", "read", `{"path":"`+tc.name+`"}`)), reply(report("done"))}}
			res, err := implement.Run(t.Context(), implement.Session{Transcript: filepath.Join(testdir.New(t), "transcript.jsonl"), Provider: p, Executor: w})
			if err != nil || res.Reason != implement.Reported {
				t.Fatal(res, err)
			}
			req := p.requests[1]
			var images []codex.Image
			for _, item := range req.Items {
				if item.Kind == "message" && item.Role == "user" {
					images = append(images, item.Images...)
				}
			}
			if tc.want != "" {
				if len(images) != 0 || !strings.Contains(outputs(req)["r"], tc.want) {
					t.Fatalf("images %d, output %q", len(images), outputs(req)["r"])
				}
			} else if len(images) != 1 || images[0].Mime != "image/png" || !bytes.Equal(images[0].Data, w.data) {
				t.Fatal("missing or altered input image")
			}
		})
	}
}
