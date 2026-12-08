package main_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

// The assistant reads, searches, views images and runs host shell commands in the project;
// every result, refusal and argument error comes back to the model in its next request.
func TestChatTools(t *testing.T) {
	t.Parallel()
	c, repo, model, _ := chatServer(t)
	picture := chatPNG(t, 1)
	large := strings.Repeat("abcdef", 2000)
	for name, body := range map[string]string{
		".gitignore": "ignored.txt\n", "ignored.txt": "마커\n", "private.txt": "마커\n", "binary.txt": "마커\n\x00",
		"visible.txt": strings.Repeat("마커\n", 201), "large.txt": large, "planted-probe.bat": "@echo planted", "planted-probe": "#!/bin/sh\necho planted",
		"picture.PNG": string(picture), "wide.png": string(chatPNG(t, 2001)), "huge.png": string(picture) + strings.Repeat("\x00", 5<<20),
	} {
		writeFile(t, filepath.Join(repo, name), body)
	}
	writeFile(t, filepath.Join(c.profile, "home-note.txt"), "집 표식\n")
	if err := os.Chmod(filepath.Join(repo, "planted-probe"), 0700); err != nil {
		t.Fatal(err)
	}
	rule, _ := json.Marshal(map[string]string{"action": "read", "target": "private.txt", "effect": "deny", "project": repo})
	c.check("POST", "/api/permissions", string(rule), "", nil, 200)

	const gif = "R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw=="
	body, _ := json.Marshal(map[string]any{"repo": repo, "mode": "auto", "text": "첫 말  그대로\n둘째 줄", "images": []map[string]string{{"mime": "image/gif", "data": gif}}})
	var created struct{ ID string }
	if err := json.Unmarshal([]byte(c.check("POST", "/api/conversations", string(body), "", nil, 200)), &created); err != nil {
		t.Fatal(err)
	}
	m := model.in(c, created.ID)
	first := m.next("chat")
	want, _ := base64.StdEncoding.DecodeString(gif)
	if last := first.Items[len(first.Items)-1]; last.Text != "첫 말  그대로\n둘째 줄" || len(last.Images) != 1 || !bytes.Equal(last.Images[0].Data, want) {
		t.Fatalf("first word %+v", last)
	}
	bad := map[string]codex.Item{
		"unknown": chatFn("unknown", "other", "{}"), "broken": chatFn("broken", "shell", "{"),
		"trailing": chatFn("trailing", "write", `{"path":"a","content":"ok"}{}`), "missing": chatFn("missing", "write", `{"path":"a"}`),
		"null": chatFn("null", "edit", `{"path":"a","old":"x","new":null}`), "extra": chatFn("extra", "read", `{"path":"a","offset":1}`),
		"overflow": chatFn("overflow", "shell", `{"command":"git status","timeout_seconds":99999999999}`),
		"absent":   chatFn("absent", "edit", `{"path":"note.txt","old":"x","new":"y"}`),
	}
	calls := []codex.Item{chatFn("search", "search", `{"pattern":"마커","glob":"*.txt"}`),
		chatFn("home", "read", `{"path":"~/home-note.txt"}`),
		chatFn("picture", "read", `{"path":"picture.PNG"}`), chatFn("wide", "read", `{"path":"wide.png"}`), chatFn("huge", "read", `{"path":"huge.png"}`)}
	for _, item := range bad {
		calls = append(calls, item)
	}
	first.reply(calls...)
	req := m.next("chat")
	c.checkReadResults(req, picture)
	c.checkArgumentErrors(req, bad, repo)
	c.checkHostShell(created.ID, m, req, large)
}

