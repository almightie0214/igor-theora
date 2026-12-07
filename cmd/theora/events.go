package main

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
func (a *consoleAPI) events(w http.ResponseWriter, r *http.Request) {
	deltas, release := a.listenDeltas()
	defer release()
	after, err := a.startCursor(r)
	if err != nil {
		respond(w, nil, err)
		return
	}
	changed, err := a.subscription()
	if err != nil {
		respond(w, nil, err)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	controller := http.NewResponseController(w)
	ping := time.NewTicker(30 * time.Second)
	defer ping.Stop()
	// ready ends the replay. It carries the cursor even when nothing was missed, and how many events were replayed.
	after, replayed, err := a.sendEvents(w, after)
	if err != nil {
		return
	}
	if _, err := fmt.Fprintf(w, "id: %d\nevent: ready\ndata: %d\n\n", after, replayed); err != nil {
		return
	}
	for controller.Flush() == nil && waitForChange(r.Context(), changed, deltas, ping.C, w, controller) {
		if changed, err = a.subscription(); err != nil {
			return
		}
		if after, _, err = a.sendEvents(w, after); err != nil {
			return
		}
	}
}
func waitForChange(ctx context.Context, changed <-chan struct{}, deltas <-chan []byte, ping <-chan time.Time, w http.ResponseWriter, controller *http.ResponseController) bool {
	for {
		select {
		case <-ctx.Done():
			return false
		case <-changed:
			return true
		case data, ok := <-deltas:
			if !ok {
				return false
			}
			if _, err := fmt.Fprintf(w, "event: delta\ndata: %s\n\n", data); err != nil || controller.Flush() != nil {
				return false
			}
		case <-ping:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil || controller.Flush() != nil {
				return false
			}
		}
	}
}
func (a *consoleAPI) sendEvents(w http.ResponseWriter, after int64) (int64, int, error) {
	const batch = 500
	events, err := a.db.Events(after, batch+1)
	if err != nil {
		return after, 0, err
	}
	if len(events) > batch {
		last, err := a.db.LastEventID()
		if err != nil {
			return after, 0, err
		}
		_, err = fmt.Fprintf(w, "id: %d\nevent: reset\ndata: %d\n\n", last, last)
		return last, 0, err
	}
	for _, e := range events {
		data, err := json.Marshal(e)
		if err != nil {
			return after, 0, err
		}
		if _, err = fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", e.ID, e.Kind, data); err != nil {
			return after, 0, err
		}
		after = e.ID
	}
	return after, len(events), nil
}
