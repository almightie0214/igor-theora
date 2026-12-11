package conversation

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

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
	if over := len(s.tail) - screenKeep; over > 0 {
		s.tail = s.tail[:copy(s.tail, s.tail[over:])]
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
// unique in the conversation for the console's life. A tab whose shell ended stays, with
// why, until the person closes it.
type TerminalTab struct {
	N       int    `json:"n"`
	Name    string `json:"name"`
	*Screen `json:"-"`
	term    *sandbox.Terminal
	mu      sync.Mutex // orders typing: the person's input and the assistant's lines
	typed   bool       // the person typed after the last line they ended
	gen     uint64     // counts the person's typing
}

func (t *TerminalTab) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]any{"n": t.N, "name": t.Name, "end": t.Ended()})
}

// terminalReports are what a terminal answers by itself (cursor position, device
// attributes, focus, colors), not keys a person pressed.
var terminalReports = regexp.MustCompile(`\x1b\[[0-9;?>]*[Rcn]|\x1b\[[IO]|\x1b\][0-9]+;[^\x07\x1b]*(\x07|\x1b\\)`)

// Input types what the person typed on their page. Enter and Ctrl+C end a line.
func (t *TerminalTab) Input(p []byte) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if keys := terminalReports.ReplaceAll(p, nil); len(keys) > 0 {
		t.gen++
		end := bytes.LastIndexAny(keys, "\r\n\x03")
		t.typed = end < len(keys)-1
	}
	_, err := t.term.Write(p)
	return err
}

func (t *TerminalTab) Resize(cols, rows int) error { return t.term.Resize(cols, rows) }

// ready says where the shell is when a line typed now goes to the shell and only it,
// and the count of the person's typing that stays while that holds.
func (t *TerminalTab) ready() (dir string, gen uint64, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if why := t.Ended(); why != "" {
		return "", 0, errors.New("탭의 셸이 끝남: " + why)
	}
	if t.typed {
		return "", 0, errors.New("사람이 입력 중인 줄이 있음: 사람이 그 줄을 끝낸 뒤 다시 시도한다")
	}
	dir, err = t.term.State()
	return dir, t.gen, err
}

// run types the assistant's line if the person typed nothing since gen and the shell still
// has the terminal.
func (t *TerminalTab) run(ctx context.Context, line string, gen uint64) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.gen != gen {
		return errors.New("판정 뒤 사람이 탭에 입력함: 다시 시도한다")
	}
	if _, err := t.term.State(); err != nil {
		return err
	}
	done := make(chan error, 1)
	// ponytail: a write the turn gave up on ends when the terminal closes.
	go func() { _, err := t.term.Write([]byte(line + "\r")); done <- err }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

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

// CloseTerminal ends a shell tab: the shell and every process it started, and removes it.
func (e *Engine) CloseTerminal(id string, n int) error {
	e.terms.mu.Lock()
	tabs := e.terms.tabs[id]
	i := slices.IndexFunc(tabs, func(t *TerminalTab) bool { return t.N == n })
	if i < 0 {
		e.terms.mu.Unlock()
		_, err := e.Terminal(id, n)
		return err
	}
	tab := tabs[i]
	e.terms.tabs[id] = slices.Delete(slices.Clone(tabs), i, i+1)
	e.terms.mu.Unlock()
	e.terminalsChanged(id)
	return terminalClose(tab)
}

// CloseTerminals ends and removes all of a conversation's shell tabs, or every
// conversation's for id "". What a shell left behind shows in its conversation and on the
// console's error output.
func (e *Engine) CloseTerminals(id string) {
	e.terms.mu.Lock()
	closing := map[string][]*TerminalTab{}
	for c, list := range e.terms.tabs {
		if id == "" || c == id {
			closing[c] = list
			delete(e.terms.tabs, c)
		}
	}
	e.terms.mu.Unlock()
	for c, tabs := range closing {
		var err error
		for _, t := range tabs {
			err = errors.Join(err, terminalClose(t))
		}
		if err != nil {
			line := "터미널 셸 정리 실패: " + err.Error()
			fmt.Fprintln(os.Stderr, c, line)
			if record := e.Store.ConversationEvent(c, "notice", "turn", line, map[string]string{"text": line}); record != nil {
				fmt.Fprintln(os.Stderr, c, line, record)
			}
		}
	}
}

func terminalClose(t *TerminalTab) error {
	if err := t.term.Close(); err != nil {
		return fmt.Errorf("탭 %d %s: %w", t.N, t.Name, err)
	}
	return nil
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

// terminalCheck is the tab state a terminal command was judged in.
type terminalCheck struct {
	tab     *TerminalTab
	gen     uint64
	command string
}

// powershellPrompt is PowerShell's default prompt, the folder Windows tells only the screen.
var powershellPrompt = regexp.MustCompile(`(?m)^PS (.+)>\z`)

// terminalAsk fills a terminal command's ask with its tab as it stands: the line runs in
// the person's shell, in its folder and its state, only when the shell alone reads it.
func (l *live) terminalAsk(p *Pending, arguments string) error {
	l.judgedTerminal = nil
	var a struct {
		Tab     int
		Command string
	}
	if err := json.Unmarshal([]byte(arguments), &a); err != nil {
		return err
	}
	// Tab completes, arrows recall history, Ctrl keys edit: what runs would not be what was judged.
	if strings.IndexFunc(a.Command, unicode.IsControl) >= 0 {
		return errors.New("명령에 제어 문자(줄바꿈, 탭, Esc, Ctrl 키 등)가 있음: 한 줄의 글자만 입력한다")
	}
	tab, err := l.Terminal(l.c.ID, a.Tab)
	if err != nil {
		return err
	}
	dir, gen, err := tab.ready()
	if err != nil {
		return err
	}
	past, _, stop := tab.Watch()
	stop()
	p.Screen = lastLines(plainText(past), 15)
	if m := powershellPrompt.FindStringSubmatch(p.Screen); dir == "" && m != nil {
		dir = m[1]
	}
	p.Dir = cmp.Or(dir, "알 수 없음")
	l.judgedTerminal = &terminalCheck{tab, gen, a.Command}
	return nil
}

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
		harness("terminal_run", "사람의 터미널 탭에 명령 한 줄을 입력한다. 그 셸의 지금 폴더와 상태에서 돌고, 샌드박스 밖이라 격리 밖 실행과 같은 권한 확인을 거친다. 사람이 줄을 치는 중이거나 셸 말고 다른 프로그램이 돌면 입력하지 않는다. 출력이 1초 멈출 때까지 기다려 그 사이 출력을 돌려준다. 이어지는 출력은 terminal_read로 읽는다.",
			map[string]any{"tab": integer, "command": map[string]string{"type": "string"}}, []string{"tab", "command"}, func(ctx context.Context, raw json.RawMessage) (string, error) {
				if err := parse(raw); err != nil {
					return "", err
				}
				judged := l.judgedTerminal
				l.judgedTerminal = nil
				if judged == nil || judged.tab.N != a.Tab || judged.command != a.Command {
					return "", errors.New("판정한 터미널 입력이 없음")
				}
				tab := judged.tab
				_, next, stop := tab.Watch()
				defer stop()
				if err := tab.run(ctx, a.Command, judged.gen); err != nil {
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
