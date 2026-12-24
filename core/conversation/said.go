package conversation

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/session"
)

// Said is what one part of a Task told another. A part is "orchestrator", "reviewer" or the id of a piece.
// Findings come from the reviewer, and go on to the piece that is to fix them.
type Said struct {
	At       string            `json:"at"`
	From     string            `json:"from"`
	To       string            `json:"to"`
	Text     string            `json:"text"`
	Stop     bool              `json:"stop,omitempty"` // the piece was stopped, for what the text says
	Findings []session.Finding `json:"findings,omitempty"`
}

type saidWords struct {
	said []Said
	// calls are those of the orchestrator that gave nothing back yet, with where what they told stands, or -1.
	calls map[string]toldCall
	// found is what the last candidate was turned down for. A piece is given some of it by number.
	found []session.Finding
}

type toldCall struct {
	name string
	at   int
}

// ReadSaid finds in the transcripts of the orchestrator of a Task, the oldest first, what it and the other parts told each other.
// What the pieces were first given and what the person said stands in the database.
func ReadSaid(ctx context.Context, paths []string) ([]Said, error) {
	w := saidWords{calls: map[string]toldCall{}}
	for _, path := range paths {
		for row, err := range session.Rows(ctx, path, 0) {
			if err != nil {
				return nil, err
			}
			switch {
			case row.Item == nil:
			case row.Item.Kind == "function_call":
				w.called(row)
			case row.Source == "tool_output":
				w.gave(row)
			}
		}
	}
	// What a call told that then failed was not told.
	return slices.DeleteFunc(w.said, func(s Said) bool { return s.To == "" }), nil
}

func (w *saidWords) tell(row session.Row, from, to, text string, findings []session.Finding) {
	w.said = append(w.said, Said{At: row.At.Format(time.RFC3339Nano), From: from, To: to, Text: strings.TrimSpace(text), Findings: findings})
}

// called takes what a call tells at once: with some the output comes only when a piece has something to say.
func (w *saidWords) called(row session.Row) {
	call := row.Item
	var args struct {
		Piece, Text, Reason, Focus string
		Findings                   []int
	}
	_ = json.Unmarshal([]byte(call.Arguments), &args)
	before := len(w.said)
	switch call.Name {
	case "answer":
		w.tell(row, "orchestrator", args.Piece, args.Text+"\n\n"+args.Reason, nil)
	case "fix":
		w.tell(row, "orchestrator", args.Piece, "", slices.DeleteFunc(slices.Clone(w.found), func(f session.Finding) bool { return !slices.Contains(args.Findings, f.Number) }))
	case "stop":
		w.tell(row, "orchestrator", args.Piece, args.Reason, nil)
		w.said[before].Stop = true
	case "review":
		w.tell(row, "orchestrator", "reviewer", args.Focus, nil)
	}
	told := toldCall{call.Name, before}
	if len(w.said) == before {
		told.at = -1
	}
	w.calls[call.CallID] = told
}

// gave takes what came back with a call: the words of a piece, or the findings of the reviewer.
func (w *saidWords) gave(row session.Row) {
	call, ok := w.calls[row.Item.CallID]
	if !ok {
		return
	}
	delete(w.calls, row.Item.CallID)
	out := session.PlainOutput(row.Item.Output, row.Work)
	if strings.HasPrefix(out, "error: ") {
		if call.at >= 0 {
			w.said[call.at].To = ""
		}
		return
	}
	switch call.name {
	case "spawn", "wait", "answer", "fix":
		var event struct {
			Piece, Question string
			Report          *struct{ Summary, Detail string }
		}
		decodeFirst(out, &event)
		if event.Question != "" {
			w.tell(row, event.Piece, "orchestrator", event.Question, nil)
		}
		if event.Report != nil {
			w.tell(row, event.Piece, "orchestrator", event.Report.Summary+"\n\n"+event.Report.Detail, nil)
		}
	case "review":
		var review struct{ Findings []session.Finding }
		decodeFirst(out, &review)
		w.tell(row, "reviewer", "orchestrator", "", review.Findings) // none: it found nothing
	case "propose_done":
		var verdict struct {
			Findings []session.Finding
			Reviewed bool
			Earlier  int `json:"previous_check_round"`
		}
		decodeFirst(out, &verdict)
		w.found = verdict.Findings
		// The same files are not reviewed again, and what a check found has its key.
		if verdict.Reviewed && verdict.Earlier == 0 {
			w.tell(row, "reviewer", "orchestrator", "", slices.DeleteFunc(slices.Clone(w.found), func(f session.Finding) bool { return f.FailureKey != "" }))
		}
	}
}

// decodeFirst reads the object an output begins with. Notes for the model can stand behind it.
func decodeFirst(out string, v any) {
	_ = json.NewDecoder(strings.NewReader(out)).Decode(v)
}
