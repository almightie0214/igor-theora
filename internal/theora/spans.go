package theora

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"time"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/store"
)

func (a *consoleAPI) spanRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/conversations/{id}/spans", a.jsonHandler(a.look(a.conversationSpans)))
	mux.HandleFunc("GET /api/tasks/{id}/spans", a.jsonHandler(a.look(a.taskSpans)))
}

// conversationSpans tells where the time of a conversation went.
func (a *consoleAPI) conversationSpans(r *http.Request) (any, error) {
	return a.conversations.Spans(r.Context(), r.PathValue("id"))
}

// taskSpans tells where the time of a Task went: its sessions, its checks and the stops that a person started again after.
func (a *consoleAPI) taskSpans(r *http.Request) (any, error) {
	id := r.PathValue("id")
	detail, err := a.db.ConsoleDetail(r.Context(), id)
	if err != nil {
		return nil, err
	}
	all := conversation.Spans{Spans: []conversation.Span{}}
	for _, raw := range detail.Sessions {
		var session struct{ ID int64 }
		if err := json.Unmarshal(raw, &session); err != nil {
			return nil, err
		}
		path, _, err := a.db.TranscriptPath(id, session.ID)
		if err != nil {
			return nil, err
		}
		read, err := conversation.ReadSpans(r.Context(), path, nil)
		if errors.Is(err, fs.ErrNotExist) { // The session has not asked its model yet.
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, span := range read.Spans {
			span.Session = session.ID
			all.Spans = append(all.Spans, span)
		}
	}
	for _, raw := range detail.Rounds {
		var round struct{ Verdict *gate.Verdict }
		if err := json.Unmarshal(raw, &round); err != nil {
			return nil, err
		}
		if round.Verdict != nil {
			all.Spans = append(all.Spans, checkSpans(round.Verdict.Checks)...)
		}
	}
	all.Sort()
	stops, err := stopSpans(detail.Decisions, all.Spans)
	if err != nil {
		return nil, err
	}
	all.Spans = append(all.Spans, stops...)
	all.Sort()
	return all, nil
}

func checkSpans(checks []gate.CheckResult) (spans []conversation.Span) {
	for _, c := range checks {
		if !c.Start.IsZero() { // One that was not run.
			spans = append(spans, conversation.Span{Kind: "check", Act: c.Stage, Name: store.Line(c.Command, 140),
				Start: c.Start, End: c.Start.Add(c.Elapsed), Failed: c.Exit != 0 || c.Stopped != ""})
		}
	}
	return spans
}

// stopSpans are the stretches from where the Task stopped to the first thing after, which a person started.
func stopSpans(decisions []json.RawMessage, work []conversation.Span) (spans []conversation.Span, err error) {
	for _, raw := range decisions {
		var d struct {
			Kind string
			At   time.Time `json:"recorded_at"`
		}
		if err := json.Unmarshal(raw, &d); err != nil {
			return nil, err
		}
		if d.Kind != "stop" {
			continue
		}
		for _, next := range work {
			if next.Start.After(d.At) {
				spans = append(spans, conversation.Span{Kind: "wait", Act: "start", Start: d.At, End: next.Start})
				break
			}
		}
	}
	return spans, nil
}
