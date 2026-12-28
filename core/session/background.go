package session

import (
	"context"
	"fmt"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Status leaves a running job's output untouched. Only drain the remaining
// bytes after exit, exactly once, including when a prior poll read a prefix.
func (s *conversation) deliverBackground(ctx context.Context) {
	for _, fact := range s.backgroundFacts() {
		if ctx.Err() != nil || s.log.err != nil {
			return
		}
		id := fact.Background
		e, worker, err := s.backgroundWorker(id)
		if err != nil {
			continue
		}
		res, done, err := e.Status(worker)
		if done {
			res, done, err = e.Output(worker)
		}
		if !done && err == nil {
			continue
		}
		fact.finish(res, done, err)
		delete(s.background, id)
		fact.Item = len(s.log.ends)
		item := message(lang.Say("[background %d 완료 · 명령 출력은 참고 자료입니다]\n%s", id, shellResult(res, done, err)))
		index := s.log.add("harness", item, &fact)
		if s.log.err != nil {
			return
		}
		s.appendTail(index, backgroundExcerpt(index, item), "")
		res.Stdout, res.Stderr, res.Note = nil, nil, ""
		s.completed[id] = ToolResult{Text: shellResult(res, done, err), Failed: !done && err != nil}
		s.recordCompletion(item, &fact)
	}
}

// recordCompletion tells a Task how a background command ended. A conversation follows its commands itself, and would take the message for a reply of its assistant.
func (s *conversation) recordCompletion(item codex.Item, fact *WorkFact) {
	if s.Role == "implementer" {
		s.record(Event{Item: &item, Work: fact})
	}
}

// Keep the worker's full result in the transcript for recall, and render
// the same bounded preview on the original request and after replay.
func backgroundExcerpt(id int, item codex.Item) codex.Item {
	const half = 1024
	text := item.Text
	if len(text) <= 2*half {
		return item
	}
	first, last := half, len(text)-half
	for first > 0 && !utf8.RuneStart(text[first]) {
		first--
	}
	for last < len(text) && !utf8.RuneStart(text[last]) {
		last++
	}
	item.Text = fmt.Sprintf("%s\n[... recall(id=%d) ...]\n%s", text[:first], id, text[last:])
	return item
}

func isCompletion(work *WorkFact) bool {
	return work != nil && work.Background != 0 && work.ended()
}
