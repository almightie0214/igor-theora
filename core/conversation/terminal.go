package conversation

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
)

// screenKeep is how much recent output a screen keeps for a view that attaches later or
// the assistant's terminal_read. It is kept in memory only.
const screenKeep = 256 << 10

// Screen is a stream of terminal output: a shell tab, or a background command's output.
// It keeps the recent tail and hands what comes next to its watchers.
type Screen struct {
	mu       sync.Mutex
	tail     []byte
	watchers map[chan []byte]bool
	end      string // why the stream ended, once it has
}

func (s *Screen) write(p []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tail = append(s.tail, p...)
	// Trimming only past twice the limit keeps writes cheap.
	if len(s.tail) > 2*screenKeep {
		s.tail = slices.Clone(s.tail[len(s.tail)-screenKeep:])
	}
	for ch := range s.watchers {
		select {
		case ch <- slices.Clone(p):
		default:
			// A watcher that fell behind attaches again and reads the tail.
			close(ch)
			delete(s.watchers, ch)
		}
	}
}

// finish ends the stream for its watchers; why says how, as the view shows it.
func (s *Screen) finish(why string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.end != "" {
		return
	}
	s.end = why
	for ch := range s.watchers {
		close(ch)
	}
	clear(s.watchers)
}

// Watch returns the kept output and a channel of the output after it. The channel closes
// when the stream ends (Ended then says why) or when the watcher fell behind.
func (s *Screen) Watch() (past []byte, next <-chan []byte, stop func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := make(chan []byte, 256)
	if s.end != "" {
		close(ch)
	} else {
		if s.watchers == nil {
			s.watchers = map[chan []byte]bool{}
		}
		s.watchers[ch] = true
	}
	return slices.Clone(s.tail), ch, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.watchers[ch] {
			delete(s.watchers, ch)
			close(ch)
		}
	}
}

// Ended says why the stream ended, or is empty while it runs.
func (s *Screen) Ended() string { s.mu.Lock(); defer s.mu.Unlock(); return s.end }

// TerminalTab is a person's shell in the conversation's terminal view. Its number stays
// unique in the conversation for the console's life.
type TerminalTab struct {
	N       int    `json:"n"`
	Name    string `json:"name"`
	*Screen `json:"-"`
	term    *sandbox.Terminal
}

func (t *TerminalTab) Input(p []byte) error        { _, err := t.term.Write(p); return err }
func (t *TerminalTab) Resize(cols, rows int) error { return t.term.Resize(cols, rows) }

// terminals holds every conversation's open shell tabs, in opening order.
type terminals struct {
	mu   sync.Mutex
	tabs map[string][]*TerminalTab
	last map[string]int
}

// OpenTerminal starts a shell tab in the conversation's project folder, outside any sandbox.
func (e *Engine) OpenTerminal(id string, cols, rows int) (*TerminalTab, error) {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return nil, err
	}
	term, err := sandbox.StartTerminal(e.Worker, c.Repo, cols, rows)
	if err != nil {
		return nil, fmt.Errorf("셸을 띄우지 못함: %w", err)
	}
	e.terms.mu.Lock()
	// Close takes this lock after the engine's end, so no shell outlives it.
	if err := e.ctx.Err(); err != nil {
		e.terms.mu.Unlock()
		return nil, errors.Join(err, term.Close())
	}
	e.terms.last[id]++
	tab := &TerminalTab{N: e.terms.last[id], Name: term.Name, Screen: &Screen{}, term: term}
	if tab.N > 1 {
		tab.Name += " " + strconv.Itoa(tab.N)
	}
	e.terms.tabs[id] = append(e.terms.tabs[id], tab)
	e.terms.mu.Unlock()
	e.terminalsChanged(id)
	go func() {
		buf := make([]byte, 32<<10)
		for {
			n, err := term.Read(buf)
			if n > 0 {
				tab.write(buf[:n])
			}
			if err != nil {
				break
			}
		}
		why := "셸이 끝남"
		if err := term.Close(); err != nil {
			why += " · 정리 실패: " + err.Error()
		} else if code := term.Exit(); code != 0 {
			why += " · 종료 코드 " + strconv.Itoa(code)
		}
		tab.finish(why)
		e.terms.mu.Lock()
		e.terms.tabs[id] = slices.DeleteFunc(e.terms.tabs[id], func(t *TerminalTab) bool { return t == tab })
		e.terms.mu.Unlock()
		e.terminalsChanged(id)
	}()
	return tab, nil
}

// Terminals lists the conversation's open shell tabs.
func (e *Engine) Terminals(id string) []*TerminalTab {
	e.terms.mu.Lock()
	defer e.terms.mu.Unlock()
	return append([]*TerminalTab{}, e.terms.tabs[id]...)
}

func (e *Engine) Terminal(id string, n int) (*TerminalTab, error) {
	tabs := e.Terminals(id)
	if i := slices.IndexFunc(tabs, func(t *TerminalTab) bool { return t.N == n }); i >= 0 {
		return tabs[i], nil
	}
	names := make([]string, len(tabs))
	for i, t := range tabs {
		names[i] = strconv.Itoa(t.N) + " " + t.Name
	}
	if len(names) == 0 {
		return nil, errors.New("열린 터미널 탭이 없음")
	}
	return nil, fmt.Errorf("터미널 탭 %d 없음. 열린 탭: %s", n, strings.Join(names, ", "))
}

