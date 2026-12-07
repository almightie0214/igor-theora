package main

import (
	"encoding/json"

	"github.com/almightie0214/igor-theora/core/codex"
)

type delta struct {
	Conversation string `json:"conversation"`
	Text         string `json:"text"`
	Restart      bool   `json:"restart"`
}

func (a *consoleAPI) publishDelta(id string, ev codex.StreamEvent) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.streams) == 0 {
		return
	}
	data, _ := json.Marshal(delta{id, ev.Text, ev.Restart})
	for ch := range a.streams {
		select {
		case ch <- data:
		default:
			// A slow reader reconnects and obtains the current text from the detail API.
			close(ch)
			delete(a.streams, ch)
		}
	}
}
func (a *consoleAPI) listenDeltas() (chan []byte, func()) {
	ch := make(chan []byte, 128)
	a.mu.Lock()
	if a.streams == nil {
		a.streams = map[chan []byte]bool{}
	}
	a.streams[ch] = true
	a.mu.Unlock()
	return ch, func() { a.mu.Lock(); delete(a.streams, ch); a.mu.Unlock() }
}
