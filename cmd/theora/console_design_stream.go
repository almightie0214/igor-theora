package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

func consoleDesignStreamRoutes() []consoleRoute {
	return []consoleRoute{{
		match:  func(path string) bool { _, ok := designAddress(path, "/api/design/stream/"); return ok },
		method: http.MethodGet, fetchSite: true,
		serve: func(w http.ResponseWriter, r *http.Request, target consoleTarget, _ *consoleControl) {
			r = r.WithContext(context.WithValue(r.Context(), designStreamSource{}, designStreamSource{signals: target.signals}))
			consoleDesignRead(w, r, target.Store, target.Path)
		},
	}}
}

type designStreamAddress struct {
	chat, turn, run, after int64
	cursor                 bool
}

func designStreamQuery(r *http.Request) (a designStreamAddress, err error) {
	a.chat, _ = designAddress(r.URL.Path, "/api/design/stream/")
	q, err := parseDesignStreamQuery(r)
	if err != nil {
		return a, err
	}
	a.turn, a.run = q["turn"], q["run"]
	a.after, a.cursor = q["after"]
	if id := r.Header.Get("Last-Event-ID"); id != "" {
		a.after, err = strconv.ParseInt(id, 10, 64)
		a.cursor = true
	}
	if err != nil || a.chat < 1 || a.turn < 1 || a.run < 1 || a.after < 0 {
		return a, errors.New("invalid design stream identity or cursor")
	}
	return a, nil
}

func parseDesignStreamQuery(r *http.Request) (map[string]int64, error) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, err
	}
	result := map[string]int64{}
	for key, values := range q {
		if len(values) != 1 || (key != "turn" && key != "run" && key != "after") {
			return nil, errors.New("invalid design stream parameter")
		}
		result[key], err = strconv.ParseInt(values[0], 10, 64)
		if err != nil || result[key] < 0 {
			return nil, errors.New("invalid design stream parameter")
		}
	}
	return result, nil
}

type designStreamSource struct {
	signals *consoleSignals
	project string
}

func consoleDesignStream(w http.ResponseWriter, r *http.Request, s *store.Store) {
	source, ok := r.Context().Value(designStreamSource{}).(designStreamSource)
	if !ok || source.signals == nil {
		consoleJSON(w, nil, errors.New("design change source unavailable"), 503)
		return
	}
	changes, remove, err := source.signals.subscribeChanges(source.project, []string{"design_chats", "design_turns", "runs", "events"})
	if err != nil {
		consoleJSON(w, nil, err, 503)
		return
	}
	defer remove()
	a, err := designStreamQuery(r)
	if err != nil {
		consoleJSON(w, nil, errors.New("invalid design stream query"), 400)
		return
	}
	ctx, stop, err := newConsoleStream(r.Context(), source.signals.ctx, w)
	if err != nil {
		if ctx.Err() == nil {
			consoleJSON(w, nil, err, http.StatusInternalServerError)
		}
		return
	}
	defer stop()
	batch, err := s.ReadDesignStream(ctx, a.chat, a.turn, a.run, a.after)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		code := designStreamStatus(err)
		consoleJSON(w, nil, errors.New(http.StatusText(code)), code)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	if !batch.Active {
		designStreamTerminal(w, ctx, s, a, batch.Latest)
		return
	}
	items, cursor, err := designStreamProjection(ctx, s, a)
	if ctx.Err() != nil {
		return
	}
	if errors.Is(err, store.ErrDesignStreamRun) {
		designStreamTerminal(w, ctx, s, a, a.after)
		return
	}
	if err != nil {
		consoleJSON(w, nil, errors.New("design stream unavailable"), 500)
		return
	}
	if !designStreamWrite(w, "snapshot", cursor, consoleRow{"chat": a.chat, "turn": a.turn, "run": a.run, "items": items}) {
		return
	}
	keep := time.NewTicker(30 * time.Second)
	defer keep.Stop()
	feed := designStreamFeed{changes: changes, keep: keep.C,
		read: func(after int64) (store.DesignStreamBatch, error) {
			return s.ReadDesignStream(ctx, a.chat, a.turn, a.run, after)
		},
		terminal: func(after int64) { designStreamTerminal(w, ctx, s, a, after) },
	}
	designStreamUpdates(w, ctx, feed, a, cursor)
}

