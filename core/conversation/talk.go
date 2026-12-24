package conversation

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

// Talk is what a session of a Task heard, said and did, as items of a conversation. An item's id is where its record begins.
//
// Besides the kinds a conversation has there are "brief", what the session began with, "harness", what Theora itself told
// it, both with only their first line, "said", what the orchestrator told a piece, "spent", the tokens of one answer,
// and "done" after a report.
type Talk struct {
	Items []Item `json:"items"`
	// Next is where to read on. The items before it change no more.
	Next int64 `json:"next"`
}

type talk struct {
	Talk
	open   map[string]openCall
	packed *Sizes // the compaction after which no answer came yet
}

// openCall is a call that gave nothing back yet, with its item.
type openCall struct {
	call codex.Item
	item int
}

// ReadTalk reads the talk of a session from a place that an earlier reading gave, or from its beginning.
func ReadTalk(ctx context.Context, path string, from int64, ended bool) (Talk, error) {
	t := talk{Talk: Talk{Items: []Item{}, Next: from}, open: map[string]openCall{}}
	for row, err := range session.Rows(ctx, path, from) {
		if err != nil {
			return Talk{}, err
		}
		t.read(row)
	}
	if ended {
		for _, o := range t.open {
			for i := range t.Items[o.item].Calls {
				t.Items[o.item].Calls[i].Status = "stopped"
			}
		}
	}
	return t.Talk, nil
}

func (t *talk) add(row session.Row, kind, text string) *Item {
	t.Items = append(t.Items, Item{ID: row.Offset, Kind: kind, Text: text, RecordedAt: row.At.Format(time.RFC3339Nano)})
	return &t.Items[len(t.Items)-1]
}

func (t *talk) read(row session.Row) {
	switch row.Source {
	case "model_request":
		// All that an answer called ended before the next request, but for a memo that is written meanwhile.
		if len(t.open) == 0 && t.packed == nil {
			t.Next = row.End
		}
	case "model_response":
		t.answered(row)
	case "head":
		t.add(row, "brief", store.Line(row.Item.Text, 140))
	case "harness":
		t.add(row, "harness", store.Line(row.Item.Text, 140))
	case "human":
		t.add(row, "human", row.Item.Text)
	case "memory":
		t.packed = &Sizes{From: row.Compaction.InputTokens}
		t.add(row, "compact", "").Compacted = t.packed
	case "tool_output":
		t.gave(row)
	default:
		t.wrote(row)
	}
}

func (t *talk) answered(row session.Row) {
	resp := row.Response
	spent := Spent{Provider: resp.Provider, Model: resp.Model, Effort: resp.Effort}
	for _, attempt := range resp.Tried {
		if attempt.Usage != nil {
			spent.add(*attempt.Usage)
		}
	}
	spent.add(resp.Usage)
	t.add(row, "spent", "").Spent = &spent
	if t.packed != nil && !row.Memo && row.Err == nil {
		t.packed.To, t.packed = new(resp.Usage.Input), nil
	}
}

func (t *talk) wrote(row session.Row) {
	item := *row.Item
	switch item.Kind {
	case "message":
		if item.Text != "" {
			t.add(row, "assistant", item.Text)
		}
	case "reasoning":
		if session.Thought(item) != "" {
			t.add(row, "tools", "").Calls = []Step{{ID: row.Offset, Kind: "think", Name: "think"}}
		}
	case "function_call":
		t.open[item.CallID] = openCall{item, len(t.Items)}
		if item.Name == "ask" { // The question reads as words, answered or not.
			var args struct{ Question string }
			_ = json.Unmarshal([]byte(item.Arguments), &args)
			t.add(row, "assistant", args.Question)
			return
		}
		step := calledAt(row.Offset, item)
		step.Status = "running"
		t.add(row, "tools", "").Calls = []Step{step}
	}
}

func calledAt(offset int64, call codex.Item) Step {
	kind := stepKind(call.Name)
	return Step{ID: offset, Kind: kind, Name: call.Name, Target: stepTarget(kind, call), Call: offset}
}

func (t *talk) gave(row session.Row) {
	o, ok := t.open[row.Item.CallID]
	if !ok {
		return
	}
	delete(t.open, row.Item.CallID)
	it := &t.Items[o.item]
	step := calledAt(it.ID, o.call)
	step.ended(row.Event)
	switch {
	case step.Status == "" && step.Name == "ask":
		t.add(row, "said", row.Item.Output)
	case step.Status == "" && step.Name == "report":
		var report session.Report
		_ = json.Unmarshal([]byte(o.call.Arguments), &report)
		it.Kind, it.Text, it.Calls = "assistant", report.Text(), nil
		t.add(row, "done", "")
	default:
		it.Kind, it.Text, it.Calls = "tools", "", []Step{step}
	}
}

// TalkStep reads what stands whole at a place of a session: a call with what it gave back, a summary of the thinking, or what the session was told.
func TalkStep(ctx context.Context, path string, at int64) (StepDetail, error) {
	var call *codex.Item
	for row, err := range session.Rows(ctx, path, at) {
		if err != nil {
			return StepDetail{}, err
		}
		switch {
		case row.Item == nil:
			if call == nil {
				return StepDetail{}, errNoStep
			}
		case call == nil && row.Item.Kind == "function_call":
			call = row.Item
		case call == nil:
			return StepDetail{Output: strings.TrimSpace(row.Item.Text + session.Thought(*row.Item))}, nil
		case row.Source == "tool_output" && row.Item.CallID == call.CallID:
			return detailOf(*call, session.PlainOutput(row.Item.Output, row.Work), row.Change), nil
		}
	}
	if call == nil {
		return StepDetail{}, errNoStep
	}
	return detailOf(*call, "", nil), nil
}
