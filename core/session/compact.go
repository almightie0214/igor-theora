package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/almightie0214/igor-theora/core/agentcli"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/linediff"
	"github.com/almightie0214/igor-theora/core/provider"
)

const memoPercent = 75

type conversation struct {
	Session
	languageChanged            func() bool
	endChecked                 bool // BeforeTurnEnd already ran in this assistant turn
	codexSession               agentcli.CodexSession
	external, externalRevision string
	externalTail               int
	cliEnd                     Result
	refusals                   cliRefusals
	reviewPatches              []reviewPatch
	lastReviewTurn             string
	reviewStart                int // Transcript id of the evidence for the current review.
	replayedReview             *Report
	mcpServers                 []*mcpServer
	builtins                   []tool
	head                       codex.Request
	memory, tail               []codex.Item
	media                      []codex.Item // pictures and PDFs of finished tools, which follow the outputs of their batch
	ids                        []int
	recent, idle               int
	waiting, interrupted       bool
	hurry                      hurry
	anew                       func()  // has the request at hand made again from the record
	written                    written // of the answer that is streaming
	pin, lastReply             codex.Destination
	route                      codex.Route
	input, window              int
	log                        transcript
	work                       *WorkFact
	background                 map[uint64]WorkFact
	completed                  map[uint64]ToolResult // Terminal status only, after automatic delivery.
	backgroundIDs              map[uint64]uint64     // Transcript ID to worker ID; zero means a previous worker.
	toolMedia                  *codex.Item           // those of the running tool
	change                     *linediff.Change      // what the running file tool changed
	prepared                   bool                  // The interrupted request had already compacted what it could.
	pending                    *memoJob
	compacted                  segment
	incoming                   []instruction
	started                    time.Time
	usage, priorUsage          usageTotal
}

type Compaction struct {
	InputTokens  int    `json:"input_tokens"`
	SegmentBytes int    `json:"segment_bytes"`
	First        int    `json:"first_id"`
	Last         int    `json:"last_id"`
	Prefetched   bool   `json:"prefetched"`
	Waited       bool   `json:"waited"`
	Dropped      []int  `json:"dropped_ids,omitempty"`
	MemoError    string `json:"memo_error,omitempty"`
}

// ContextSize is what the last request took in, what its model can take, and where Theora compacts. It is zero when
// that is not known: after a compaction, and with an agent that keeps the conversation itself.
type ContextSize struct {
	Tokens int `json:"tokens"`
	Window int `json:"window"`
	Limit  int `json:"limit"`
	// CachedUntil is when the provider forgets it, and the next request pays for all of it again. Unset when not known.
	CachedUntil time.Time `json:"cached_until,omitzero"`
}

type segment struct {
	First, Last              int
	InputTokens              int // of the last request before it
	Note                     Memo
	Instructions             []instruction
	Index                    []historySection
	HistoryStart, HistoryEnd int64
	BackgroundIDs            []int
	Dropped                  []int
	MemoError                string
}

func compactLimit(window, percent int) int { return window/100*percent + window%100*percent/100 }
func (s *conversation) limit() int         { return compactLimit(s.window, s.Compact) }

func (s *conversation) contextSize() {
	if s.Role != "assistant" {
		return
	}
	size := ContextSize{Tokens: s.input, Window: s.window, Limit: s.limit()}
	if kept := provider.CacheKept(s.pin.Provider, s.pin.Model); kept > 0 {
		size.CachedUntil = time.Now().Add(kept).UTC()
	}
	if s.external != "" || s.input == 0 || s.window == 0 {
		size = ContextSize{}
	}
	s.record(Event{Context: &size})
}

func (s *conversation) prepare(ctx context.Context) error {
	if s.Role == "reader" {
		return s.log.err
	}
	s.archiveReadyMemo()
	if s.log.err != nil {
		return s.log.err
	}
	if s.window != 0 && s.external == "" {
		limit := s.limit()
		if !s.prepared {
			asked, keep := false, ""
			if s.CompactAsked != nil {
				asked, keep = s.CompactAsked()
			}
			if err := s.replace(ctx, asked, keep); err != nil {
				return err
			}
		}
		if s.input <= limit && float64(s.input) >= float64(limit)*memoPercent/100 && s.pending == nil && len(s.tail) > 0 {
			s.pending = s.startMemo(ctx, len(s.tail), "")
		}
	}
	s.prepared = false
	return s.log.err
}

// compactIdle compacts the finished turns while the assistant waits for the person, who may stop it.
func (s *conversation) compactIdle(ctx context.Context, keep string) error {
	if s.window == 0 || s.external != "" {
		return nil
	}
	stopped, err := s.interruptible(ctx, func(ctx context.Context) error { return s.replace(ctx, true, keep) })
	if stopped {
		return s.log.err
	}
	return err
}

// On explicit overflow, fold completed turns or earlier tool exchanges while
// retaining the current task. A review never needs a new conversation ID.
func (s *conversation) compactReview(ctx context.Context, cause error) error {
	start, _ := slices.BinarySearch(s.ids, s.reviewStart)
	if start > 0 {
		// Everything before this turn can be folded as a complete exchange.
		s.recent = start
	}
	if s.recent == 0 {
		return lang.Errorf("리뷰 자료가 모델의 컨텍스트 창을 넘습니다: %w", cause)
	}
	s.input = max(s.input, s.limit()+1)
	return s.replace(ctx, false, "")
}

// compacting tells a person who watches the conversation why it waits. A Task keeps only the compaction itself.
func (s *conversation) compacting() {
	if s.Role == "assistant" {
		s.record(Event{Compacting: true})
	}
}

