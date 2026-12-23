package theora

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

func (a *consoleAPI) startCursor(r *http.Request) (int64, error) {
	if ids, ok := r.Header["Last-Event-Id"]; ok {
		return cursor(ids[0])
	}
	if q := r.URL.Query(); q.Has("after") {
		return cursor(q.Get("after"))
	}
	return a.db.LastEventID()
}

// events streams what happens. A screen in the background asks for the states of conversations and Tasks only.
func (a *consoleAPI) events(w http.ResponseWriter, r *http.Request) {
	background := r.URL.Query().Get("only") == "attention"
	updates, release := a.listenUpdates(background)
	defer release()
	after, err := a.startCursor(r)
	if err != nil {
		a.respond(w, nil, err)
		return
	}
	changed, err := a.subscription()
	if err != nil {
		a.respond(w, nil, err)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	controller := http.NewResponseController(w)
	ping := time.NewTicker(30 * time.Second)
	defer ping.Stop()
	if _, err := fmt.Fprint(w, attentionFrame(true, a.conversations.Attentions())); err != nil {
		return
	}
	if background {
		if controller.Flush() == nil {
			waitForChange(r.Context(), nil, updates, ping.C, w, controller)
		}
		return
	}
	// ready ends the replay and carries the cursor even when nothing was missed.
	after, err = a.sendEvents(w, after)
	if err != nil {
		return
	}
	if _, err := fmt.Fprintf(w, "id: %d\nevent: ready\ndata: %d\n\n", after, after); err != nil {
		return
	}
	for controller.Flush() == nil && waitForChange(r.Context(), changed, updates, ping.C, w, controller) {
		if changed, err = a.subscription(); err != nil {
			return
		}
		if after, err = a.sendEvents(w, after); err != nil {
			return
		}
	}
}
func waitForChange(ctx context.Context, changed <-chan struct{}, updates <-chan string, ping <-chan time.Time, w http.ResponseWriter, controller *http.ResponseController) bool {
	for {
		select {
		case <-ctx.Done():
			return false
		case <-changed:
			return true
		case frame, ok := <-updates:
			if !ok {
				return false
			}
			if _, err := fmt.Fprint(w, frame); err != nil || controller.Flush() != nil {
				return false
			}
		case <-ping:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil || controller.Flush() != nil {
				return false
			}
		}
	}
}
func (a *consoleAPI) sendEvents(w http.ResponseWriter, after int64) (int64, error) {
	const batch = 500
	events, err := a.db.Events(after, batch+1)
	if err != nil {
		return after, err
	}
	if len(events) > batch {
		last, err := a.db.LastEventID()
		if err != nil {
			return after, err
		}
		_, err = fmt.Fprintf(w, "id: %d\nevent: reset\ndata: %d\n\n", last, last)
		return last, err
	}
	for _, e := range events {
		data, err := json.Marshal(e)
		if err != nil {
			return after, err
		}
		if _, err = fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", e.ID, e.Kind, data); err != nil {
			return after, err
		}
		after = e.ID
	}
	return after, nil
}
