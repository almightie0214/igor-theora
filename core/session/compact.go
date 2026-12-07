package session

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

const memoPercent = 75
const mergePercent = 30

type conversation struct {
	Session
	mcpServers           []*mcpServer
	cancel               context.CancelCauseFunc
	builtins             []tool
	head, sent           codex.Request
	memory, tail, images []codex.Item
	ids                  []int
	recent, idle         int
	waiting, interrupted bool
	pin, lastReply       codex.Destination
	input, window        int
	log                  transcript
	work                 *WorkFact
	background           map[uint64]WorkFact
	backgroundIDs        map[uint64]uint64 // Transcript ID to worker ID; zero means a previous worker.
	toolImage            *codex.Item
	replaced, prepared   bool // Work already committed before an interrupted request.
	pending              *memoJob
	segments             []segment
	started              time.Time
	usage, priorUsage    usageTotal
}

type Compaction struct {
	InputTokens  int      `json:"input_tokens"`
	SegmentBytes int      `json:"segment_bytes"`
	First        int      `json:"first_id"`
	Last         int      `json:"last_id"`
	Prefetched   bool     `json:"prefetched"`
	Waited       bool     `json:"waited"`
	Dropped      []int    `json:"dropped_ids,omitempty"`
	Empty        []string `json:"empty_fields,omitempty"`
	MemoError    string   `json:"memo_error,omitempty"`
	Merged       bool     `json:"merged"`
}

type segment struct {
	First, Last   int
	MemoIDs       []int
	BackgroundIDs []int
	// IDs that existed in the request when this memo was solicited.
	MaxID int
}

func (s *conversation) limit() int { return s.window/100*s.Compact + s.window%100*s.Compact/100 }

func (s *conversation) prepare(ctx context.Context) error {
	if s.Role == "reader" {
		return s.log.err
	}
	s.archiveReadyMemo()
	if s.log.err != nil {
		return s.log.err
	}
	if s.window != 0 {
		limit := s.limit()
		if err := s.compactTail(ctx, limit); err != nil {
			return err
		}
		if s.input <= limit && float64(s.input) >= float64(limit)*memoPercent/100 && s.pending == nil && len(s.tail) > 0 {
			s.pending = s.startMemo(ctx, len(s.tail))
		}
	}
	s.replaced, s.prepared = false, false
	return s.log.err
}

func (s *conversation) compactTail(ctx context.Context, limit int) error {
	if s.prepared {
		return nil
	}
	if !s.replaced && s.input > limit {
		if err := s.replace(ctx); err != nil {
			return err
		}
	}
	if len(s.memory) > 1 && s.shouldMerge() {
		e := Compaction{InputTokens: s.input, Merged: true}
		item, err := s.render(s.segments, &e)
		if err != nil {
			return err
		}
		s.log.add("memory", item, nil)
		s.memory = []codex.Item{item}
		s.record(Event{Compaction: &e})
	}
	return s.log.err
}

func (s *conversation) shouldMerge() bool {
	threshold := float64(s.window) * mergePercent / 100
	// Memory is part of the last request, so its share never exceeds the whole
	// input: below the threshold there is nothing to measure.
	if float64(s.input) <= threshold {
		return false
	}
	// Tokens per byte come from the last request the provider measured.
	memory, _ := json.Marshal(s.memory)
	whole, _ := json.Marshal(s.sent)
	return float64(s.input)*float64(len(memory))/float64(len(whole)) > threshold
}

func (s *conversation) replace(ctx context.Context) error {
	cut := s.recent
	e := Compaction{InputTokens: s.input}
	var seg segment
	if job := s.pending; job != nil {
		select {
		case <-job.ready:
		default:
			e.Waited = true
		}
		seg = s.collectPending()
		if job.err == nil {
			cut = job.cut
			e.Prefetched = true
		} else {
			e.MemoError = job.err.Error()
		}
	}
	if cut == 0 || s.input <= s.limit() {
		return nil
	}
	if !e.Prefetched {
		e.Waited = true
		job := s.startMemo(ctx, cut)
		s.pending = job
		seg = s.collectPending()
		if job.err != nil {
			e.MemoError = job.err.Error()
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.input <= s.limit() {
		return nil
	}
	seg.First, seg.Last = s.ids[0], s.ids[cut-1]
	for _, f := range s.backgroundFacts() {
		seg.BackgroundIDs = append(seg.BackgroundIDs, f.Item)
	}
	item, err := s.render([]segment{seg}, &e)
	if err != nil {
		return err
	}
	s.log.writeEntry(entry[any]{Source: "memory", Item: item, Segment: &seg})
	s.segments = append(s.segments, seg)
	s.memory = append(s.memory, item)
	s.tail = slices.Clone(s.tail[cut:])
	s.ids = slices.Clone(s.ids[cut:])
	s.recent = max(0, s.recent-cut)
	s.record(Event{Compaction: &e})
	return s.log.err
}
