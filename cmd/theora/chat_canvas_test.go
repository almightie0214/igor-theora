package main_test

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type canvasFrame struct {
	Name, File, Kind, HTML, Image string
	X, Y                          float64
}

// The assistant draws in the chat with show_visual and on the conversation's canvas with
// canvas_put and canvas_remove; it reads back what it put there. The person puts a chat
// drawing on the canvas, comments on a frame and copies frames into the project. The canvas lives as long as the
// transcript: archiving packs it, opening restores it, deleting the archive removes it, and the
// project copies stay.
func TestConsoleCanvas(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	repo := projectRepo(t)
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAusB9Y9Zl1sAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	testdir.Write(t, filepath.Join(repo, "shot.png"), string(png))
	const chart = `<svg viewBox="0 0 10 10"><rect width="5" height="5" fill="var(--ok)"/></svg>`
	model := canvasModel(t, chart)
	c := startConsole(t, home, profile, model)
	events := c.events(t.Context(), "")
	path := c.createConversation(repo, "Draw the turns")
	c.waitReply(events, path, "Drawn.")

	visual := chatVisual(t, c, path)
	if visual.Title != "턴별 바뀐 줄" || visual.HTML != chart {
		t.Fatalf("chat drawing = %+v", visual)
	}
	frames := canvasOf(t, c, path, 200)
	if !slices.Equal(frameNames(frames), []string{"관계도 초안", "참고 사진"}) || frames[0].HTML != "<p>second</p>" || frames[1].Kind != "png" ||
		frames[1].Image != "data:image/png;base64,"+base64.StdEncoding.EncodeToString(png) || frames[0].X == frames[1].X && frames[0].Y == frames[1].Y {
		t.Fatalf("canvas after the turn = %+v", frames)
	}
	if c.view(path).Canvas != 2 {
		t.Fatal("conversation view does not count the canvas")
	}

	c.call("POST", path+"/canvas", map[string]string{"name": visual.Title, "html": visual.HTML}, 200)
	c.call("POST", path+"/canvas", map[string]string{"name": "../up", "html": "x"}, 400)
	c.call("POST", path+"/messages", map[string]any{"text": "Remove the photo", "comments": []map[string]string{{"canvas": "관계도 초안", "text": "선을 굵게"}}}, 200)
	c.waitReply(events, path, "Removed.")
	frames = canvasOf(t, c, path, 200)
	if !slices.Equal(frameNames(frames), []string{"관계도 초안", "턴별 바뀐 줄"}) {
		t.Fatalf("canvas after removing the photo = %+v", frames)
	}
	c.call("POST", path+"/canvas/save", map[string]any{"folder": "../out"}, 400)
	c.call("POST", path+"/canvas/save", map[string]any{"folder": "docs/design", "names": []string{"턴별 바뀐 줄"}}, 200)
	saved := filepath.Join(repo, "docs", "design", "턴별-바뀐-줄.html")
	if data, err := os.ReadFile(saved); err != nil || string(data) != chart {
		t.Fatalf("project copy: %q %v", data, err)
	}

	canvasLifetime(t, c, home, profile, model, path, saved, chart)
}

// canvasLifetime archives, reopens and deletes the conversation: the canvas follows the
// transcript and the project copy at saved stays.
func canvasLifetime(t *testing.T, c *testConsole, home, profile, model, path, saved, chart string) {
	t.Helper()
	dir := oneArchivePath(t, home, "projects", "*", "conversations", filepath.Base(path), "canvas")
	c.stop()
	c = startConsole(t, home, profile, model)
	c.call("POST", path+"/archive", nil, 200)
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("canvas folder after archiving: %v", err)
	}
	canvasOf(t, c, path, 409)
	c.view(path)
	if frames := canvasOf(t, c, path, 200); len(frames) != 2 || frames[1].HTML != chart {
		t.Fatalf("canvas after reopening = %+v", frames)
	}
	c.call("POST", path+"/archive", nil, 200)
	pack := oneArchivePath(t, home, "archive", "*", filepath.Base(path)+".tar.gz")
	c.call("POST", "/api/archives/delete", map[string][]string{"ids": {filepath.Base(path)}}, 200)
	for _, gone := range []string{pack, dir} {
		if _, err := os.Stat(gone); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s after deleting the archive: %v", gone, err)
		}
	}
	if _, err := os.Stat(saved); err != nil {
		t.Fatalf("deleting the conversation touched the project copy: %v", err)
	}
}

// canvasModel draws in the chat, puts two frames, replaces one, reads it back and, after the
// person's canvas comment, removes the photo.
func canvasModel(t *testing.T, chart string) string {
	draft := testdir.Call("canvas_put", "name", "관계도 초안", "html", "<p>first</p>")
	fixed := testdir.Call("canvas_put", "name", "관계도 초안", "html", "<p>second</p>")
	var stored string
	return testdir.ModelServer(t, testdir.ByModel(map[string]testdir.Answer{"chat": testdir.Steps(
		testdir.Fixed(testdir.CallReply("show_visual", "title", "턴별 바뀐 줄", "html", chart)),
		testdir.Fixed(testdir.Reply(draft)),
		testdir.Fixed(testdir.CallReply("canvas_put", "name", "참고 사진", "path", "shot.png")),
		testdir.Fixed(testdir.Reply(fixed)),
		func(_ *http.Request, q codex.Request) (codex.Response, error) {
			first, _, _ := strings.Cut(testdir.ToolOutput(q, fixed.CallID), "\n")
			stored = strings.TrimSpace(strings.TrimPrefix(first, "캔버스에 넣음:"))
			return testdir.CallReply("read", "path", stored), nil
		},
		testdir.Check(testdir.Text("Drawn."), func(q codex.Request) {
			if out, _, _ := strings.Cut(testdir.ToolOutput(q, ""), "\nusage:"); out != "<p>second</p>" {
				t.Errorf("assistant read back %q from %s", out, stored)
			}
		}),
		testdir.Check(testdir.CallReply("canvas_remove", "name", "참고 사진"), func(q codex.Request) {
			if !testdir.ContainsText(q, "[댓글] 캔버스 관계도 초안\n선을 굵게\n\nRemove the photo") {
				t.Errorf("the canvas comment did not reach the assistant: %+v", q.Items)
			}
		}),
		testdir.Fixed(testdir.Text("Removed.")),
	)}))
}

// chatVisual is the drawing the conversation view gives for the show_visual call.
func chatVisual(t *testing.T, c *testConsole, path string) (visual struct{ Title, HTML string }) {
	t.Helper()
	for _, item := range c.view(path).Items {
		for _, raw := range item.Calls {
			var call struct {
				Name   string
				Visual *struct{ Title, HTML string }
			}
			if err := json.Unmarshal(raw, &call); err != nil {
				t.Fatal(err)
			}
			if call.Name == "show_visual" && call.Visual != nil {
				visual = *call.Visual
			}
		}
	}
	return visual
}

func canvasOf(t *testing.T, c *testConsole, path string, status int) []canvasFrame {
	t.Helper()
	var board struct{ Frames []canvasFrame }
	if err := json.Unmarshal(c.call("GET", path+"/canvas", nil, status), &board); err != nil && status == 200 {
		t.Fatal(err)
	}
	return board.Frames
}

func frameNames(frames []canvasFrame) []string {
	names := []string{}
	for _, f := range frames {
		names = append(names, f.Name)
	}
	return names
}
