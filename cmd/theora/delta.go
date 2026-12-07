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
	data, _ := json.Marshal(delta{id, ev.Text, ev.Restart})
	a.publish("event: delta\ndata: " + string(data) + "\n\n")
}

func (a *consoleAPI) settingsChanged() {
	a.publish("event: settings\ndata: {}\n\n")
}

func (a *consoleAPI) publish(frame string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for ch := range a.streams {
		select {
		case ch <- frame:
		default:
			// A slow reader reconnects and obtains the current text from the detail API.
			close(ch)
			delete(a.streams, ch)
		}
	}
}
func (a *consoleAPI) listenUpdates() (chan string, func()) {
	ch := make(chan string, 128)
	a.mu.Lock()
	if a.streams == nil {
		a.streams = map[chan string]bool{}
	}
	a.streams[ch] = true
	a.mu.Unlock()
	return ch, func() { a.mu.Lock(); delete(a.streams, ch); a.mu.Unlock() }
}
