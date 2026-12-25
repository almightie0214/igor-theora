package session

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

// Row is one record of a transcript, with what the session told by an Event when it happened.
type Row struct {
	Event
	Source string
	At     time.Time
	End    int64 // where the next record begins
}

// readRows are the records a person reads of a session. Of a request only its place counts, for requests are nearly all of a file.
var readRows = []string{"model_request", "model_response", "head", "human", "harness", "model", "agent_words", "agent_call", "tool_output", "memory"}

// Rows reads what a person reads of a transcript from a byte offset on, where a record must begin. What came with a failed answer is left out.
func Rows(ctx context.Context, path string, from int64) iter.Seq2[Row, error] {
	return func(yield func(Row, error) bool) {
		failed, at := false, from
		for line, err := range linesFrom(ctx, path, from) {
			if err != nil {
				yield(Row{}, err)
				return
			}
			if line[len(line)-1] != '\n' {
				return // It is still being written.
			}
			row := Row{Event: Event{Offset: at}, Source: rowSource(line)}
			at += int64(len(line))
			row.End = at
			if !slices.Contains(readRows, row.Source) {
				continue
			}
			if row.Source != "model_request" {
				err = row.fill(line)
			}
			if row.Response != nil && !row.Memo {
				failed = row.Err != nil
			}
			if row.Source == "model" && failed {
				continue
			}
			if !yield(row, err) || err != nil {
				return
			}
		}
	}
}

func (r *Row) fill(line []byte) error {
	var row struct {
		entry[codex.Item]
		At       time.Time `json:"at"`
		Exchange *codex.Response
		Memo     bool
		Error    string
	}
	if err := json.Unmarshal(line, &row); err != nil {
		return err
	}
	r.At, r.Memo, r.Timing, r.Work, r.Change, r.Interrupted = row.At, row.Memo, row.Timing, row.Work, row.Change, row.Cut
	if row.Error != "" {
		r.Err = errors.New(row.Error)
	}
	if r.Source == "model_response" {
		r.Response = row.Exchange
		return nil
	}
	r.Item = &row.Item
	if row.Segment != nil {
		r.Compaction = &Compaction{InputTokens: row.Segment.InputTokens, First: row.Segment.First, Last: row.Segment.Last}
	}
	return nil
}

// Thought is the summary a model gave of its thinking, or empty when it gave none.
func Thought(item codex.Item) string {
	var v struct {
		Thinking string
		Summary  []struct{ Text string }
	}
	if json.Unmarshal(item.Raw, &v) != nil {
		return ""
	}
	parts := []string{v.Thinking}
	for _, part := range v.Summary {
		parts = append(parts, part.Text)
	}
	return strings.TrimSpace(strings.Join(parts, "\n\n"))
}