// checkReadResults: search skips ignored, denied and binary files, ~ reads the profile, and
// images come back to the model within their size limits.
func (c *consoleTest) checkReadResults(req *chatCall, picture []byte) {
	t := c.t
	t.Helper()
	search := req.output(t, "search")
	if !strings.Contains(search, "visible.txt:200:마커") {
		t.Fatal(search)
	}
	for _, forbidden := range []string{"ignored.txt", "private.txt", "binary.txt", "visible.txt:201:"} {
		if strings.Contains(search, forbidden) {
			t.Fatalf("search shows %s: %s", forbidden, search)
		}
	}
	// ~ is the person's own profile folder.
	if out := req.output(t, "home"); !strings.Contains(out, "집 표식") {
		t.Fatal("read ~:", out)
	}
	var images []codex.Image
	for _, item := range req.Items {
		if item.Kind == "message" && item.Role == "user" {
			images = append(images, item.Images...)
		}
	}
	if len(images) != 2 || images[1].Mime != "image/png" || !bytes.Equal(images[1].Data, picture) {
		t.Fatalf("images in the next request: %d", len(images))
	}
	if out := req.output(t, "wide"); !strings.Contains(out, "2000 pixels") {
		t.Fatal(out)
	}
	if out := req.output(t, "huge"); !strings.HasPrefix(out, "error:") || !strings.Contains(out, "5242880") {
		t.Fatal(out)
	}
}

// checkArgumentErrors: every call with an unknown tool or bad arguments returns an error,
// and none of them wrote a file.
func (c *consoleTest) checkArgumentErrors(req *chatCall, bad map[string]codex.Item, repo string) {
	t := c.t
	t.Helper()
	for id := range bad {
		if out := req.output(t, id); !strings.HasPrefix(out, "error: ") {
			t.Fatalf("%s: %q", id, out)
		}
	}
	if _, err := os.Stat(filepath.Join(repo, "a")); !os.IsNotExist(err) {
		t.Fatal("a refused call wrote a file", err)
	}
}

func chatPNG(t *testing.T, width int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, width, 1))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

var chatSaved = regexp.MustCompile(`\[\.\.\. truncated: (\d+) bytes; full output in ([^\r\n]+) \.\.\.\]`)

// checkHostShell runs host commands: long output goes to a file in the conversation's
// worker folder, a program in the project does not shadow commands, and a background
// command is read and stopped in later calls.
func (c *consoleTest) checkHostShell(id string, m chatSession, req *chatCall, large string) {
	t := c.t
	t.Helper()
	read, background := "cat large.txt", "echo listening; sleep 60"
	if runtime.GOOS == "windows" {
		read, background = "type large.txt", "echo listening& ping -n 60 127.0.0.1 >nul"
	}
	shell := func(id, line string, bg bool) codex.Item {
		args, _ := json.Marshal(map[string]any{"command": line, "background": bg})
		return chatFn(id, "shell", string(args))
	}
	req.reply(shell("large", read, false), shell("planted", "planted-probe", false), shell("bg", background, true))
	req = m.next("chat")
	saved := chatSaved.FindStringSubmatch(req.output(t, "large"))
	conv, err := c.db.Conversation(id)
	if err != nil || saved == nil || saved[1] != strconv.Itoa(len(large)) {
		t.Fatal(req.output(t, "large"), err)
	}
	if dir, _ := filepath.Rel(filepath.Join(conv.Dir, "workers"), saved[2]); filepath.Base(filepath.Dir(dir)) != "shell-output" || strings.Count(filepath.ToSlash(dir), "/") != 2 {
		t.Fatalf("saved output outside the conversation's worker folder: %s", saved[2])
	}
	if raw, err := os.ReadFile(saved[2]); err != nil || string(raw) != large {
		t.Fatalf("saved output %d bytes: %v", len(raw), err)
	}
	if out := req.output(t, "planted"); strings.Contains(out, "stdout:\nplanted") {
		t.Fatal("a program in the project ran:", out)
	}
	// The last result of a request also carries the usage line.
	line, _, _ := strings.Cut(req.output(t, "bg"), "\n")
	n, ok := strings.CutPrefix(line, "id=")
	if !ok {
		t.Fatal(req.output(t, "bg"))
	}
	// The background command prints when it starts; read until it has.
	for i := 0; ; i++ {
		req.reply(chatFn(fmt.Sprint("poll", i), "shell_output", `{"id":`+n+`}`))
		req = m.next("chat")
		out := req.output(t, fmt.Sprint("poll", i))
		if !strings.HasPrefix(out, "running") {
			t.Fatal(out)
		}
		if strings.Contains(out, "listening") {
			break
		}
	}
	req.reply(chatFn("stop", "shell_stop", `{"id":`+n+`}`))
	req = m.next("chat")
	if out := req.output(t, "stop"); out != "ok" {
		t.Fatal(out)
	}
	req.reply(chatText("끝"))
	c.chatWait(id, "idle")
}
