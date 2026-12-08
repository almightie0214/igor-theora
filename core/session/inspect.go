package session

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

type Transcript struct {
	Head struct {
		ContractBytes int `json:"contract_bytes"`
		ToolBytes     int `json:"tool_bytes"`
		ToolCount     int `json:"tool_count"`
		InputBytes    int `json:"input_bytes"`
	} `json:"head"`
	Segments []transcriptSegment `json:"segments"`
	Tail     []tailItem          `json:"tail"`
	Commands []shellCommand      `json:"commands"`
}

type transcriptSegment struct {
	First      int      `json:"first_id"`
	Last       int      `json:"last_id"`
	RecordedAt *string  `json:"recorded_at"`
	Changed    []string `json:"changed_files"`
	Reads      int      `json:"read_files"`
	Commands   int      `json:"commands"`
	Failed     int      `json:"failed"`
	Stopped    int      `json:"stopped"`
	Memo       workMemo `json:"memo"`
	Dropped    []int    `json:"dropped_ids"`
	MemoError  string   `json:"memo_error,omitempty"`
}
type tailItem struct {
	ID      int    `json:"id"`
	Kind    string `json:"kind"`
	Summary string `json:"summary"`
}

type inspection struct {
	Transcript
	taskBriefSeen bool
	failed        bool
	work          []WorkFact
	requested     map[string]int
	background    map[uint64]int
	polls         map[string]uint64
}

// ReadTranscript reads complete JSONL records, retaining only console facts.
func ReadTranscript(ctx context.Context, path string) (Transcript, error) {
	s := inspection{requested: map[string]int{}, background: map[uint64]int{}, polls: map[string]uint64{}}
	s.Tail = []tailItem{}
	s.Commands = []shellCommand{}
	s.Segments = []transcriptSegment{}
	for line, err := range transcriptLines(ctx, path) {
		if err != nil {
			return Transcript{}, err
		}
		if err := s.line(line); err != nil {
			return Transcript{}, err
		}
	}
	return s.Transcript, nil
}

func (s *inspection) line(line []byte) error {
	var row struct {
		entry[json.RawMessage]
		Memo  bool
		Error string
	}
	if err := json.Unmarshal(line, &row); err != nil {
		return err
	}
	if row.Source == "model_response" {
		if !row.Memo {
			s.failed = row.Error != ""
		}
	} else if err := s.consume(row.entry); err != nil {
		return err
	}
	return nil
}

func (s *inspection) consume(row entry[json.RawMessage]) error {
	switch row.Source {
	case "instructions":
		var v string
		if err := json.Unmarshal(row.Item, &v); err != nil {
			return err
		}
		s.Head.ContractBytes = len(v)
		return nil
	case "tool":
		s.Head.ToolCount++
		s.Head.ToolBytes += len(row.Item)
		return nil
	case "memory":
		if row.Segment == nil {
			return errors.New("missing compaction data")
		}
		s.segment(*row.Segment)
		return nil
	case "head", "task_brief", "model", "tool_output", "harness", "human", "status":
	default:
		return nil
	}
	return s.consumeItem(row)
}
func (s *inspection) consumeItem(row entry[json.RawMessage]) error {
	var item codex.Item
	if err := json.Unmarshal(row.Item, &item); err != nil {
		return err
	}
	switch row.Source {
	case "task_brief":
		if s.taskBriefSeen {
			s.Tail = append(s.Tail, tailItem{row.ID, "message", "변경한 Task 명세"})
			return nil
		}
		s.taskBriefSeen = true
		fallthrough
	case "head":
		s.Head.InputBytes += len(item.Text)
	default:
		if row.Source == "model" && s.failed {
			return nil
		}
		s.shellItem(row, item)
		if row.Work != nil {
			s.work = append(s.work, *row.Work)
		}
		if row.Source != "status" {
			v := cmp.Or(item.Name, item.Text, item.Output, item.Kind)
			first, _, _ := strings.Cut(v, "\n")
			for i := range first {
				if i >= 240 {
					first = first[:i] + "…"
					break
				}
			}
			s.Tail = append(s.Tail, tailItem{row.ID, item.Kind, strings.Clone(first)})
		}
	}
	return nil
}

func (s *inspection) segment(seg segment) {
	v := transcriptSegment{Changed: []string{}, First: seg.First, Last: seg.Last, Memo: seg.Note, MemoError: seg.MemoError, Dropped: seg.Dropped}
	var facts []WorkFact
	for _, f := range s.work {
		if (f.Item >= seg.First && f.Item <= seg.Last) || slices.Contains(seg.BackgroundIDs, f.Item) {
			facts = append(facts, f)
		}
	}
	v.summarize(facts)
	s.Segments = append(s.Segments, v)
	s.Tail = slices.DeleteFunc(s.Tail, func(t tailItem) bool { return t.ID <= seg.Last })
	s.work = slices.DeleteFunc(s.work, func(f WorkFact) bool { return f.Item <= seg.Last && f.Background == 0 })
}
func (v *transcriptSegment) summarize(facts []WorkFact) {
	read := map[string]bool{}
	// A poll or completion supersedes the earlier state of a background command.
	last := map[uint64]int{}
	for _, f := range facts {
		if f.Background != 0 {
			last[f.Background] = f.Item
		}
	}
	for _, f := range facts {
		if f.Background != 0 && last[f.Background] != f.Item {
			continue
		}
		switch f.Action {
		case "read":
			read[f.Path] = true
		case "changed":
			if !slices.Contains(v.Changed, f.Path) {
				v.Changed = append(v.Changed, f.Path)
			}
		case "shell":
			v.Commands++
			if f.Stopped != "" {
				v.Stopped++
			} else if f.Error != "" || (f.Exit != nil && *f.Exit != 0) {
				v.Failed++
			}
		}
	}
	v.Reads = len(read)
}