func designStreamStatus(err error) int {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return http.StatusNotFound
	case errors.Is(err, store.ErrDesignTurnChatMismatch), errors.Is(err, store.ErrDesignStreamRun):
		return http.StatusConflict
	case errors.Is(err, store.ErrDesignStreamCursor):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

func designStreamTerminal(w http.ResponseWriter, ctx context.Context, s *store.Store, a designStreamAddress, cursor int64) {
	chat, turns, err := s.DesignChat(ctx, a.chat)
	if err != nil {
		return
	}
	stopping, err := designStopping(ctx, s, turns)
	if err != nil {
		return
	}
	rows := []consoleRow{}
	for _, turn := range turns {
		row, err := designTurnRow(turn, stopping[turn.RunID])
		if err != nil {
			return
		}
		rows = append(rows, row)
	}
	var draft json.RawMessage
	if len(chat.Draft) > 0 {
		draft = chat.Draft
	}
	designStreamWrite(w, "terminal", cursor, consoleRow{"chat": designChatRow(chat), "turns": rows, "draft": draft})
}

type designStreamFeed struct {
	changes  <-chan struct{}
	keep     <-chan time.Time
	read     func(int64) (store.DesignStreamBatch, error)
	terminal func(int64)
}

func designStreamUpdates(w http.ResponseWriter, ctx context.Context, feed designStreamFeed, a designStreamAddress, cursor int64) {
	for {
		batch, err := feed.read(cursor)
		if errors.Is(err, store.ErrDesignStreamRun) || (err == nil && !batch.Active) {
			if batch.Latest > cursor {
				cursor = batch.Latest
			}
			feed.terminal(cursor)
			return
		}
		if err != nil {
			return
		}
		if batch.Cursor > cursor {
			cursor = batch.Cursor
			if !designStreamWrite(w, "update", cursor, consoleRow{"chat": a.chat, "turn": a.turn, "run": a.run, "events": batch.Events}) {
				return
			}
			if cursor < batch.Latest {
				continue
			}
		}
		if !feed.wait(w, ctx) {
			return
		}
	}
}

func (feed designStreamFeed) wait(w http.ResponseWriter, ctx context.Context) bool {
	for {
		select {
		case <-ctx.Done():
			return false
		case <-feed.changes:
			return true
		case <-feed.keep:
			if !consoleStreamWrite(w, ": keepalive\n\n") {
				return false
			}
		}
	}
}

// A reconnect rebuilds only through the requested cursor; a fresh connection starts at the current high water.
func designStreamProjection(ctx context.Context, s *store.Store, a designStreamAddress) ([]store.DesignStreamEvent, int64, error) {
	items := []store.DesignStreamEvent{} // the console reads a list; null ends its live connection
	var cursor int64
	target := a.after
	for {
		batch, err := s.ReadDesignStream(ctx, a.chat, a.turn, a.run, cursor)
		if err != nil {
			return nil, 0, err
		}
		if cursor == 0 && !a.cursor {
			target = batch.Latest
		}
		for _, e := range batch.Events {
			if e.Seq > target {
				break
			}
			items = designStreamFold(items, e)
		}
		if batch.Cursor >= target {
			return items, target, nil
		}
		cursor = batch.Cursor
	}
}

func designStreamSame(a, b store.DesignStreamEvent) bool {
	return a.Kind == b.Kind && a.Item == b.Item && a.Request == b.Request && a.Attempt == b.Attempt
}

func designStreamFold(items []store.DesignStreamEvent, e store.DesignStreamEvent) []store.DesignStreamEvent {
	for i, old := range items {
		if !designStreamSame(old, e) {
			continue
		}
		switch e.Op {
		case "append":
			items[i].Text += e.Text
			items[i].Seq = e.Seq
		case "reset":
			return append(items[:i], items[i+1:]...)
		case "end", "truncated":
			items[i].Op = e.Op
			items[i].Seq = e.Seq
			items[i].Truncated = old.Truncated || e.Op == "truncated"
		default:
			items[i] = e
		}
		return items
	}
	if e.Op != "reset" {
		items = append(items, e)
	}
	return items
}

func designStreamWrite(w http.ResponseWriter, event string, cursor int64, value any) bool {
	data, err := json.Marshal(value)
	if err != nil {
		return false
	}
	return consoleStreamWrite(w, fmt.Sprintf("id: %d\nevent: %s\ndata: %s\n\n", cursor, event, data))
}
