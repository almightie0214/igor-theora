package session

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

type sessionHeader struct {
	RunID, Role string
	Acceptance  bool
	Started     time.Time
}

func (s *conversation) open(mcpWarnings string) error {
	flags := os.O_RDWR
	if !s.Resume {
		var err error
		s.builtins, err = s.Tools.forRole(s.Role)
		if err != nil {
			return err
		}
		flags |= os.O_CREATE | os.O_EXCL
	}
	f, err := os.OpenFile(s.Transcript, flags, 0600)
	if err != nil {
		return err
	}
	s.log = transcript{file: f, ends: []int64{0}}
	s.background = make(map[uint64]WorkFact)
	s.backgroundIDs = make(map[uint64]uint64)
	if s.Resume {
		err = s.restore()
		if err == nil && mcpWarnings != "" {
			s.appendItem("harness", message(mcpWarnings), nil)
			err = s.log.err
		}
	} else {
		if mcpWarnings != "" {
			s.Brief += "\n" + mcpWarnings
		}
		s.started = time.Now()
		s.head = s.initialRequest()
		s.log.add("instructions", s.head.Instructions, nil)
		for _, tool := range s.head.Tools {
			s.log.add("tool", tool, nil)
		}
		for _, item := range s.head.Items {
			s.log.add("head", item, nil)
		}
		s.log.add("session", sessionHeader{s.head.RunID, s.Role, s.Tools.Acceptance, s.started}, nil)
		err = s.log.err
	}
	if err != nil {
		return errors.Join(err, f.Close())
	}
	return nil
}

type transcriptRow = exchangeRow[json.RawMessage]

type replay struct {
	*conversation
	remaining []codex.Item // Items in the response envelope still awaiting numbered rows.
	calls     []codex.Item
	nudge     bool
	response  codex.Response
}

func (s *conversation) restore() error {
	r := replay{conversation: s}
	reader := bufio.NewReader(s.log.file)
	var end int64
	for {
		line, err := reader.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			if len(line) == 0 {
				break
			}
			if !json.Valid(line) {
				if err := s.log.file.Truncate(end); err != nil {
					return err
				}
				if _, err := s.log.file.Seek(end, io.SeekStart); err != nil {
					return err
				}
				break
			}
			// The record is complete and only its terminating newline was lost.
			_, err = s.log.file.WriteString("\n")
			line = append(line, '\n')
		}
		if err != nil {
			return err
		}
		var row transcriptRow
		if err := json.Unmarshal(line, &row); err != nil {
			return fmt.Errorf("transcript line %d: %w", len(s.log.ends), err)
		}
		if row.ID != len(s.log.ends) {
			return fmt.Errorf("unexpected transcript id %d at line %d", row.ID, len(s.log.ends))
		}
		end += int64(len(line))
		s.log.ends = append(s.log.ends, end)
		if err := r.read(row); err != nil {
			return fmt.Errorf("transcript line %d: %w", row.ID, err)
		}
	}
	if s.head.RunID == "" {
		return errors.New("transcript has no complete session header")
	}
	r.finish()
	return s.log.err
}

func (r *replay) read(row transcriptRow) error {
	if row.Work != nil && row.Work.Background != 0 {
		r.backgroundIDs[row.Work.Background] = 0
	}
	switch row.Source {
	case "instructions":
		return json.Unmarshal(row.Item, &r.head.Instructions)
	case "tool":
		var tool codex.ToolSpec
		if err := json.Unmarshal(row.Item, &tool); err != nil {
			return err
		}
		r.head.Tools = append(r.head.Tools, tool)
	case "session":
		return r.bind(row.Item)
	case "model_request":
		if !row.Memo {
			r.waiting = false
			r.sent = r.request()
			r.prepared = true
			r.nudge = false
			r.calls = nil
		}
	case "model_response":
		return r.beginResponse(row)
	case "window":
		return json.Unmarshal(row.Item, &r.window)
	case "overflow_window":
		if err := json.Unmarshal(row.Item, &r.window); err != nil {
			return err
		}
		r.pin = destination(r.response)
		r.input = max(r.input, r.response.Usage.Input, r.window)
		r.prepared, r.replaced = false, false
	case "turn_end":
		r.waiting = true
	case "status", "memo_request", "memo_response":
		// These are available to recall but do not enter the live tail.
	default:
		return r.readItem(row)
	}
	return nil
}

