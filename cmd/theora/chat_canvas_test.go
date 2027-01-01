package main_test

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type canvasFrame struct {
	Name, File, Kind, HTML, Image, Error string
	Width, W, H                          float64
	X, Y                                 *float64
}

const canvasChart = `<svg viewBox="0 0 10 10"><rect width="5" height="5" fill="var(--ok)"/></svg>`

// The assistant draws in the chat with show_visual and on the conversation's canvas with
// canvas_put and canvas_remove; it reads back what it put there. A frame is known by its
// name, whatever the name holds. The person puts chat drawings on the canvas, comments on a
// frame and copies frames into the project without losing files already there. The canvas
// lives as long as the transcript: archiving packs it, opening restores it, deleting the
// archive removes it, and the project copies stay.
func TestConsoleCanvas(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	repo := projectRepo(t)
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAusB9Y9Zl1sAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	testdir.Write(t, filepath.Join(profile, "shot.png"), string(png))
	model := canvasModel(t)
	c := startConsole(t, home, profile, model)
	events := c.events(t.Context(), "")
	path := c.createConversation(repo, "Draw the turns")
	c.waitReply(events, path, "Drawn.")

	frames := canvasOf(t, c, path, 200)
	if !slices.Equal(frameNames(frames), []string{"관계도 초안", "참고 사진", "Chart", "a b", "a-b"}) ||
		!slices.Equal(frameFiles(frames), []string{"관계도-초안.html", "참고-사진.png", "Chart.html", "a-b.html", "a-b-2.html"}) ||
		frames[0].HTML != "<p>second</p>" || frames[1].Image != "data:image/png;base64,"+base64.StdEncoding.EncodeToString(png) ||
		frames[0].Width != 1280 || frames[0].X != nil || frames[0].H != 0 {
		t.Fatalf("canvas after the turn = %+v", frames)
	}
	putVisuals(t, c, path)
	placeFrames(t, c, path)

	// A frame whose file is gone shows why, and the board still opens.
	dir := oneArchivePath(t, home, "projects", "*", "conversations", filepath.Base(path), "canvas")
	if err := os.Remove(filepath.Join(dir, "Chart.html")); err != nil {
		t.Fatal(err)
	}
	if frames = canvasOf(t, c, path, 200); frames[2].Error == "" || frames[3].HTML != "<p>ab</p>" {
		t.Fatalf("canvas with a missing file = %+v", frames)
	}
	c.call("POST", path+"/messages", map[string]any{"text": "Remove the photo", "comments": []map[string]string{{"canvas": "관계도 초안", "text": "선을 굵게"}}}, 200)
	c.waitReply(events, path, "Removed.")
	if names := frameNames(canvasOf(t, c, path, 200)); !slices.Equal(names, []string{"관계도 초안", "Chart", "a b", "a-b", "턴별 바뀐 줄", "매출 / 비용"}) {
		t.Fatalf("canvas after removing the photo = %v", names)
	}
	saved := saveToProject(t, c, repo, path)
	canvasLifetime(t, c, home, profile, model, path, dir, saved)
}

