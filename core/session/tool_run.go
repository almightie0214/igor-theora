package session

import (
	"context"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/linediff"
)

const readConcurrency = 4

type toolTiming struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}
type toolRun struct {
	result ToolResult
	report *Report
	err    error
	work   *WorkFact
	media  *codex.Item
	change *linediff.Change
	timing *toolTiming
	cut    bool // nobody waited for its end
}

func (s *conversation) runTools(ctx context.Context, resp codex.Response, ids []int, last int) (*Report, Reason, error) {
	var batch []toolRun
	for i, call := range resp.Items {
		if call.Kind == "web_search_call" {
			s.idle = 0
		}
		if call.Kind != "function_call" {
			continue
		}
		if ctx.Err() != nil {
			return nil, Canceled, ctx.Err()
		}
		s.idle = 0
		s.record(Event{Item: &call, Offset: s.log.ends[ids[i]-1]})
		if len(batch) == 0 {
			batch = s.nextBatch(ctx, resp.Items[i:], resp.Status == "incomplete")
		}
		report, reason, err := s.finishCall(ctx, call, &batch[0], i == last)
		batch = batch[1:]
		if err != nil {
			return nil, Failed, s.skipCalls(resp.Items[i+1:], err)
		}
		if ctx.Err() != nil {
			return nil, Canceled, ctx.Err()
		}
		if reason != "" {
			return report, reason, nil
		}
	}
	return nil, "", nil
}

func readBatchSize(calls []codex.Item) int {
	n := 0
	for _, call := range calls {
		if n == readConcurrency || call.Kind != "function_call" || (call.Name != "read" && call.Name != "search") {
			break
		}
		n++
	}
	return max(1, n)
}

// Only consecutive file queries may overlap. Authorize in order, run with
// independent per-call state, then publish outputs and callbacks in order.
func (s *conversation) nextBatch(ctx context.Context, calls []codex.Item, incomplete bool) []toolRun {
	if incomplete {
		return []toolRun{{result: ToolResult{Failed: true, Text: "error: " + lang.Say("model output was truncated; retry the tool call")}}}
	}
	if s.hurry.waiting() {
		return []toolRun{{result: unheard(), cut: true}}
	}
	n := readBatchSize(calls)
	if s.Role == "assistant" {
		s.record(Event{RunningTools: calls[:n]})
		defer s.record(Event{RunningTools: []codex.Item{}})
	}
	refused, err := s.permitTools(ctx, calls[:n])
	if err != nil {
		return []toolRun{{err: err}}
	}
	batch := make([]toolRun, len(refused))
	waits := s.hurry.waiting() // Words may have come while the calls were judged.
	for i, result := range refused {
		batch[i].result = result
		if waits && result.Text == "" {
			batch[i].result, batch[i].cut = unheard(), true
		}
	}
	// A shell command that only prints files was read while it was judged, with the pictures and PDFs among them.
	batch[0].media, s.toolMedia = s.toolMedia, nil
	if len(batch) == 1 {
		batch[0].run(ctx, s, calls[0])
		return batch
	}
	var wg sync.WaitGroup
	for i := range batch {
		wg.Go(func() {
			local := conversation{Session: s.Session, builtins: s.builtins}
			batch[i].run(ctx, &local, calls[i])
		})
	}
	wg.Wait()
	return batch
}

func (r *toolRun) run(ctx context.Context, s *conversation, call codex.Item) {
	if r.err != nil || r.result.Text != "" || ctx.Err() != nil {
		return
	}
	r.timing = &toolTiming{Start: time.Now().UTC()}
	r.result, r.report, r.err = s.execute(ctx, call)
	r.timing.End = time.Now().UTC()
	r.work, r.media, r.change = s.work, s.toolMedia, s.change
	s.change = nil
}
