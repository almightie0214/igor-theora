package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
}

func (m *NetworkMemory) Decide(ctx context.Context, host string, port int, decide func() (bool, string)) (bool, string) {
	key := net.JoinHostPort(host, strconv.Itoa(port))
	m.mu.Lock()
	if entry := m.entries[key]; entry != nil {
		m.mu.Unlock()
		select {
		case <-ctx.Done():
			return false, ctx.Err().Error()
		case <-entry.ready:
			return entry.allow, entry.reason
		}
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
		delete(m.entries, key)
	}
	close(entry.ready)
	m.mu.Unlock()
	return entry.allow, entry.reason
}

type runningCommand struct {
	line   string
	active bool
	denied []string
}

// joinNotes puts the client's blocked connections before the worker's own note:
// a result that starts with a blocked connection names it in the conversation summary.
func joinNotes(note string, denied []string) string {
	return strings.Join(slices.DeleteFunc(append(slices.Clone(denied), note), func(s string) bool { return s == "" }), "\n")
}

// MergeWriteWarnings runs before the first command. A reused grant can
// carry warnings from its first propagation, even with a fresh worker.
func (w *Worker) MergeWriteWarnings(previous []string) (all, fresh []string) {
	all = slices.Clip(previous)
	if len(w.writeWarnings) != 0 {
		seen := make(map[string]bool, len(previous))
		for _, line := range previous {
			seen[line] = true
		}
		for _, line := range w.writeWarnings {
			if !seen[line] {
				seen[line] = true
				all = append(all, line)
			}
		}
	}
	w.writeWarnings = all
	return all, all[len(previous):]
}

func (w *Worker) commandResult(id uint64, result *Result, done bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if c := w.commands[id]; c != nil {
		if done && result.Exit != 0 && result.Stopped == "" && len(w.writeWarnings) > 0 {
			// Keep the full list in the conversation or Task. Only the
			// first failing command on this worker needs a reminder.
			warnings := w.writeWarnings
			w.writeWarnings = nil
			summary := WriteLimit
			if len(warnings) > 3 {
				summary = fmt.Sprintf("%s %d건 중 3건", WriteLimit, len(warnings))
				warnings = warnings[:3]
			}
			result.Note = joinNotes(result.Note, []string{summary + " · " + strings.Join(warnings, "\n")})
		}
		result.Note = joinNotes(result.Note, c.denied)
		c.denied = nil
		if done {
			delete(w.commands, id)
		}
	}
}

type networkQuery struct {
	Failure, Code string
	Denials       []deniedPath
	Problems      []string
	ID            uint64 `json:"id"`
	Host          string `json:"host"`
	Port          int    `json:"port"`
}

// The launcher prefixes its own questions with a random value from the settings pipe.
type launcherMessages struct {
	targets    grantTargets
	diagnostic bytes.Buffer
	failure    error
	prefix     string
	partial    []byte
	answer     func(networkQuery)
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
		if c.active {
			active = append(active, c)
			lines = append(lines, c.line)
		}
	}
	w.mu.Unlock()
	allow, reason := false, "접속 판정 없음"
	if policy != nil {
		allow, reason = policy(ctx, q.Host, q.Port, lines)
	}
	w.mu.Lock()
	if !allow {
		line := fmt.Sprintf("네트워크 막힘: %s — %s", q.Host, strings.Join(strings.Fields(reason), " "))
		for _, c := range active {
			if !slices.Contains(c.denied, line) {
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
		} else if q.Failure != "" {
			s.failure = errors.New(q.Failure)
			switch q.Code {
			case "acl_write_dac_denied":
				s.failure = s.targets.accessError(q.Denials, q.Problems, s.failure)
			case "wfp_loopback_mismatch":
				s.failure = loopbackError(s.failure)
			}
		}
	}
}
