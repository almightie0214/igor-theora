package session

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/almightie0214/igor-theora/core/codex"
)

type Transcript struct {
	Head struct {
		ContractBytes int `json:"contract_bytes"`
		ToolBytes     int `json:"tool_bytes"`
		InputBytes    int `json:"input_bytes"`
	} `json:"head"`
	ContextTokens *int           `json:"context_tokens"`
	ContextWindow int            `json:"context_window"`
	MemoBytes     int            `json:"memo_bytes"`
	TailBytes     int            `json:"tail_bytes"`
	CompactedAt   string         `json:"compacted_at,omitempty"`
	CompactLimit  int            `json:"compact_limit"`
	Commands      []shellCommand `json:"commands"`
}

type itemSize struct{ id, bytes int }

type inspection struct {
	Transcript
	briefBytes, compact                         int
	assignmentBytes, contractBytes, reportBytes int
	acceptance                                  bool
	tail                                        []itemSize
	instructions                                map[int]int
	requested                                   map[string]int
	background                                  map[uint64]int
	polls                                       map[string]uint64
}

type inspectionRow struct {
	entry[json.RawMessage]
	Memo           bool
	Error          string
	CompactPercent int `json:"compact_percent"`
	Exchange       struct{ Usage codex.Usage }
}

// Each model response precedes its individual items, even after a failed call.
func inspectRows(ctx context.Context, path string, visit func(inspectionRow) error) error {
	failed := false
	for line, err := range transcriptLines(ctx, path) {
		if err != nil {
			return err
		}
		var row inspectionRow
		if err := json.Unmarshal(line, &row); err != nil {
			return err
		}
		if row.Source == "model_response" && !row.Memo {
			failed = row.Error != ""
		}
		if row.Source == "model" && failed {
			continue
		}
		if err := visit(row); err != nil {
			return err
		}
	}
	return nil
}

func ReadTranscript(ctx context.Context, path string, ended bool) (Transcript, error) {
	s := inspection{instructions: map[int]int{}, requested: map[string]int{}, background: map[uint64]int{}, polls: map[string]uint64{}}
	s.Commands = []shellCommand{}
	err := inspectRows(ctx, path, s.consume)
	for _, item := range s.tail {
		s.TailBytes += item.bytes
	}
	s.CompactLimit = compactLimit(s.ContextWindow, s.compact)
	if ended {
		for i := range s.Commands {
			c := &s.Commands[i]
			c.Cut = c.Exit == nil && c.NotRun == "" && c.Stopped == ""
		}
	}
	return s.Transcript, err
}

func (s *inspection) consume(row inspectionRow) error {
	if stage := row.Implementation; stage != nil {
		spec, err := json.Marshal(stage.Report)
		if err != nil {
			return err
		}
		s.Head.ContractBytes += len(stage.Contract) - s.contractBytes
		s.Head.ToolBytes += len(spec) - s.reportBytes
		s.Head.InputBytes += len(stage.Brief) - s.assignmentBytes
		s.acceptance = false
	}
	switch row.Source {
	case "session":
		var header sessionHeader
		if err := json.Unmarshal(row.Item, &header); err != nil {
			return err
		}
		s.acceptance = header.Acceptance
		return nil
	case "model_response":
		if !row.Memo && row.Error == "" {
			u := row.Exchange.Usage
			s.ContextTokens = nil
			if u.Known.Input || u.Input != 0 {
				s.ContextTokens = new(u.Input)
			}
		}
		return nil
	case "model_request":
		if !row.Memo {
			s.compact = row.CompactPercent
		}
		return nil
	case "window", "overflow_window":
		return json.Unmarshal(row.Item, &s.ContextWindow)
	case "instructions", "tool":
		return s.headerSize(row)
	case "task_brief", "project_instructions", "head", "model", "tool_output", "harness", "human", "status", "memory":
	default:
		return nil
	}
	return s.consumeItem(row)
}

func (s *inspection) consumeItem(row inspectionRow) error {
	var item codex.Item
	if err := json.Unmarshal(row.Item, &item); err != nil {
		return err
	}
	switch row.Source {
	case "task_brief":
		s.Head.InputBytes += len(item.Text) - s.briefBytes
		s.briefBytes = len(item.Text)
	case "project_instructions":
		s.Head.ContractBytes += len(item.Text)
	case "head":
		s.assignmentBytes = len(item.Text)
		s.Head.InputBytes += len(item.Text)
	case "memory":
		if row.Segment == nil {
			return errors.New("missing compaction data")
		}
		s.CompactedAt = row.At
		s.MemoBytes = len(item.Text)
		for _, d := range row.Segment.Instructions {
			if d.Status == "유효" {
				s.MemoBytes += s.instructions[d.ID]
			}
		}
		s.tail = slices.DeleteFunc(s.tail, func(t itemSize) bool { return t.id <= row.Segment.Last })
	default:
		s.shellItem(row.entry, item)
		if row.Source != "status" {
			s.tail = append(s.tail, itemSize{row.ID, len(row.Item) + len(row.Usage)})
			if row.Instruction != "" {
				s.instructions[row.ID] = len(item.Text) + len(item.Output)
			}
		}
	}
	return nil
}

func (s *inspection) headerSize(row inspectionRow) error {
	switch row.Source {
	case "instructions":
		var text string
		if err := json.Unmarshal(row.Item, &text); err != nil {
			return err
		}
		s.contractBytes = len(text)
		s.Head.ContractBytes += len(text)
		return nil
	case "tool":
		var tool struct{ Name string }
		if json.Unmarshal(row.Item, &tool) == nil && tool.Name == "report" {
			s.reportBytes = len(row.Item)
		}
		s.Head.ToolBytes += len(row.Item)
		return nil
	}
	return nil
}
