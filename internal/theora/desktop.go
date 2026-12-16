package theora

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"sync"

	"github.com/almightie0214/igor-theora/core/store"
)

type DesktopEvent struct {
	Sequence   uint64 `json:",omitempty"`
	Line       *DesktopLine
	Executable string
	store.PushNotice
}

type DesktopLine struct {
	Level string `json:"level"`
	Text  string `json:"text"`
}

type consoleOutput struct {
	sequence   uint64
	closing    bool
	failure    error
	progress   chan string
	terminal   io.Writer
	executable string
	mu         sync.Mutex
	lines      []DesktopEvent
	clients    map[chan DesktopEvent]bool
}

func (o *consoleOutput) report(text string, err error) {
	if err == nil {
		o.line("progress", text)
		return
	}
	// The command and the shutdown response already deliver the final
	// error. Do not also print or stream it as a diagnostic.
	failure := fmt.Errorf("%s: %w", text, err)
	o.mu.Lock()
	if o.closing {
		o.failure = errors.Join(o.failure, failure)
		o.mu.Unlock()
		return
	}
	o.mu.Unlock()
	o.line("error", failure.Error())
}

func (o *consoleOutput) line(level, text string) {
	fmt.Fprintln(o.terminal, text)
	o.publish(DesktopEvent{Line: &DesktopLine{level, text}})
}

func (o *consoleOutput) startClosing() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.closing = true
}

func (o *consoleOutput) closeError() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.failure
}

func (o *consoleOutput) publish(e DesktopEvent) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if e.Line != nil {
		o.sequence++
		e.Sequence = o.sequence
		if o.closing && e.Line.Level == "progress" {
			select {
			case o.progress <- e.Line.Text:
			default:
			}
		}
		if len(o.lines) == 32 {
			o.lines = slices.Delete(o.lines, 0, 1)
		}
		o.lines = append(o.lines, e)
	}
	for ch := range o.clients {
		select {
		case ch <- e:
		default:
			delete(o.clients, ch)
			close(ch)
		}
	}
}

func (o *consoleOutput) stream(w http.ResponseWriter, r *http.Request) {
	var after uint64
	if raw := r.URL.Query().Get("after"); raw != "" {
		cursor, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			http.Error(w, "안내 순번이 올바르지 않습니다", http.StatusBadRequest)
			return
		}
		after = cursor
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	ch := make(chan DesktopEvent, 64)
	ch <- DesktopEvent{Executable: o.executable}
	o.mu.Lock()
	for _, line := range o.lines {
		if line.Sequence > after {
			ch <- line
		}
	}
	o.clients[ch] = true
	o.mu.Unlock()
	defer func() { o.mu.Lock(); delete(o.clients, ch); o.mu.Unlock() }()
	rc := http.NewResponseController(w)
	enc := json.NewEncoder(w)
	for rc.Flush() == nil {
		select {
		case <-r.Context().Done():
			return
		case e, ok := <-ch:
			if !ok || enc.Encode(e) != nil {
				return
			}
		}
	}
}
