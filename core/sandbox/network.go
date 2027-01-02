package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/core/lang"
	"io"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// NetworkMemory shares a host and port decision across concurrent workers of a session.
type NetworkMemory struct {
	mu      sync.Mutex
	entries map[string]*networkEntry
}

type networkEntry struct {
	ready  chan struct{}
	allow  bool
	reason string
	void   bool // whoever asked went away before it was decided
}

func (m *NetworkMemory) Decide(ctx context.Context, host string, port int, decide func() (bool, string)) (bool, string) {
	key := net.JoinHostPort(host, strconv.Itoa(port))
	m.mu.Lock()
	for entry := m.entries[key]; entry != nil; entry = m.entries[key] {
		m.mu.Unlock()
		select {
		case <-ctx.Done():
			return false, ctx.Err().Error()
		case <-entry.ready:
			if !entry.void {
				return entry.allow, entry.reason
			}
		}
		m.mu.Lock()
	}
	if m.entries == nil {
		m.entries = make(map[string]*networkEntry)
	}
	entry := &networkEntry{ready: make(chan struct{})}
	m.entries[key] = entry
	m.mu.Unlock()
	entry.allow, entry.reason = decide()
	m.mu.Lock()
	if ctx.Err() != nil {
		entry.void = true
		delete(m.entries, key)
	}
	close(entry.ready)
	m.mu.Unlock()
	return entry.allow, entry.reason
}

// Forget drops the decisions about the hosts match picks, so that the next connection is decided anew.
func (m *NetworkMemory) Forget(match func(host string) bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	maps.DeleteFunc(m.entries, func(key string, _ *networkEntry) bool {
		host, _, err := net.SplitHostPort(key)
		return err == nil && match(host)
	})
}

type runningCommand struct {
	printed func([]byte)
	left    func(uint64)
	line    string
	ended   chan struct{}
	denied  []string
	blocked map[string]bool
}

func (c *runningCommand) active() bool {
	select {
	case <-c.ended:
		return false
	default:
		return true
	}
}

// end lets go of what waits for the command. The caller holds the worker's lock.
func (c *runningCommand) end() {
	if c.active() {
		close(c.ended)
	}
}

// joinNotes puts the client's blocked connections before the worker's own note:
// a result that starts with a blocked connection names it in the conversation summary.
func joinNotes(note string, denied []string) string {
	return strings.Join(slices.DeleteFunc(append(slices.Clone(denied), note), func(s string) bool { return s == "" }), "\n")
}

func (w *Worker) commandResult(id uint64, result *Result, done bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if c := w.commands[id]; c != nil {
		result.Note = joinNotes(result.Note, c.denied)
		c.denied, c.blocked = nil, nil
		if done {
			c.end()
			delete(w.commands, id)
		}
	}
}

type networkQuery struct {
	Failure, CloseFailure, Code string
	Denials                     []deniedPath
	Problems                    []string
	ID                          uint64 `json:"id"`
	Host                        string `json:"host"`
	Port                        int    `json:"port"`
}

// The launcher prefixes its own questions with a random value from the settings pipe.
type launcherMessages struct {
	targets        grantTargets
	diagnostic     bytes.Buffer
	startFailure   error
	closeFailure   error
	releaseFailure error
	prefix         string
	partial        []byte
	answer         func(networkQuery)
}

func (s *launcherMessages) Write(p []byte) (int, error) {
	s.partial = append(s.partial, p...)
	for {
		line, rest, ok := bytes.Cut(s.partial, []byte{'\n'})
		if !ok {
			break
		}
		if raw, ok := bytes.CutPrefix(line, []byte(s.prefix)); ok {
			s.message(raw)
		} else {
			s.diagnostic.Write(line)
			s.diagnostic.WriteByte('\n')
		}
		s.partial = rest
	}
	return len(p), nil
}

type networkPolicy func(context.Context, string, int, []string) (bool, string)

func (w *Worker) answerNetwork(ctx context.Context, q networkQuery, policy networkPolicy, out io.Writer) {
	w.mu.Lock()
	var active []*runningCommand
	var lines []string
	for _, id := range slices.Sorted(maps.Keys(w.commands)) {
		c := w.commands[id]
		if c.active() {
			active = append(active, c)
			lines = append(lines, c.line)
		}
	}
	w.mu.Unlock()
	allow, reason := false, lang.Say("접속 판단 없음")
	if policy != nil {
		// The launcher does not say which command connects, so the question stays while any of them can use the answer.
		asked, close := context.WithCancel(ctx)
		go func() {
			defer close()
			for _, c := range active {
				select {
				case <-c.ended:
				case <-asked.Done():
					return
				}
			}
		}()
		allow, reason = policy(asked, q.Host, q.Port, lines)
		close()
	}
	w.mu.Lock()
	if !allow {
		line := lang.Say("네트워크 막힘: %s — %s", q.Host, strings.Join(strings.Fields(reason), " "))
		for _, c := range active {
			if !c.blocked[q.Host] {
				if c.blocked == nil {
					c.blocked = map[string]bool{}
				}
				c.blocked[q.Host] = true
				c.denied = append(c.denied, line)
			}
		}
	}
	w.mu.Unlock()
	err := json.NewEncoder(out).Encode(map[string]any{"id": q.ID, "allow": allow, "reason": reason})
	if err != nil {
		w.cancel()
	}
}

func (s *launcherMessages) message(raw []byte) {
	var q networkQuery
	if json.Unmarshal(raw, &q) == nil {
		if q.ID != 0 {
			s.answer(q)
		} else if q.CloseFailure != "" {
			switch q.Code {
			case "acl_release_failed", "srt_win_timeout":
				s.releaseFailure = errors.New(q.CloseFailure)
			default:
				s.closeFailure = errors.New(q.CloseFailure)
			}
		} else if q.Failure != "" {
			failure := errors.New(q.Failure)
			switch q.Code {
			case "acl_write_dac_denied":
				failure = s.targets.accessError(q.Denials, q.Problems, failure)
			case "wfp_loopback_mismatch", "reinstall_required":
				failure = reinstallError(failure)
			}
			s.startFailure = failure
		}
	}
}
