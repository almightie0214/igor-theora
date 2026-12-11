package main_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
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

// childLine starts long processes from the shell and prints their ids and the shell's. On
// Linux one of them leaves the shell's session, as a daemon does.
var childLine = map[string]string{
	"windows": `$p = Start-Process ping -ArgumentList '-n','300','127.0.0.1' -PassThru -WindowStyle Hidden; "child-$($p.Id) shell-$PID"`,
	"linux":   `sleep 300 & a=$!; b=$(sh -c 'setsid sleep 300 >/dev/null 2>&1 & echo $!'); echo child-$a,$b shell-$$`,
}[runtime.GOOS]

// foregroundLine runs a program in front of the shell that prints fg-ok, then waits.
var foregroundLine = map[string]string{
	"windows": `ping -n 30 127.0.0.1 | ForEach-Object { 'fg' + '-ok' }`,
	"linux":   `sh -c 'echo fg''-ok; exec sleep 30'`,
}[runtime.GOOS]

var (
	terminalEscapes = regexp.MustCompile(`\x1b(\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(\x07|\x1b\\)|[@-Z\\-_])`)
	childIDs        = regexp.MustCompile(`child-([\d,]+) shell-(\d+)`)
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

// startChild has the shell start long processes and returns their ids and the shell's.
func (s *terminalSocket) startChild() []int {
	s.t.Helper()
	s.typeLine(childLine)
	m := s.wait(childIDs)
	var pids []int
	for _, id := range append(strings.Split(m[1], ","), m[2]) {
		pid, _ := strconv.Atoi(id)
		pids = append(pids, pid)
	}
	return pids
}

func (s *terminalSocket) typeKeys(keys string) {
	s.t.Helper()
	if err := s.conn.Write(s.t.Context(), websocket.MessageBinary, []byte(keys)); err != nil {
		s.t.Fatal(err)
	}
}

// settle waits for word-ok and, on Windows, for the prompt after it: the screen's last line
// is how a PowerShell tab tells its folder.
func (s *terminalSocket) settle(word string) {
	s.t.Helper()
	if runtime.GOOS == "windows" {
		s.wait(regexp.MustCompile(word + `-ok\r?\n\s*PS [^\r\n]*> ?$`))
		return
	}
	s.wait(regexp.MustCompile(word + `-ok`))
}

func waitProcessesEnd(t *testing.T, pids []int) {
	t.Helper()
	for _, pid := range pids {
		waitProcessEnd(t, pid)
	}
}

func sameDir(a, b string) bool {
	x, err := os.Stat(a)
	y, err2 := os.Stat(b)
	return err == nil && err2 == nil && os.SameFile(x, y)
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
// own pages may open, the assistant types into it only where and as the host shell's judgment
// allows, and it ends with everything it started, a daemon too, when the person closes the tab
// or exits the shell, the console dies, or the conversation is archived.
func TestConsoleTerminal(t *testing.T) {
	t.Parallel()
	// The judgment sees the folder the shell is in now: the project, then its parent after
	// the person's cd.
	judged := func(command string, parent bool, result codex.Response) testdir.Answer {
		return testdir.Check(result, func(q codex.Request) {
			state := actionState(t, q)
			dir := state.Project
			if parent {
				dir = filepath.Dir(dir)
			}
			if state.Tool != "terminal_run" || state.Command != command || !sameDir(state.Dir, dir) || !strings.Contains(state.Terminal, "지금 상태") {
				t.Errorf("terminal command review: %+v", state)
			}
		})
	}
	c := actionConsole(t, testdir.Steps(judged(printLine("run"), false, riskScores(0.1, 0.1, 0.1)), judged(printLine("asked"), true, riskScores(0.9, 0.1, 1))))
	c.mode = "full"
	c.sandboxOpen()
	n := openTerminal(c.testConsole, c.path, 200)
	page := dialTerminal(t, c.testConsole, c.path, n)
	page.typeLine(printLine("typed"))
	page.settle("typed")

	url := "ws" + strings.TrimPrefix(c.base, "http") + c.path + "/terminals/" + strconv.Itoa(n) + "/ws"
	for _, origin := range []string{"http://evil.example", strings.Replace(c.base, "http:", "https:", 1)} {
		if _, resp, err := websocket.Dial(t.Context(), url, &websocket.DialOptions{HTTPClient: c.client, HTTPHeader: http.Header{"Origin": {origin}}}); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
			t.Fatalf("terminal from origin %s: %v %v", origin, resp, err)
		}
	}

	assistantUsesTerminal(c, page, n)
	assistantWaitsForTerminal(c, page, n)
	tabsEnd(c.testConsole, c.path)

	started := page.startChild()
	c.stop()
	waitProcessesEnd(t, started)

	console := startConsole(t, c.home, c.profile, "")
	n = openTerminal(console, c.path, 200)
	page = dialTerminal(t, console, c.path, n)
	started = page.startChild()
	console.call("POST", c.path+"/archive", nil, 200)
	waitProcessesEnd(t, started)
	if end := page.waitEnd(); !strings.Contains(end, "셸이 끝남") {
		t.Fatalf("tab end after archiving: %q", end)
	}
	openTerminal(console, c.path, http.StatusConflict)
}

// assistantUsesTerminal has the assistant type into tab n: once allowed by the judging model,
// once, after the person moved the shell to the project's parent, only after the person
// approves a card that shows that folder. Then it reads the tab back without terminal escapes.
func assistantUsesTerminal(c *sandboxChat, page *terminalSocket, n int) {
	t := c.t
	t.Helper()
	c.sandboxSend("Run in my terminal", testdir.CallReply("terminal_run", "tab", n, "command", printLine("run")))
	if out := c.sandboxResult("Run in my terminal"); !strings.Contains(out, "run-ok") {
		t.Fatalf("terminal_run result: %q", out)
	}
	page.wait(regexp.MustCompile(`run-ok`))
	page.typeLine("cd ..")
	page.typeLine(printLine("moved"))
	page.settle("moved")
	c.sandboxSend("Ask me first", testdir.CallReply("terminal_run", "tab", n, "command", printLine("asked")))
	p := c.sandboxPending()
	if !p.Host || p.Tool != "terminal_run" || !strings.Contains(p.Summary, "터미널 탭: "+strconv.Itoa(n)) || !sameDir(p.Dir, filepath.Dir(c.repo)) ||
		!strings.Contains(p.Screen, "moved-ok") || strings.Contains(page.screen(), "asked") {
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

// assistantWaitsForTerminal: the assistant types nothing while the person has a line
// half typed or a program other than the shell runs in front, or with keys that edit the line.
func assistantWaitsForTerminal(c *sandboxChat, page *terminalSocket, n int) {
	t := c.t
	t.Helper()
	refused := func(word, command, why string) {
		t.Helper()
		c.sandboxSend(word, testdir.CallReply("terminal_run", "tab", n, "command", command))
		if out := c.sandboxResult(word); !strings.Contains(out, why) {
			t.Fatalf("%s: terminal_run result %q", word, out)
		}
	}
	page.typeKeys(printLine("left"))
	refused("Type over my line", printLine("over"), "사람이 입력 중인 줄이 있음")
	page.typeKeys("\r")
	page.wait(regexp.MustCompile(`left-ok`))
	refused("Recall history", printLine("up")+"\x1b[A", "제어 문자")
	page.typeLine(foregroundLine)
	page.wait(regexp.MustCompile(`fg-ok`))
	refused("Type into the program", printLine("program"), "셸이 아닌 프로그램")
	// Ctrl+C also drops what was typed before the shell is back at its prompt.
	page.typeKeys("\x03")
	page.wait(regexp.MustCompile(`fg-ok[\s\S]*[$#>] ?$`))
	page.typeLine(printLine("back"))
	page.wait(regexp.MustCompile(`back-ok`))
	if screen := page.screen(); strings.Contains(screen, "over-ok") || strings.Contains(screen, "up-ok") || strings.Contains(screen, "program-ok") {
		t.Fatalf("refused lines ran: %q", screen)
	}
}

// tabsEnd closes one tab and exits the shell of another: each ends what its shell started,
// and an exited shell's tab stays with its end until the person closes it.
func tabsEnd(c *testConsole, path string) {
	t := c.t
	t.Helper()
	closed := openTerminal(c, path, 200)
	page := dialTerminal(t, c, path, closed)
	started := page.startChild()
	c.call("DELETE", path+"/terminals/"+strconv.Itoa(closed), nil, 200)
	waitProcessesEnd(t, started)
	page.waitEnd()

	exited := openTerminal(c, path, 200)
	page = dialTerminal(t, c, path, exited)
	started = page.startChild()
	page.typeLine("exit")
	waitProcessesEnd(t, started)
	if end := page.waitEnd(); !strings.Contains(end, "셸이 끝남") {
		t.Fatalf("tab end after exit: %q", end)
	}
	var list struct {
		Tabs []struct {
			N   int
			End string
		}
	}
	if err := json.Unmarshal(c.call("GET", path+"/terminals", nil, 200), &list); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(list.Tabs, func(tab struct {
		N   int
		End string
	}) bool {
		return tab.N == exited && strings.Contains(tab.End, "셸이 끝남")
	}) ||
		slices.ContainsFunc(list.Tabs, func(tab struct {
			N   int
			End string
		}) bool {
			return tab.N == closed
		}) {
		t.Fatalf("tabs after close and exit: %+v", list.Tabs)
	}
	c.call("DELETE", path+"/terminals/"+strconv.Itoa(exited), nil, 200)
}
