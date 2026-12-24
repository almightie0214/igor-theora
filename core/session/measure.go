package session

import (
	"context"
	"encoding/json"
	"io"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

// RequestMeasure is one answer of a model with the calls it made. Its JSON has no prompt, file path, command, tool
// payload or model text.
type RequestMeasure struct {
	Provider     string               `json:"-"`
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
	Tools        []*CallMeasure       `json:"tools,omitempty"`
}

type CallMeasure struct {
	Call      codex.Item   `json:"-"`
	Exit      *int         `json:"-"`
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

func measureResponse(row transcriptRow, calls map[string]*CallMeasure) (RequestMeasure, error) {
	var r codex.Response
	if err := json.Unmarshal(row.Exchange, &r); err != nil {
		return RequestMeasure{}, err
	}
	m := RequestMeasure{Provider: r.Provider, ID: row.ID, Memo: row.Memo, Failed: row.Error != "" || r.Status == "failed", Model: r.Model,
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
			v := measureCall(item)
			m.Tools = append(m.Tools, v)
			if !row.Memo && !m.Failed {
				calls[item.CallID] = v
			}
		}
	}
	return m, nil
}

func measureCall(item codex.Item) *CallMeasure {
	v := &CallMeasure{Call: item, Name: item.Name, Arguments: len(item.Arguments)}
	if item.Name == "edit" || item.Name == "write" {
		v.Edit = editSizes(item.Arguments)
	}
	return v
}

// Correlate successful file operations within one transcript without exporting paths.
func (v *CallMeasure) observeOutput(row transcriptRow, output string, files map[string]int) {
	v.Output = new(len(output))
	v.Timing = row.Timing
	if t := row.Timing; t != nil {
		v.Elapsed = elapsedMicros(t.Start, t.End)
	}
	w := row.Work
	if w != nil {
		v.Exit = w.Exit
	}
	if w == nil || w.Path == "" || (w.Action != "read" && w.Action != "changed") {
		return
	}
	if files[w.Path] == 0 {
		files[w.Path] = len(files) + 1
	}
	v.FileID = files[w.Path]
	v.FirstLine, v.LastLine = w.FirstLine, w.LastLine
}

// Measure writes what Measurements reads.
func Measure(ctx context.Context, path string, out io.Writer) error {
	results, err := Measurements(ctx, path)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(results)
}

// Measurements joins tool outputs to model responses by call id. A memo can arrive
// between a tool call and its output, and an interrupted tool may have no timing.
// The calls of an agent CLI come before the answer they belong to; those whose answer never came stand in one of their own.
func Measurements(ctx context.Context, path string) ([]RequestMeasure, error) {
	m := measuring{results: []RequestMeasure{}, calls: make(map[string]*CallMeasure), files: make(map[string]int)}
	for line, err := range transcriptLines(ctx, path) {
		if err != nil {
			return nil, err
		}
		// Requests are nearly all of the file, and nothing of them is measured.
		source := rowSource(line)
		if source != "model_response" && source != "agent_call" && source != "tool_output" {
			continue
		}
		var row transcriptRow
		if err := json.Unmarshal(line, &row); err != nil {
			return nil, err
		}
		if err := m.take(row); err != nil {
			return nil, err
		}
	}
	if len(m.agent) > 0 {
		m.results = append(m.results, RequestMeasure{Tools: m.agent})
	}
	return m.results, nil
}

type measuring struct {
	results []RequestMeasure
	calls   map[string]*CallMeasure
	agent   []*CallMeasure // calls of the turn an agent CLI is in
	files   map[string]int
}

func (m *measuring) take(row transcriptRow) error {
	if row.Source == "model_response" {
		if !row.Memo {
			clear(m.calls)
		}
		answer, err := measureResponse(row, m.calls)
		if err != nil {
			return err
		}
		if !row.Memo {
			answer.Tools, m.agent = append(m.agent, answer.Tools...), nil
		}
		m.results = append(m.results, answer)
		return nil
	}
	var item codex.Item
	if err := json.Unmarshal(row.Item, &item); err != nil {
		return err
	}
	if row.Source == "agent_call" {
		v := measureCall(item)
		m.agent, m.calls[item.CallID] = append(m.agent, v), v
	} else if v := m.calls[item.CallID]; v != nil {
		v.observeOutput(row, item.Output, m.files)
		delete(m.calls, item.CallID)
	}
	return nil
}
