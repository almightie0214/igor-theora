package main_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
	"github.com/coder/websocket"
)

// printLine is a shell line that prints word-ok; the typed line itself never shows that text.
func printLine(word string) string {
	if runtime.GOOS == "windows" {
		return fmt.Sprintf("Write-Output ('%s' + '-ok')", word)
	}
	return fmt.Sprintf("echo %s''-ok", word)
}

// childLine starts a long process from the shell and prints its id and the shell's.
var childLine = map[string]string{
	"windows": `$p = Start-Process ping -ArgumentList '-n','300','127.0.0.1' -PassThru -WindowStyle Hidden; "child-$($p.Id) shell-$PID"`,
	"linux":   `sleep 300 & echo child-$! shell-$$`,
}[runtime.GOOS]

var (
	terminalEscapes = regexp.MustCompile(`\x1b(\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(\x07|\x1b\\)|[@-Z\\-_])`)
	childIDs        = regexp.MustCompile(`child-(\d+) shell-(\d+)`)
)

// terminalSocket is a page's WebSocket to a terminal tab: what it typed and what it saw.
type terminalSocket struct {
	t       *testing.T
	conn    *websocket.Conn
	mu      sync.Mutex
	out     strings.Builder
	end     string // the console's {"end"} message
	closed  bool
	changed chan struct{}
}

func dialTerminal(t *testing.T, c *testConsole, path string, n int) *terminalSocket {
	t.Helper()
	url := "ws" + strings.TrimPrefix(c.base, "http") + path + "/terminals/" + strconv.Itoa(n) + "/ws"
	conn, _, err := websocket.Dial(t.Context(), url, &websocket.DialOptions{HTTPClient: c.client, HTTPHeader: http.Header{"Origin": {c.base}}})
	if err != nil {
		t.Fatal(err)
	}
	conn.SetReadLimit(1 << 20)
	s := &terminalSocket{t: t, conn: conn, changed: make(chan struct{}, 1)}
	t.Cleanup(func() { conn.CloseNow() })
	go func() {
		defer func() {
			s.mu.Lock()
			s.closed = true
			s.mu.Unlock()
			s.signal()
		}()
		for {
			kind, data, err := conn.Read(t.Context())
			if err != nil {
				return
			}
			s.mu.Lock()
			if kind == websocket.MessageText {
				var end struct{ End string }
				json.Unmarshal(data, &end)
				s.end = end.End
			} else {
				s.out.Write(data)
			}
			s.mu.Unlock()
			s.signal()
		}
	}()
	return s
}

func (s *terminalSocket) signal() {
	select {
	case s.changed <- struct{}{}:
	default:
	}
}

func (s *terminalSocket) typeLine(line string) {
	s.t.Helper()
	if err := s.conn.Write(s.t.Context(), websocket.MessageBinary, []byte(line+"\r")); err != nil {
		s.t.Fatal(err)
	}
}

// screen is the output so far without terminal escapes.
func (s *terminalSocket) screen() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return terminalEscapes.ReplaceAllString(s.out.String(), "")
}

// wait returns the first match of pattern in the output, waiting while output comes.
func (s *terminalSocket) wait(pattern *regexp.Regexp) []string {
	s.t.Helper()
	for {
		if m := pattern.FindStringSubmatch(s.screen()); m != nil {
			return m
		}
		s.mu.Lock()
		closed := s.closed
		s.mu.Unlock()
		if closed {
			s.t.Fatalf("terminal closed before %s: %q", pattern, s.screen())
		}
		select {
		case <-s.changed:
		case <-time.After(30 * time.Second):
			s.t.Fatalf("no output for %s: %q", pattern, s.screen())
		}
	}
}

// waitEnd waits for the console to end the tab and returns why it says it did.
func (s *terminalSocket) waitEnd() string {
	s.t.Helper()
	for {
		s.mu.Lock()
		end, closed := s.end, s.closed
		s.mu.Unlock()
		if closed {
			return end
		}
		select {
		case <-s.changed:
		case <-time.After(30 * time.Second):
			s.t.Fatalf("terminal still open: %q", s.screen())
		}
	}
}

// startChild has the shell start a long process and returns its id and the shell's.
func (s *terminalSocket) startChild() []int {
	s.t.Helper()
	s.typeLine(childLine)
	m := s.wait(childIDs)
	child, _ := strconv.Atoi(m[1])
	shell, _ := strconv.Atoi(m[2])
	return []int{child, shell}
}

