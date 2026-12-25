package conversation

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

// Span is a stretch of time that a model, a command, a check or the wait for a person took.
type Span struct {
	Kind string `json:"kind"` // model, command, check or wait
	// Act tells those of one kind apart: work, answer or compact of a model, the kind of step of a command, and
	// permission, question, plan, word or start of a wait.
	Act     string    `json:"act,omitempty"`
	Name    string    `json:"name,omitempty"`
	Start   time.Time `json:"start"`
	End     time.Time `json:"end"`
	Failed  bool      `json:"failed,omitzero"`
	Session int64     `json:"session,omitzero"` // of a Task
}

// Filled is what the model's context held when it answered.
type Filled struct {
	At     time.Time `json:"at"`
	Tokens int       `json:"tokens"`
}

// Spans is where the time of a conversation or a Task went.
type Spans struct {
	Spans []Span   `json:"spans"`
	Fill  []Filled `json:"fill,omitempty"`
}

// Spans reads where the time of a conversation went.
func (e *Engine) Spans(ctx context.Context, id string) (Spans, error) {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return Spans{}, err
	}
	waited, err := e.Store.ConversationWaits(id)
	if err != nil {
		return Spans{}, err
	}
	waits := make([]Span, len(waited))
	for i, w := range waited {
		waits[i] = Span{Kind: "wait", Act: w.For, Name: w.Name, Start: w.Start, End: w.End}
	}
	return ReadSpans(ctx, filepath.Join(c.Dir, "transcript.jsonl"), waits)
}

// waiting are the calls that only wait: for the person, or for the pieces and the checks of a Task. What they wait for has
// stretches of its own.
var waiting = map[string]bool{"ask_human": true, "plan": true, "wait": true, "propose_done": true}

// ReadSpans tells what one transcript says of the time its models and commands took. A command that asked a person first
// begins at the answer, and the turn of an agent CLI leaves out the commands it ran.
func ReadSpans(ctx context.Context, transcript string, waits []Span) (Spans, error) {
	answers, err := session.Measurements(ctx, transcript)
	if err != nil {
		return Spans{}, err
	}
	s := Spans{Spans: []Span{}}
	for _, a := range answers {
		for _, call := range a.Tools {
			if call.Timing != nil && !waiting[call.Name] {
				s.Spans = append(s.Spans, carve(commandSpan(call), waits)...)
			}
		}
	}
	s.Spans = append(s.Spans, waits...)
	s.Sort()
	others := slices.Clone(s.Spans)
	for _, a := range answers {
		if a.Timing.Start.IsZero() {
			continue
		}
		span := Span{Kind: "model", Act: "answer", Start: a.Timing.Start, End: a.Timing.End, Failed: a.Failed}
		if a.Memo { // Notes are written while the conversation goes on.
			span.Act = "compact"
			s.Spans = append(s.Spans, span)
			continue
		}
		if len(a.Tools) > 0 {
			span.Act = "work"
		}
		s.Spans = append(s.Spans, carve(span, others)...)
		// An agent CLI counts what all the requests of its turn took in, not what its context holds.
		if a.Input != nil && *a.Input > 0 && !codex.IsCLI(a.Provider) {
			s.Fill = append(s.Fill, Filled{a.Timing.End, *a.Input})
		}
	}
	s.Sort()
	return s, nil
}

// Sort puts the stretches in the order they began.
func (s *Spans) Sort() {
	slices.SortStableFunc(s.Spans, func(a, b Span) int { return a.Start.Compare(b.Start) })
}

func commandSpan(call *session.CallMeasure) Span {
	kind := stepKind(call.Name)
	return Span{Kind: "command", Act: kind, Name: store.Line(cmp.Or(stepTarget(kind, call.Call), call.Name), 140),
		Start: call.Timing.Start, End: call.Timing.End, Failed: call.Exit != nil && *call.Exit != 0}
}

// carve leaves out of a stretch what the others, in the order they began, cover.
func carve(span Span, others []Span) []Span {
	var parts []Span
	from := span.Start
	for _, o := range others {
		if !o.End.After(from) || !o.Start.Before(span.End) {
			continue
		}
		if part := span; o.Start.After(from) {
			part.Start, part.End = from, o.Start
			parts = append(parts, part)
		}
		from = o.End
	}
	if from.Equal(span.Start) {
		return []Span{span}
	}
	if from.Before(span.End) {
		span.Start = from
		parts = append(parts, span)
	}
	// What is left between two of them that follow each other is no time of its own.
	return slices.DeleteFunc(parts, func(p Span) bool { return p.End.Sub(p.Start) < 10*time.Millisecond })
}
