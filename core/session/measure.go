package session

import (
	"context"
	"encoding/json"
	"io"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

// Measurements contain no prompt, file path, command, tool payload or model text.
type requestMeasure struct {
	ID           int                  `json:"id"`
	Memo         bool                 `json:"memo,omitempty"`
	Failed       bool                 `json:"failed,omitempty"`
	Model        string               `json:"model"`
	Timing       codex.ResponseTiming `json:"timing"`
	Elapsed      *int64               `json:"duration_us"`
	Input        *int                 `json:"input_tokens"`
	Cached       *int                 `json:"cached_input_tokens"`
	Output       *int                 `json:"output_tokens"`
	Reasoning    *int                 `json:"reasoning_tokens"`
	MessageBytes int                  `json:"message_bytes"`
	Tools        []*callMeasure       `json:"tools,omitempty"`
}

type callMeasure struct {
	FileID    int          `json:"file_id,omitempty"`
	FirstLine int          `json:"first_line,omitempty"`
	LastLine  int          `json:"last_line,omitempty"`
	Name      string       `json:"name"`
	Timing    *toolTiming  `json:"timing,omitempty"`
	Elapsed   *int64       `json:"duration_us"`
	Arguments int          `json:"argument_bytes"`
	Output    *int         `json:"result_bytes"`
	Edit      *editMeasure `json:"edit,omitempty"`
}

type editMeasure struct {
	Old    int `json:"old_bytes"`
	New    int `json:"new_bytes"`
	Ranges int `json:"patch_ranges"`
}

func editSizes(raw string) *editMeasure {
	var a struct {
		Old, New, Content string
		Edits             []struct{ Old, New string }
		Patch             []lineChange
	}
	if json.Unmarshal([]byte(raw), &a) != nil {
		return nil
	}
	m := editMeasure{Old: len(a.Old), New: len(a.New) + len(a.Content), Ranges: len(a.Patch)}
	for _, e := range a.Edits {
		m.Old += len(e.Old)
		m.New += len(e.New)
	}
	for _, e := range a.Patch {
		m.New += len(e.New)
	}
	return &m
}

func elapsedMicros(start, end time.Time) *int64 {
	if start.IsZero() || end.Before(start) {
		return nil
	}
	return new(end.Sub(start).Microseconds())
}

func measureResponse(row transcriptRow, calls map[string]*callMeasure) (requestMeasure, error) {
	var r codex.Response
	if err := json.Unmarshal(row.Exchange, &r); err != nil {
		return requestMeasure{}, err
	}
	m := requestMeasure{ID: row.ID, Memo: row.Memo, Failed: row.Error != "" || r.Status == "failed", Model: r.Model,
		Timing: r.Timing, Elapsed: elapsedMicros(r.Timing.Start, r.Timing.End), Reasoning: r.ReasoningTokens}
	if r.Usage.Known.Input {
		m.Input = &r.Usage.Input
	}
	if r.Usage.Known.Output {
		m.Output = &r.Usage.Output
	}
	if r.Usage.Known.CachedInput {
		m.Cached = &r.Usage.CachedInput
	}
	for _, item := range r.Items {
		switch item.Kind {
		case "message":
			m.MessageBytes += len(item.Text)
		case "function_call":
			v := &callMeasure{Name: item.Name, Arguments: len(item.Arguments)}
			if item.Name == "edit" || item.Name == "write" {
				v.Edit = editSizes(item.Arguments)
			}
			m.Tools = append(m.Tools, v)
			if !row.Memo && !m.Failed {
				calls[item.CallID] = v
			}
		}
	}
	return m, nil
}

// Correlate successful file operations within one transcript without exporting paths.
func (v *callMeasure) observeOutput(row transcriptRow, output string, files map[string]int) {
	v.Output = new(len(output))
	v.Timing = row.Timing
	if t := row.Timing; t != nil {
		v.Elapsed = elapsedMicros(t.Start, t.End)
	}
	w := row.Work
	if w == nil || w.Path == "" || (w.Action != "read" && w.Action != "changed") {
		return
	}
	if files[w.Path] == 0 {
		files[w.Path] = len(files) + 1
	}
	v.FileID = files[w.Path]
	v.FirstLine, v.LastLine = w.FirstLine, w.LastLine
}

// Measure joins tool outputs to model responses by call id. A memo can arrive
// between a tool call and its output, and an interrupted tool may have no timing.
func Measure(ctx context.Context, path string, out io.Writer) error {
	results := []requestMeasure{}
	calls := make(map[string]*callMeasure)
	files := make(map[string]int)
	for line, err := range transcriptLines(ctx, path) {
		if err != nil {
			return err
		}
		var row transcriptRow
		if err := json.Unmarshal(line, &row); err != nil {
			return err
		}
		switch row.Source {
		case "model_response":
			if !row.Memo {
				clear(calls)
			}
			m, err := measureResponse(row, calls)
			if err != nil {
				return err
			}
			results = append(results, m)
		case "tool_output":
			var item codex.Item
			if err := json.Unmarshal(row.Item, &item); err != nil {
				return err
			}
			if v := calls[item.CallID]; v != nil {
				v.observeOutput(row, item.Output, files)
				delete(calls, item.CallID)
			}
		}
	}
	return json.NewEncoder(out).Encode(results)
}