func openTerminal(c *testConsole, path string, want int) int {
	c.t.Helper()
	var tab struct{ N int }
	if err := json.Unmarshal(c.call("POST", path+"/terminals", map[string]int{"cols": 100, "rows": 30}, want), &tab); err != nil && want == 200 {
		c.t.Fatal(err)
	}
	return tab.N
}

// A person's shell in the panel: it answers typing over a WebSocket that only the console's
// own pages may open, the assistant types into it only as the host shell's judgment allows, and
// it ends with everything it started when the console dies or the conversation is archived.
func TestConsoleTerminal(t *testing.T) {
	t.Parallel()
	judged := func(command string, result codex.Response) testdir.Answer {
		return testdir.Check(result, func(q codex.Request) {
			if state := actionState(t, q); state.Tool != "terminal_run" || state.Command != command || state.Dir != state.Project {
				t.Errorf("terminal command review: %+v", state)
			}
		})
	}
	c := actionConsole(t, testdir.Steps(judged(printLine("run"), riskScores(0.1, 0.1, 0.1)), judged(printLine("asked"), riskScores(0.9, 0.1, 1))))
	c.mode = "full"
	c.sandboxOpen()
	n := openTerminal(c.testConsole, c.path, 200)
	page := dialTerminal(t, c.testConsole, c.path, n)
	page.typeLine(printLine("typed"))
	page.wait(regexp.MustCompile(`typed-ok`))

	url := "ws" + strings.TrimPrefix(c.base, "http") + c.path + "/terminals/" + strconv.Itoa(n) + "/ws"
	for _, origin := range []string{"http://evil.example", strings.Replace(c.base, "http:", "https:", 1)} {
		if _, resp, err := websocket.Dial(t.Context(), url, &websocket.DialOptions{HTTPClient: c.client, HTTPHeader: http.Header{"Origin": {origin}}}); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
			t.Fatalf("terminal from origin %s: %v %v", origin, resp, err)
		}
	}

	assistantUsesTerminal(c, page, n)

	started := page.startChild()
	c.stop()
	for _, pid := range started {
		waitProcessEnd(t, pid)
	}

	console := startConsole(t, c.home, c.profile, "")
	n = openTerminal(console, c.path, 200)
	page = dialTerminal(t, console, c.path, n)
	started = page.startChild()
	console.call("POST", c.path+"/archive", nil, 200)
	for _, pid := range started {
		waitProcessEnd(t, pid)
	}
	if end := page.waitEnd(); !strings.Contains(end, "셸이 끝남") {
		t.Fatalf("tab end after archiving: %q", end)
	}
	openTerminal(console, c.path, http.StatusConflict)
}

// assistantUsesTerminal has the assistant type into tab n: once allowed by the judging model,
// once only after the person approves, then it reads the tab back without terminal escapes.
func assistantUsesTerminal(c *sandboxChat, page *terminalSocket, n int) {
	t := c.t
	t.Helper()
	c.sandboxSend("Run in my terminal", testdir.CallReply("terminal_run", "tab", n, "command", printLine("run")))
	if out := c.sandboxResult("Run in my terminal"); !strings.Contains(out, "run-ok") {
		t.Fatalf("terminal_run result: %q", out)
	}
	page.wait(regexp.MustCompile(`run-ok`))
	c.sandboxSend("Ask me first", testdir.CallReply("terminal_run", "tab", n, "command", printLine("asked")))
	p := c.sandboxPending()
	if !p.Host || p.Tool != "terminal_run" || !strings.Contains(p.Summary, "터미널 탭: "+strconv.Itoa(n)) || strings.Contains(page.screen(), "asked") {
		t.Fatalf("terminal command asked as %+v, screen %q", p, page.screen())
	}
	c.sandboxAnswer(p, "allow_once")
	if out := c.sandboxResult("Ask me first"); !strings.Contains(out, "asked-ok") {
		t.Fatalf("approved terminal_run result: %q", out)
	}
	c.sandboxSend("Read my terminal", testdir.CallReply("terminal_read", "tab", n, "lines", 50))
	if out := c.sandboxResult("Read my terminal"); !strings.Contains(out, "typed-ok") || !strings.Contains(out, "asked-ok") || strings.Contains(out, "\x1b") {
		t.Fatalf("terminal_read result: %q", out)
	}
}
