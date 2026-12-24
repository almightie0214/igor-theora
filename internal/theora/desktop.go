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
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

type DesktopEvent struct {
	At         time.Time `json:",omitzero"`
	Notice     *Notice   `json:",omitempty"`
	Sequence   uint64    `json:",omitempty"`
	Error      string    `json:",omitempty"`
	PortNotice string    `json:",omitempty"`
	err        error     // what Error says
}

type consoleOutput struct {
	home     string
	sequence uint64
	closing  bool
	failure  error
	progress chan string
	terminal io.Writer
	mu       sync.Mutex
	history  []DesktopEvent
	clients  map[chan DesktopEvent]bool
}

func (o *consoleOutput) report(text *lang.Text, err error) {
	if err != nil {
		err = fmt.Errorf("%w: %w", text, err)
	}
	line := text.In(config.Language(o.home))
	o.mu.Lock()
	if o.closing && err != nil {
		// The command and shutdown response already deliver the final error.
		o.failure = errors.Join(o.failure, err)
		o.mu.Unlock()
		return
	}
	if o.closing {
		select {
		case o.progress <- line:
		default:
		}
	}
	o.mu.Unlock()
	if err != nil {
		o.failureNotice(err)
		return
	}
	fmt.Fprintln(o.terminal, line)
}

func (o *consoleOutput) failureNotice(err error) {
	text := config.Language(o.home).Error(err)
	fmt.Fprintln(o.terminal, text)
	o.publish(DesktopEvent{Error: text, err: err})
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
	if e.Error != "" || e.PortNotice != "" {
		o.sequence++
		e.Sequence, e.At = o.sequence, time.Now()
		if len(o.history) == 32 {
			o.history = slices.Delete(o.history, 0, 1)
		}
		o.history = append(o.history, e)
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

// lastErrors are the last twenty that the console told of since it started.
func (o *consoleOutput) lastErrors() []DesktopEvent {
	o.mu.Lock()
	defer o.mu.Unlock()
	errors := slices.DeleteFunc(slices.Clone(o.history), func(e DesktopEvent) bool { return e.Error == "" })
	return errors[max(0, len(errors)-20):]
}

func (o *consoleOutput) stream(w http.ResponseWriter, r *http.Request) {
	var after uint64
	if raw := r.URL.Query().Get("after"); raw != "" {
		cursor, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			http.Error(w, "invalid cursor", http.StatusBadRequest)
			return
		}
		after = cursor
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	ch := make(chan DesktopEvent, 64)
	o.mu.Lock()
	for _, line := range o.history {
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