// canvasModel draws twice in the chat (after a title the canvas could not name a frame by), puts frames (one from a file in the profile), replaces
// one and reads it back, puts names that differ only in case or make the same file name, and,
// after the person's canvas comment, removes the photo.
func canvasModel(t *testing.T) string {
	put := func(name, html string) codex.Response {
		return testdir.CallReply("canvas_put", "name", name, "html", html)
	}
	fixed := testdir.Call("canvas_put", "name", "관계도 초안", "html", "<p>second</p>", "width", 1280)
	var stored string
	return testdir.ModelServer(t, testdir.ByModel(map[string]testdir.Answer{"chat": testdir.Steps(
		testdir.Fixed(testdir.CallReply("show_visual", "title", "두 줄\n제목", "html", "<p>x</p>")),
		testdir.Check(testdir.CallReply("show_visual", "title", "턴별 바뀐 줄", "html", canvasChart), func(q codex.Request) {
			if out := testdir.ToolOutput(q, ""); !strings.HasPrefix(out, "error:") || !strings.Contains(out, "한 줄") {
				t.Errorf("a two-line drawing title was taken: %q", out)
			}
		}),
		testdir.Fixed(testdir.CallReply("show_visual", "title", "매출 / 비용", "html", "<p>money</p>")),
		testdir.Fixed(put("관계도 초안", "<p>first</p>")),
		testdir.Fixed(testdir.CallReply("canvas_put", "name", "참고 사진", "path", "~/shot.png")),
		testdir.Fixed(testdir.Reply(fixed)),
		func(_ *http.Request, q codex.Request) (codex.Response, error) {
			first, _, _ := strings.Cut(testdir.ToolOutput(q, fixed.CallID), "\n")
			stored = strings.TrimSpace(strings.TrimPrefix(first, "캔버스에 넣음:"))
			return testdir.CallReply("read", "path", stored), nil
		},
		testdir.Check(put("Chart", "<p>C</p>"), func(q codex.Request) {
			if out, _, _ := strings.Cut(testdir.ToolOutput(q, ""), "\nusage:"); out != "<p>second</p>" {
				t.Errorf("assistant read back %q from %s", out, stored)
			}
		}),
		testdir.Fixed(put("chart", "<p>c</p>")),
		testdir.Fixed(testdir.CallReply("canvas_remove", "name", "chart")),
		testdir.Fixed(put("a b", "<p>ab</p>")),
		testdir.Fixed(put("a-b", "<p>a-b</p>")),
		testdir.Fixed(testdir.Text("Drawn.")),
		testdir.Check(testdir.CallReply("canvas_remove", "name", "참고 사진"), func(q codex.Request) {
			if !testdir.ContainsText(q, "[댓글] 캔버스 관계도 초안\n\n선을 굵게\n\nRemove the photo") {
				t.Errorf("the canvas comment did not reach the assistant: %+v", q.Items)
			}
		}),
		testdir.Fixed(testdir.Text("Removed.")),
	)}))
}

// putVisuals reads both chat drawings by id and puts them on the canvas as the person;
// each put is noted in the conversation and moves the board's revision.
func putVisuals(t *testing.T, c *testConsole, path string) {
	t.Helper()
	before := c.view(path)
	var ids []int64
	for _, call := range toolSteps(before) {
		if call.Visual != "" {
			ids = append(ids, call.ID)
		}
	}
	if len(ids) != 2 {
		t.Fatalf("chat drawings = %v", ids)
	}
	var drawing struct{ Title, HTML string }
	if err := json.Unmarshal(c.call("GET", path+"/visuals/"+strconv.FormatInt(ids[0], 10), nil, 200), &drawing); err != nil ||
		drawing.Title != "턴별 바뀐 줄" || drawing.HTML != canvasChart {
		t.Fatalf("chat drawing = %+v %v", drawing, err)
	}
	c.call("GET", path+"/visuals/"+strconv.FormatInt(ids[0]-1, 10), nil, 404)
	for _, id := range ids {
		c.call("POST", path+"/canvas", map[string]int64{"visual": id}, 200)
	}
	after := c.view(path)
	if after.Canvas.Frames != 7 || after.Canvas.Rev == before.Canvas.Rev ||
		!slices.ContainsFunc(after.Items, func(i conversation.Item) bool {
			return i.Text == `사람이 그림 "매출 / 비용"을 캔버스에 넣음`
		}) {
		t.Fatalf("view after putting the drawings: canvas %+v, items %+v", after.Canvas, after.Items)
	}
	if frames := canvasOf(t, c, path, 200); frames[6].Name != "매출 / 비용" || frames[6].File != "매출-비용.html" {
		t.Fatalf("frame from a drawing with a slash = %+v", frames[6])
	}
}

