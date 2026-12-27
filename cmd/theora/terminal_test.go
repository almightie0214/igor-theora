package main_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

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

var (
	terminalEscapes = regexp.MustCompile(`\x1b(\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(\x07|\x1b\\)|[@-Z\\-_])`)
	childIDs        = regexp.MustCompile(`child-([\d,]+) shell-(\d+)`)
)

// terminalSocket is a page's WebSocket to a terminal tab: what it typed and what it saw.
type terminalSocket struct {
	activity processIO
	t        *testing.T
	conn     *websocket.Conn
	mu       sync.Mutex
	out      strings.Builder
	end      string // the console's {"end"} message
	closed   bool
	changed  chan struct{}
}

func dialTerminal(t *testing.T, c *testConsole, path, run string, n int) *terminalSocket {
	t.Helper()
	url := "ws" + strings.TrimPrefix(c.base, "http") + path + "/terminals/" + strconv.Itoa(n) + "/ws?run=" + run
	return dialScreen(t, c, url)
}

func dialScreen(t *testing.T, c *testConsole, url string) *terminalSocket {
	t.Helper()
	conn, resp, err := websocket.Dial(t.Context(), url, &websocket.DialOptions{HTTPClient: c.client, HTTPHeader: http.Header{"Origin": {c.base}}})
	if err != nil {
		if resp != nil {
			t.Fatalf("terminal: %v: %s", err, responseDetail(resp))
		}
		t.Fatal(err)
	}
	conn.SetReadLimit(1 << 20)
	s := &terminalSocket{activity: c.activity, t: t, conn: conn, changed: make(chan struct{}, 1)}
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
		if _, _, err := waitProcessEvent(s.activity, s.changed, 30*time.Second); err != nil {
			s.t.Fatalf("no output for %s: %q: %v", pattern, s.screen(), err)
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
		if _, _, err := waitProcessEvent(s.activity, s.changed, 30*time.Second); err != nil {
			s.t.Fatalf("terminal still open: %q: %v", s.screen(), err)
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

func waitProcessesEnd(t *testing.T, pids []int) {
	t.Helper()
	for _, pid := range pids {
		waitProcessEnd(t, pid)
	}
}

func openTerminal(c *testConsole, path string, want int) int {
	c.t.Helper()
	var tab struct{ N int }
	if err := json.Unmarshal(c.call("POST", path+"/terminals", map[string]int{"cols": 100, "rows": 30}, want), &tab); err != nil && want == 200 {
		c.t.Fatal(err)
	}
	return tab.N
}

// terminalRun is the console run its tab numbers are from.
func terminalRun(c *testConsole, path string) string {
	c.t.Helper()
	var list struct{ Run string }
	if err := json.Unmarshal(c.call("GET", path+"/terminals", nil, 200), &list); err != nil || list.Run == "" {
		c.t.Fatalf("terminal list run %q: %v", list.Run, err)
	}
	return list.Run
}

// A person's shell in the panel: it answers typing over a WebSocket that only the console's
// own pages may open, and it ends with everything it started, a daemon too, when the person
// closes the tab or exits the shell, the console dies, or the conversation is archived. A page
// of the console before a restart does not attach to the new console's tab of its number.
func TestConsoleTerminal(t *testing.T) {
	t.Parallel()
	c := actionConsole(t, nil)
	c.mode = "full"
	c.sandboxOpen()
	run := terminalRun(c.testConsole, c.path)
	n := openTerminal(c.testConsole, c.path, 200)
	page := dialTerminal(t, c.testConsole, c.path, run, n)
	page.typeLine(printLine("typed"))
	page.wait(regexp.MustCompile(`typed-ok`))

	url := "ws" + strings.TrimPrefix(c.base, "http") + c.path + "/terminals/" + strconv.Itoa(n) + "/ws?run=" + run
	for _, origin := range []string{"http://evil.example", strings.Replace(c.base, "http:", "https:", 1)} {
		if _, resp, err := websocket.Dial(t.Context(), url, &websocket.DialOptions{HTTPClient: c.client, HTTPHeader: http.Header{"Origin": {origin}}}); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
			if resp == nil {
				t.Fatalf("terminal from origin %s: %v", origin, err)
			}
			t.Fatalf("terminal from origin %s: %v: %s", origin, err, responseDetail(resp))
		}
	}
	tabsEnd(c.testConsole, c.path, run)

	started := page.startChild()
	c.stop()
	waitProcessesEnd(t, started)

	console := startConsole(t, c.home, c.profile, "")
	console.waitCleanup()
	again := openTerminal(console, c.path, 200)
	if end := dialTerminal(t, console, c.path, run, again).waitEnd(); !strings.Contains(end, "콘솔이 다시 켜져") {
		t.Fatalf("tab of the console before the restart: %q", end)
	}
	page = dialTerminal(t, console, c.path, terminalRun(console, c.path), again)
	started = page.startChild()
	console.call("POST", c.path+"/archive", nil, 200)
	waitProcessesEnd(t, started)
	if end := page.waitEnd(); !strings.Contains(end, "셸이 끝남") {
		t.Fatalf("tab end after archiving: %q", end)
	}
	openTerminal(console, c.path, http.StatusConflict)
}

// tabsEnd closes one tab and exits the shell of another: each ends what its shell started,
// and an exited shell's tab stays with its end until the person closes it.
func tabsEnd(c *testConsole, path, run string) {
	t := c.t
	t.Helper()
	closed := openTerminal(c, path, 200)
	var running struct{ Tabs []map[string]any }
	if err := json.Unmarshal(c.call("GET", path+"/terminals", nil, 200), &running); err != nil || slices.ContainsFunc(running.Tabs, func(tab map[string]any) bool { _, ended := tab["end"]; return ended }) {
		t.Fatalf("running tabs %v: %v", running.Tabs, err)
	}
	page := dialTerminal(t, c, path, run, closed)
	started := page.startChild()
	// What runs in it would end with it, so that takes a second word.
	if body := c.call("DELETE", path+"/terminals/"+strconv.Itoa(closed), nil, 409); !regexp.MustCompile(`(?i)닫지 않았습니다: (ping|sleep)`).Match(body) {
		t.Fatalf("close of a shell at work: %s", body)
	}
	if list := c.atWork(); len(list) != 1 || list[0].Kind != "shell" || !regexp.MustCompile(`(?i)^(ping|sleep)$`).MatchString(list[0].Line) {
		t.Fatalf("work with a program in one of two shells: %+v", list)
	}
	page.typeLine(printLine("alive"))
	page.wait(regexp.MustCompile(`alive-ok`))
	c.call("DELETE", path+"/terminals/"+strconv.Itoa(closed)+"?anyway", nil, 200)
	waitProcessesEnd(t, started)
	page.waitEnd()
	if list := c.atWork(); len(list) != 0 {
		t.Fatalf("work with an idle shell: %+v", list)
	}

	exited := openTerminal(c, path, 200)
	page = dialTerminal(t, c, path, run, exited)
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