// CloseTerminal ends a shell tab: the shell and every process it started.
func (e *Engine) CloseTerminal(id string, n int) error {
	tab, err := e.Terminal(id, n)
	if err != nil {
		return err
	}
	return tab.term.Close()
}

// CloseTerminals ends all of a conversation's shell tabs, or every conversation's for id "".
func (e *Engine) CloseTerminals(id string) error {
	e.terms.mu.Lock()
	var tabs []*TerminalTab
	for c, list := range e.terms.tabs {
		if id == "" || c == id {
			tabs = append(tabs, list...)
		}
	}
	e.terms.mu.Unlock()
	var err error
	for _, t := range tabs {
		err = errors.Join(err, t.term.Close())
	}
	return err
}

func (e *Engine) terminalsChanged(id string) {
	if e.TerminalsChanged != nil {
		e.TerminalsChanged(id)
	}
}

var (
	escapes   = regexp.MustCompile(`\x1b(\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(\x07|\x1b\\)|[@-Z\\-_])`)
	emptyRows = regexp.MustCompile(`\n{3,}`)
)

// plainText turns terminal output into the lines a person would read: escape sequences go,
// a cursor move to another row starts a line, and a carriage return rewrites its line.
func plainText(out []byte) string {
	out = escapes.ReplaceAllFunc(out, func(seq []byte) []byte {
		if len(seq) > 2 && seq[1] == '[' && bytes.ContainsAny(seq[len(seq)-1:], "Hf") {
			return []byte("\n")
		}
		return nil
	})
	var lines []string
	for line := range strings.SplitSeq(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n") {
		if i := strings.LastIndexByte(strings.TrimRight(line, "\r"), '\r'); i >= 0 {
			line = line[i+1:]
		}
		lines = append(lines, strings.TrimRight(line, " \r"))
	}
	// Repainted screens leave runs of empty rows.
	return strings.TrimSpace(emptyRows.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}

func lastLines(text string, n int) string {
	lines := strings.Split(text, "\n")
	return strings.Join(lines[max(0, len(lines)-n):], "\n")
}

// terminalQuiet is how long a terminal_run waits for more output before it answers.
const terminalQuiet = time.Second

// terminalTools read the person's terminal tabs and type into them.
func (l *live) terminalTools() []session.HarnessTool {
	var a struct {
		Tab     int
		Lines   int
		Command string
	}
	parse := func(raw json.RawMessage) error {
		a.Tab, a.Lines, a.Command = 0, 200, ""
		return json.Unmarshal(raw, &a)
	}
	integer := map[string]string{"type": "integer"}
	return []session.HarnessTool{
		harness("terminal_read", "사람이 콘솔 패널에 연 터미널 탭의 최근 출력을 읽는다. tab은 탭 번호, lines는 끝에서부터 읽을 줄 수(기본 200).",
			map[string]any{"tab": integer, "lines": integer}, []string{"tab"}, func(_ context.Context, raw json.RawMessage) (string, error) {
				if err := parse(raw); err != nil {
					return "", err
				}
				tab, err := l.Terminal(l.c.ID, a.Tab)
				if err != nil {
					return "", err
				}
				past, _, stop := tab.Watch()
				stop()
				return lastLines(plainText(past), max(1, a.Lines)), nil
			}),
		harness("terminal_run", "사람의 터미널 탭에 명령 한 줄을 입력한다. 샌드박스 밖 셸이라 격리 밖 실행과 같은 권한 확인을 거친다. 출력이 1초 멈출 때까지 기다려 그 사이 출력을 돌려준다. 이어지는 출력은 terminal_read로 읽는다.",
			map[string]any{"tab": integer, "command": map[string]string{"type": "string"}}, []string{"tab", "command"}, func(ctx context.Context, raw json.RawMessage) (string, error) {
				if err := parse(raw); err != nil {
					return "", err
				}
				if strings.ContainsAny(a.Command, "\r\n") {
					return "", errors.New("명령은 한 줄이어야 함")
				}
				tab, err := l.Terminal(l.c.ID, a.Tab)
				if err != nil {
					return "", err
				}
				_, next, stop := tab.Watch()
				defer stop()
				if err := tab.Input([]byte(a.Command + "\r")); err != nil {
					return "", err
				}
				var out []byte
				quiet := time.NewTimer(terminalQuiet)
				defer quiet.Stop()
				for len(out) < screenKeep {
					select {
					case <-ctx.Done():
						return "", ctx.Err()
					case <-quiet.C:
						return lastLines(plainText(out), 200), nil
					case p, ok := <-next:
						if !ok {
							return lastLines(plainText(out), 200) + "\n(" + cmp.Or(tab.Ended(), "출력이 너무 빨라 따라가지 못함: terminal_read로 읽는다") + ")", nil
						}
						out = append(out, p...)
						quiet.Reset(terminalQuiet)
					}
				}
				return lastLines(plainText(out), 200) + "\n(출력이 계속됨: terminal_read로 읽는다)", nil
			}),
	}
}
