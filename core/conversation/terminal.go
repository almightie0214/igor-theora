package conversation

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

// screenKeep is how much recent output a screen keeps for a view that attaches later.
// It is kept in memory only.
const screenKeep = 256 << 10

// Screen is a stream of terminal output: a shell tab, or a background command's output.
// It keeps the recent tail and hands what comes next to its watchers.
type Screen struct {
	mu       sync.Mutex
	tail     []byte
	watchers map[chan []byte]bool
	end      error // why the stream ended, once it has
}

func (s *Screen) write(p []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tail = append(s.tail, p...)
	if len(s.tail) > screenKeep {
		s.tail = s.tail[:copy(s.tail, ending(s.tail, screenKeep))]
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

// recent is the end of what the screen shows, at most n bytes.
func (s *Screen) recent(n int) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(ending(s.tail, n))
}

// ending is the end of p, at most n bytes, which starts with a whole character.
func ending(p []byte, n int) []byte {
	if len(p) <= n {
		return p
	}
	p = p[len(p)-n:]
	for i := range min(len(p), utf8.UTFMax) {
		if utf8.RuneStart(p[i]) {
			return p[i:]
		}
	}
	return p
}

// finish ends the stream for its watchers; why says how, as the view shows it.
func (s *Screen) finish(why error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.end != nil {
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
	if s.end != nil {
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

// Ended says why the stream ended, or is nil while it runs.
func (s *Screen) Ended() error { s.mu.Lock(); defer s.mu.Unlock(); return s.end }

// TerminalTab is a person's shell in the conversation's terminal view. Its number stays
// unique in the conversation for the console's life. A tab whose shell ended stays, with
// why, until the person closes it.
type TerminalTab struct {
	N int
	*Screen
	term    *sandbox.Terminal
	Shell   string                 // its kind, by id
	first   string                 // its name until the person gives it one
	name    atomic.Pointer[string] // the one the person gave it
	running atomic.Pointer[string]
	looking atomic.Bool // a look at what runs is due
	changed func()
}

func (t *TerminalTab) Name() string {
	if name := t.name.Load(); name != nil {
		return *name
	}
	return t.first
}

// Running names what the shell started that still runs.
func (t *TerminalTab) Running() string {
	if name := t.running.Load(); name != nil {
		return *name
	}
	return ""
}

// Exit is the shell's exit code, once Ended says it ended.
func (t *TerminalTab) Exit() int { return t.term.Exit() }

// look sees what runs a moment after something was typed or printed: a command starts with
// the one and ends with the other. A tab nobody uses costs nothing.
func (t *TerminalTab) look() {
	if t.looking.Swap(true) {
		return
	}
	time.AfterFunc(300*time.Millisecond, func() {
		t.looking.Store(false)
		t.see()
	})
}

// see learns what runs now. When it cannot be told, the shell stands for it, so that closing
// the tab asks first.
func (t *TerminalTab) see() string {
	running, err := t.term.Running()
	if err != nil {
		running = t.first
	}
	if was := t.running.Swap(&running); running != "" && was == nil || was != nil && *was != running {
		t.changed()
	}
	return running
}

// Hidden says that nobody can tell from here what the shell runs.
func (t *TerminalTab) Hidden() bool { return t.term.Opaque }

// busy names what the end of the shell would cut now, and the shell itself where nobody can tell.
func (t *TerminalTab) busy() string {
	if t.Ended() != nil {
		return ""
	}
	running := t.see()
	if t.Hidden() {
		return cmp.Or(running, t.Name())
	}
	return running
}

func (t *TerminalTab) Input(p []byte) error {
	t.look()
	_, err := t.term.Write(p)
	return err
}
func (t *TerminalTab) Resize(cols, rows int) error { return t.term.Resize(cols, rows) }

// terminals holds every conversation's open shell tabs, in opening order.
type terminals struct {
	mu   sync.Mutex
	tabs map[string][]*TerminalTab
	last map[string]int
	// run tells this console's tabs from a restarted one's, which numbers tabs and
	// background commands from 1 again.
	run string
}

// TerminalRun names this console's run for the tab and background command numbers.
func (e *Engine) TerminalRun() string { return e.terms.run }

// OpenTerminal starts a shell tab in the conversation's project folder, outside any sandbox.
// Without a shell named it is the first this computer has.
func (e *Engine) OpenTerminal(ctx context.Context, id, shell string, cols, rows int) (*TerminalTab, error) {
	c, err := e.ensureFolder(ctx, id)
	if err != nil {
		return nil, err
	}
	shells := sandbox.Shells()
	i := slices.IndexFunc(shells, func(s sandbox.Shell) bool { return shell == "" || s.ID == shell })
	if i < 0 {
		return nil, fmt.Errorf("%w: %s", ErrNoShell, sandbox.ShellTitle(shell, ""))
	}
	term, err := sandbox.StartTerminal(e.Worker, shells[i], c.Folder, cols, rows)
	if err != nil {
		return nil, lang.Errorf("셸을 띄우지 못함: %w", err)
	}
	e.terms.mu.Lock()
	// Close takes this lock after the engine's end, so no shell outlives it.
	if err := e.ctx.Err(); err != nil {
		e.terms.mu.Unlock()
		return nil, errors.Join(err, term.Close())
	}
	e.terms.last[id]++
	tab := &TerminalTab{N: e.terms.last[id], Shell: shells[i].ID, first: term.Name, Screen: &Screen{}, term: term, changed: func() { e.terminalsChanged(id) }}
	for n := 2; slices.ContainsFunc(e.terms.tabs[id], func(t *TerminalTab) bool { return t.first == tab.first }); n++ {
		tab.first = term.Name + " " + strconv.Itoa(n)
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
				tab.look()
			}
			if err != nil {
				break
			}
		}
		why := lang.Errorf("셸이 끝남")
		if err := term.Close(); err != nil {
			why = lang.Errorf("셸이 끝남 · 정리 실패: %w", err)
		} else if code := term.Exit(); code != 0 {
			why = lang.Errorf("셸이 끝남 · 종료 코드 %d", code)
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
		names[i] = strconv.Itoa(t.N) + " " + t.Name()
	}
	if len(names) == 0 {
		return nil, lang.Errorf("열린 터미널 탭이 없음")
	}
	return nil, lang.Errorf("터미널 탭 %d 없음. 열린 탭: %s", n, strings.Join(names, ", "))
}

// NameTerminal gives a shell tab a name, or its first one back for none.
func (e *Engine) NameTerminal(id string, n int, name string) error {
	tab, err := e.Terminal(id, n)
	if err != nil {
		return err
	}
	name = strings.Join(strings.FieldsFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }), " ")
	if utf8.RuneCountInString(name) > 80 {
		return lang.Errorf("이름은 80자까지")
	}
	if name == "" {
		tab.name.Store(nil)
	} else {
		tab.name.Store(&name)
	}
	e.terminalsChanged(id)
	return nil
}

// ErrNoShell says that this computer does not have the shell a person chose, ErrRunning that a shell
// was not closed because something it started still runs.
var (
	ErrNoShell = lang.Errorf("셸을 찾지 못했습니다")
	ErrRunning = lang.Errorf("도는 중이라 닫지 않았습니다")
)

// CloseTerminal ends a shell tab: the shell and every process it started, and removes it.
// While something runs in it, it does so only when told anyway.
func (e *Engine) CloseTerminal(id string, n int, anyway bool) error {
	if tab, err := e.Terminal(id, n); err == nil && !anyway {
		if running := tab.busy(); running != "" {
			return fmt.Errorf("%w: %s", ErrRunning, running)
		}
	}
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
	// Tabs close together, so their cleanup waits overlap.
	failed := map[string][]error{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for c, tabs := range closing {
		for _, t := range tabs {
			wg.Go(func() {
				if err := terminalClose(t); err != nil {
					mu.Lock()
					failed[c] = append(failed[c], err)
					mu.Unlock()
				}
			})
		}
	}
	wg.Wait()
	for c, errs := range failed {
		line, err := lang.Textf("터미널 셸 정리 실패"), errors.Join(errs...)
		e.Report(lang.Textf("%s %w", c, line), errors.Join(err, e.notice(c, lang.Textf("%w: %w", line, err), nil)))
	}
}

func terminalClose(t *TerminalTab) error {
	if err := t.term.Close(); err != nil {
		return lang.Errorf("탭 %d %s: %w", t.N, t.Name(), err)
	}
	return nil
}

func (e *Engine) terminalsChanged(id string) {
	if e.TerminalsChanged != nil {
		e.TerminalsChanged(id)
	}
}
