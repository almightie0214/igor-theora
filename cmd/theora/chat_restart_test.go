package main_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
)

// chatConsole runs a real `theora console` for home as a child process whose provider calls
// reach model. exe is a copy of this test binary next to a built theora-worker. stop ends the
// console as a person does, by closing its input; kill ends it without warning.
func chatConsole(t *testing.T, db *consoleTest, exe, model string) (c *consoleTest, stop, kill func()) {
	t.Helper()
	// Not t.Context: it ends before the cleanup that stops the console.
	cmd := cliCommand(context.Background(), t, exe, "", append(placeEnv(db.home, db.profile), "THEORA_TEST_CLI_MODEL="+model), "console", "--addr", "127.0.0.1:0")
	cmd.Stdin = nil
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ended := false
	var rest strings.Builder
	copied := make(chan struct{})
	stop = func() {
		if ended {
			return
		}
		ended = true
		stdin.Close()
		err := cmd.Wait()
		<-copied
		if err != nil {
			t.Error("console:", err, rest.String())
		}
	}
	kill = func() {
		ended = true
		cmd.Process.Kill()
		cmd.Wait()
	}
	t.Cleanup(stop)
	r := bufio.NewReader(stderr)
	login := consoleLine(t, r, kill)
	go func() { io.Copy(&rest, r); close(copied) }()
	base, _, _ := strings.Cut(login, "/login?token=")
	return &consoleTest{t, db.db, base, db.home, db.profile}, stop, kill
}

// chatConsoleCommand prepares real consoles: the installed copy of this test binary beside the
// worker the conversation server uses, and a model address that reaches m.
func chatConsoleCommand(t *testing.T, c *consoleTest, m *chatModel) (exe, model string) {
	t.Helper()
	proxy := httptest.NewServer(&httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) { r.Out.URL.Scheme, r.Out.URL.Host = "http", "model.test" }, Transport: m.client.Transport, ErrorLog: log.New(io.Discard, "", 0)})
	t.Cleanup(proxy.Close)
	return installed(t, "console-test"), proxy.URL
}

// A console stopped while the assistant runs commands ends them. The next console takes
// the conversation up again at the next word: every word and answer once, a word taken
// but never written back for the assistant, and the old background command reported gone.
func TestChatConsoleRestart(t *testing.T) {
	t.Parallel()
	setup, repo, modelServer, shutdown := chatServer(t)
	shutdown()
	exe, model := chatConsoleCommand(t, setup, modelServer)
	held, gone := make(chan string, 2), make(chan string, 2)
	hold := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		held <- r.URL.Path
		<-r.Context().Done()
		gone <- r.URL.Path
	}))
	defer hold.Close()
	defer hold.CloseClientConnections()

	// Unlike a Task session, a resumed conversation takes the MCP tools mcp.json names now.
	secrets, err := config.SecretsDir(setup.profile)
	if err != nil {
		t.Fatal(err)
	}
	mcpJSON := func(name, tool string) {
		settings, _ := json.Marshal(map[string]any{"servers": map[string]config.MCPServer{name: {
			Command: []string{os.Args[0], "-test.run=^TestConsoleProcess$"}, Env: map[string]string{"THEORA_TEST_MCP": "1"}, External: new(false), Tools: []string{tool}}}})
		writeFile(t, filepath.Join(secrets, "mcp.json"), string(settings))
	}
	mcpJSON("proc", "pid")
	c, stop, _ := chatConsole(t, setup, exe, model)
	id := c.chatCreate(repo, "auto", "길게 일하기")
	m := modelServer.in(c, id)
	req := m.next("chat")
	if got := chatMCPNames(req); !slices.Equal(got, []string{"mcp__proc__pid"}) {
		t.Fatal(got)
	}
	background := fmt.Sprintf("echo listening; curl -s %s/bg", hold.URL)
	if runtime.GOOS == "windows" {
		background = fmt.Sprintf("echo listening& curl -s %s/bg", hold.URL)
	}
	bg, _ := json.Marshal(map[string]any{"command": background, "background": true})
	fg, _ := json.Marshal(map[string]any{"command": "curl -s " + hold.URL + "/fg"})
	req.reply(chatText("확인합니다"), chatFn("bg", "shell", string(bg)), chatFn("fg", "shell", string(fg)))
	for _, line := range []string{background, "curl -s " + hold.URL + "/fg"} {
		c.chatAnswer(id, "shell", line, "allow_once")
	}
	for range 2 {
		awaitChatSignal(c, id, "curl request", held)
	}
	c.chatSend(id, "중간 말", false)
	stop()
	mcpJSON("other", "hidden")
	for range 2 {
		select {
		case <-gone:
		case <-time.After(20 * time.Second):
			t.Fatal("a command outlived the stopped console")
		}
	}
	conv, err := setup.db.Conversation(id)
	if err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(conv.Dir, "workers", "*")); len(left) != 0 {
		t.Fatal(left)
	}
	checkResumeAfterRestart(t, setup, exe, model, modelServer, id)
}

// checkResumeAfterRestart: the next console takes the conversation up again at the next word,
// with every word and answer once, the new MCP tools, and the old commands reported gone.
func checkResumeAfterRestart(t *testing.T, setup *consoleTest, exe, model string, modelServer *chatModel, id string) {
	t.Helper()
	// A console that died between taking a word and writing it down left it taken.
	if _, err := setup.db.TakeWords(id, true); err != nil {
		t.Fatal(err)
	}
	c, _, _ := chatConsole(t, setup, exe, model)
	c.chatSend(id, "다시", false)
	m := modelServer.in(c, id)
	req := m.next("chat")
	if got := chatMCPNames(req); !slices.Equal(got, []string{"mcp__other__hidden"}) {
		t.Fatal(got)
	}
	for _, text := range []string{"길게 일하기", "확인합니다", "중간 말", "다시"} {
		n := 0
		for _, item := range req.Items {
			if item.Text == text {
				n++
			}
		}
		if n != 1 {
			t.Fatalf("%q %d times in %+v", text, n, req.Items)
		}
	}
	if out := req.output(t, "fg"); !strings.Contains(out, "다시 시작") {
		t.Fatal(out)
	}
	n, ok := strings.CutPrefix(req.output(t, "bg"), "id=")
	if !ok {
		t.Fatal(req.output(t, "bg"))
	}
	req.reply(chatFn("old", "shell_output", `{"id":`+n+`}`))
	req = m.next("chat")
	if out := req.output(t, "old"); !strings.HasPrefix(out, "error:") || !strings.Contains(out, "끊겼다") {
		t.Fatal(out)
	}
	req.reply(chatText("끝"))
	c.chatWait(id, "idle")
}