func (r *replay) bind(data json.RawMessage) error {
	var h sessionHeader
	if err := json.Unmarshal(data, &h); err != nil {
		return err
	}
	if h.Role != r.Role {
		return fmt.Errorf("transcript role %q differs from session role %q", h.Role, r.Role)
	}
	r.head.RunID, r.Tools.Acceptance = h.RunID, h.Acceptance
	r.started = h.Started
	if r.Role == "assistant" {
		var err error
		r.builtins, err = r.Tools.forRole(r.Role)
		if err != nil {
			return err
		}
		r.head.Tools = r.toolSpecs()
		if r.Contract != "" {
			r.head.Instructions = r.Contract
		}
		return nil
	}
	callbacks := r.Tools.Harness
	r.Tools.Harness = nil
	var err error
	r.builtins, err = r.Tools.forRole(r.Role)
	if err != nil {
		return err
	}
	for _, spec := range r.head.Tools {
		if slices.ContainsFunc(r.builtins, func(t tool) bool { return t.name == spec.Name }) {
			continue
		}
		i := slices.IndexFunc(callbacks, func(h HarnessTool) bool { return h.Name == spec.Name && h.Run != nil })
		if i >= 0 {
			r.Tools.Harness = append(r.Tools.Harness, HarnessTool{ToolSpec: spec, Run: callbacks[i].Run})
		}
	}
	return nil
}

func destination(resp codex.Response) codex.Destination {
	return codex.Destination{Provider: resp.Provider, Model: resp.Model, Account: resp.Account}
}

func (r *replay) beginResponse(row transcriptRow) error {
	var resp codex.Response
	if err := json.Unmarshal(row.Exchange, &resp); err != nil {
		return err
	}
	r.priorUsage.observe(resp, row.Error != "")
	if row.Memo {
		return nil
	}
	r.response = resp
	if row.Error != "" {
		return nil
	}
	r.remaining = r.response.Items
	r.acceptResponse(r.response)
	r.prepared, r.replaced = false, false
	r.idle++
	for i, item := range r.remaining {
		switch item.Kind {
		case "reasoning":
			r.remaining[i].ReasoningAccount = row.ReasoningAccounts[i]
		case "function_call":
			r.calls = append(r.calls, item)
			r.idle = 0
		}
	}
	if r.Role == "assistant" {
		r.waiting = len(r.calls) == 0
		r.idle = 0
	} else {
		r.nudge = r.idle > 0 && r.idle < noProgressLimit
	}
	return nil
}

func (r *replay) readItem(row transcriptRow) error {
	var item codex.Item
	if err := json.Unmarshal(row.Item, &item); err != nil {
		return err
	}
	switch row.Source {
	case "head":
		r.head.Items = append(r.head.Items, item)
		return nil
	case "memory":
		return r.restoreMemory(item, row.Segment)
	case "model":
		if len(r.remaining) == 0 {
			return nil // Items from a failed provider exchange are archived only.
		}
		item, r.remaining = r.remaining[0], r.remaining[1:]
		r.publishText(row.ID, item)
	case "tool_output":
		i := slices.IndexFunc(r.calls, func(c codex.Item) bool { return c.CallID == item.CallID })
		if i < 0 {
			return fmt.Errorf("output without call %q", item.CallID)
		}
		item.Name = r.calls[i].Name
		item = withUsage(item, row.Usage)
		r.calls = slices.Delete(r.calls, i, i+1)
		if row.Image != nil {
			r.images = append(r.images, *row.Image)
		}
	case "harness":
		r.nudge = false
		if len(item.Images) > 0 && len(r.images) > 0 {
			r.images = r.images[1:]
		}
	case "human", "coordinator":
		r.waiting = false
	default:
		return fmt.Errorf("unknown transcript source %q", row.Source)
	}
	r.tail = append(r.tail, item)
	r.ids = append(r.ids, row.ID)
	return nil
}

func (r *replay) restoreMemory(item codex.Item, seg *segment) error {
	r.replaced = true
	if seg == nil {
		r.memory = []codex.Item{item}
		return nil
	}
	last, ok := slices.BinarySearch(r.ids, seg.Last)
	if !ok || r.ids[0] != seg.First {
		return errors.New("memory range does not match the live tail")
	}
	cut := last + 1
	r.tail, r.ids = slices.Clone(r.tail[cut:]), slices.Clone(r.ids[cut:])
	r.recent = max(0, r.recent-cut)
	r.memory = append(r.memory, item)
	r.segments = append(r.segments, *seg)
	return nil
}

func (r *replay) finish() {
	for _, item := range r.remaining {
		r.appendItem("model", item, nil)
		r.publishText(r.ids[len(r.ids)-1], item)
	}
	for _, call := range r.calls {
		out := codex.Item{Kind: "function_call_output", Name: call.Name, CallID: call.CallID,
			Output: "error: 하네스가 다시 시작되어 이 호출의 결과를 알 수 없다. 필요하면 다시 부른다."}
		r.appendItem("tool_output", out, nil)
		r.record(Event{Item: &out})
	}
	for _, item := range r.images {
		r.appendItem("harness", item, nil)
	}
	r.images = nil
	if r.nudge {
		r.appendItem("harness", message(continuePrompt), nil)
	}
}

func (s *conversation) setWindow(size int) {
	if s.window != size {
		s.log.add("window", size, nil)
		s.window = size
	}
}