// replace puts notes in the place of the messages before the last response, once they take too much or the person asked,
// who may have said what the notes are to keep.
func (s *conversation) replace(ctx context.Context, asked bool, keep string) error {
	due := func() bool { return asked || s.input > s.limit() } // Waiting for notes may find a larger window.
	if !due() {
		return nil
	}
	cut := s.recent
	e := Compaction{InputTokens: s.input}
	var note *memo
	var failure error
	if job := s.pending; job != nil {
		select {
		case <-job.ready:
		default:
			e.Waited = true
			s.compacting()
		}
		s.collectPending()
		if note, failure = job.note, job.err; failure == nil && keep == "" { // Else these know nothing of the wish.
			cut, e.Prefetched = job.cut, true
		}
	}
	if cut == 0 || !due() {
		return nil
	}
	if !e.Prefetched {
		e.Waited = true
		s.compacting()
		job := s.startMemo(ctx, cut, keep)
		s.pending = job
		s.collectPending()
		note, failure = job.note, job.err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !due() {
		return nil
	}
	if failure != nil {
		// Nothing has to go before the next request, or at all while it fits, so without the notes it stays.
		if s.waiting || s.input <= s.limit() {
			s.record(Event{Compaction: &e, Err: failure})
			return s.log.err
		}
		// No account could answer that request either.
		if errors.Is(failure, provider.ErrAllBlocked) {
			return failure
		}
		e.MemoError = failure.Error()
	}
	return s.commitMemory(cut, note, keep, &e)
}

func (s *conversation) commitMemory(cut int, note *memo, keep string, e *Compaction) error {
	seg := segment{First: s.ids[0], Last: s.ids[cut-1], InputTokens: e.InputTokens, Note: s.compacted.Note, Instructions: s.ledger(s.ids[cut-1]), MemoError: e.MemoError}
	background := s.backgroundFacts()
	for _, f := range background {
		seg.BackgroundIDs = append(seg.BackgroundIDs, f.Item)
	}
	raw, err := s.historyText(cut, note, background)
	if err != nil {
		return err
	}
	if note != nil {
		seg.Note = note.Memo
		seg.Dropped = seg.updateLedger(note.Instructions)
	}
	if keep != "" && (note == nil || len(note.Keep) == 0) {
		seg.Note.Keep = append(slices.Clip(seg.Note.Keep), keep) // The model left it out.
	}
	if s.Role == "implementer" {
		seg.includeFindings(s.Tools.Findings)
	}
	id := len(s.log.ends)
	section := sectionHeading(id, seg, note)
	seg.Index = append(slices.Clip(s.compacted.Index), section)
	seg.HistoryStart = s.log.historyEnd
	seg.HistoryEnd, err = s.log.appendHistory(fmt.Sprintf("## #%d %s\n%s\n\n%s\n", id, section.Title, section.Decision, raw))
	if err != nil {
		return err
	}
	item := message(seg.summary(s.log.historyPath()))
	s.log.writeEntry(entry[any]{Source: "memory", Item: item, Segment: &seg})
	if s.log.err != nil {
		return s.log.err
	}
	if err := s.installMemory(item, &seg); err != nil {
		return err
	}
	if err := s.loadActiveInstructions(); err != nil {
		return err
	}
	e.First, e.Last, e.Dropped = seg.First, seg.Last, seg.Dropped
	for _, m := range s.memory {
		e.SegmentBytes += len(m.Text)
	}
	s.record(Event{Compaction: e, Offset: s.log.start(id)})
	return s.log.err
}

// Both live compaction and transcript replay install the same checkpoint
// and leave anything received beyond its cut in the untouched tail.
func (s *conversation) installMemory(item codex.Item, seg *segment) error {
	if seg == nil || seg.HistoryStart != s.log.historyEnd || seg.HistoryEnd <= seg.HistoryStart {
		return errors.New("invalid compaction checkpoint")
	}
	last, ok := slices.BinarySearch(s.ids, seg.Last)
	if !ok || s.ids[0] != seg.First {
		return errors.New("memory range does not match the live tail")
	}
	cut := last + 1
	s.external = ""
	s.tail, s.ids = slices.Clone(s.tail[cut:]), slices.Clone(s.ids[cut:])
	s.reviewPatches = slices.DeleteFunc(s.reviewPatches, func(p reviewPatch) bool { return p.id <= seg.Last })
	for i := range s.reviewPatches {
		s.reviewPatches[i].sent = ""
	}
	s.recent = max(0, s.recent-cut)
	s.input = 0 // Unknown until the next response.
	s.incoming = slices.DeleteFunc(s.incoming, func(d instruction) bool { return d.ID <= seg.Last })
	s.compacted, s.memory = *seg, []codex.Item{item}
	s.log.historyEnd = seg.HistoryEnd
	return nil
}

// Replay needs the original texts and images only for the final checkpoint.
func (s *conversation) loadActiveInstructions() error {
	if s.ReviewTurn != "" && s.ReviewTurn == s.lastReviewTurn && s.reviewStart <= s.compacted.Last {
		// Keep this turn's evidence available even when its early tool calls
		// have been compacted. Completed turns remain in history and recall.
		s.memory = append(s.memory, message(s.ReviewPrompt))
	}
	for _, d := range s.compacted.Instructions {
		if d.Status != "유효" {
			continue
		}
		original, err := s.log.originalInstruction(d)
		if err != nil {
			return err
		}
		s.memory = append(s.memory, original)
	}
	return nil
}