// placeFrames moves one frame and gives another a size: each keeps what the person chose, a frame removed meanwhile stops
// neither, and a place no one could reach changes nothing.
func placeFrames(t *testing.T, c *testConsole, path string) {
	t.Helper()
	c.call("PUT", path+"/canvas", map[string]any{"places": map[string]any{
		"관계도 초안": map[string]float64{"x": 0, "y": -40}, "a b": map[string]float64{"x": 1328, "y": 0, "w": 400, "h": 300}, "gone": map[string]float64{"x": 0, "y": 0},
	}}, 200)
	for _, at := range []map[string]float64{{"x": 0}, {"x": 0, "y": 0, "w": 10}, {"x": 1e9, "y": 0}} {
		c.call("PUT", path+"/canvas", map[string]any{"places": map[string]any{"관계도 초안": at}}, 400)
	}
	frames := canvasOf(t, c, path, 200)
	if f := frames[0]; f.X == nil || *f.X != 0 || *f.Y != -40 || f.W != 0 || f.H != 0 || f.Width != 1280 {
		t.Fatalf("moved frame = %+v", f)
	}
	if f := frames[3]; f.X == nil || *f.X != 1328 || f.W != 400 || f.H != 300 {
		t.Fatalf("resized frame = %+v", f)
	}
	if len(frames) != 7 || frames[2].X != nil {
		t.Fatalf("canvas after placing two frames = %+v", frames)
	}
}

// saveToProject copies a frame into the project: never outside it, never over a file already
// there unless the person chooses to overwrite, and never through a hard link to a file elsewhere.
func saveToProject(t *testing.T, c *testConsole, repo, path string) string {
	t.Helper()
	one := map[string]any{"folder": "docs/design", "names": []string{"턴별 바뀐 줄"}}
	c.call("POST", path+"/canvas/save", map[string]any{"folder": "../out"}, 400)
	outside := testdir.New(t)
	linkFolder(t, filepath.Join(repo, "linked"), outside)
	c.call("POST", path+"/canvas/save", map[string]any{"folder": "linked", "names": []string{"턴별 바뀐 줄"}}, 400)
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatalf("saving through a link wrote outside the project: %v %v", entries, err)
	}
	c.call("POST", path+"/canvas/save", one, 200)
	saved := filepath.Join(repo, "docs", "design", "턴별-바뀐-줄.html")
	mine := filepath.Join(outside, "mine.html")
	testdir.Write(t, mine, "mine")
	if err := os.Remove(saved); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(mine, saved); err != nil {
		t.Fatal(err)
	}
	var out struct{ Saved, Existing []string }
	if err := json.Unmarshal(c.call("POST", path+"/canvas/save", one, 200), &out); err != nil || len(out.Saved) != 0 || len(out.Existing) != 1 || !strings.EqualFold(out.Existing[0], saved) {
		t.Fatalf("saving over a project file = %+v %v", out, err)
	}
	fileHolds(t, saved, "mine", "project file after a save without overwrite")
	one["overwrite"] = true
	c.call("POST", path+"/canvas/save", one, 200)
	fileHolds(t, saved, canvasChart, "project file after overwriting")
	fileHolds(t, mine, "mine", "file outside the project hard-linked at the overwritten copy")
	if entries, err := os.ReadDir(filepath.Dir(saved)); err != nil || len(entries) != 1 {
		t.Fatalf("project folder after overwriting = %v %v", entries, err)
	}
	return saved
}

// canvasLifetime archives, reopens and deletes the conversation: the canvas follows the
// transcript and the project copy at saved stays.
func canvasLifetime(t *testing.T, c *testConsole, home, profile, model, path, dir, saved string) {
	t.Helper()
	c.stop()
	c = startConsole(t, home, profile, model)
	c.waitCleanup()
	c.call("POST", path+"/archive", nil, 200)
	c.waitPack(filepath.Base(path))
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("canvas folder after archiving: %v", err)
	}
	canvasOf(t, c, path, 409)
	c.view(path)
	if frames := canvasOf(t, c, path, 200); len(frames) != 6 || frames[4].HTML != canvasChart {
		t.Fatalf("canvas after reopening = %+v", frames)
	}
	c.call("POST", path+"/archive", nil, 200)
	pack := c.waitPack(filepath.Base(path))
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

func frameFiles(frames []canvasFrame) []string {
	files := []string{}
	for _, f := range frames {
		files = append(files, f.File)
	}
	return files
}

func fileHolds(t *testing.T, path, want, what string) {
	t.Helper()
	if data, err := os.ReadFile(path); err != nil || string(data) != want {
		t.Fatalf("%s: %q %v", what, data, err)
	}
}
