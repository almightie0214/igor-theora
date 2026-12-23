package conversation

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/session"
)

func short(s string) string { return shortLine(s, 140) }

func shortLine(s string, limit int) string {
	one := []rune(strings.Join(strings.Fields(s), " "))
	if len(one) > limit {
		return string(one[:limit-1]) + "…"
	}
	return string(one)
}
func (l *live) record(ev session.Event) {
	switch {
	case ev.Human != nil:
		l.recordHuman(*ev.Human, ev.NewTurn)
	case ev.Delta != nil:
		l.recordDelta(*ev.Delta)
	case ev.Response != nil:
		l.recordResponse(ev)
	case ev.Refused != nil:
		if err := l.notice(l.c.ID, ev.Refused.Line(), nil); err != nil {
			l.cancel(err)
		}
	case ev.RunningTools != nil:
		l.working(ev.RunningTools)
	case ev.Compacting:
		l.compacting()
	case ev.Compaction != nil:
		l.compacted(ev)
	case ev.Context != nil:
		l.fills(*ev.Context)
	case ev.Idle:
		l.recordIdle(ev.Interrupted)
	case ev.Request != nil && !ev.Memo:
		l.recordRequest(ev.Request.Thoughts)
	case ev.Item != nil:
		if err := l.recordItem(ev); err != nil {
			l.cancel(err)
		}
	}
}

func (l *live) recordResponse(ev session.Event) {
	l.leftover(ev.CLICleanupError())
	if err := l.spend("assistant", *ev.Response); err != nil {
		l.cancel(err)
	}
	if ev.Memo {
		return
	}
	l.answeredBy(*ev.Response)
	if ev.Err == nil {
		if err := errors.Join(l.switched(*ev.Response), l.keepThoughts()); err != nil {
			l.cancel(err)
		}
	}
}

func (l *live) recordRequest(thoughts bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stream = nil
	l.preparing = false
	l.progress.Compacting = false
	l.forget()
	l.thoughts.wanted = thoughts
	if l.pending == nil {
		l.status("working", "일하는 중")
	}
}

// StreamPart is one message of the reply being written: its words so far and when it began.
type StreamPart struct {
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

// StreamDelta is what the reply being written gained. Start is set when the text begins a new part.
type StreamDelta struct {
	Restart bool
	Start   *time.Time
	Text    string
}

func (l *live) recordDelta(ev codex.StreamEvent) {
	if ev.Retry != nil || ev.Restart {
		l.retrying(ev.Retry)
	}
	if ev.Thought != nil {
		l.thought(*ev.Thought)
	}
	if ev.Retry != nil || ev.Thought != nil {
		return
	}
	delta := StreamDelta{Restart: ev.Restart, Text: ev.Text}
	l.mu.Lock()
	if ev.Restart {
		l.stream = nil
		l.forget()
	}
	if ev.Text != "" {
		if ev.Part || len(l.stream) == 0 {
			at := time.Now().UTC()
			l.stream = append(l.stream, StreamPart{At: at})
			delta.Start = &at
		}
		l.stream[len(l.stream)-1].Text += ev.Text
	}
	l.mu.Unlock()
	if l.Delta != nil {
		l.Delta(l.c.ID, delta)
	}
}

func (l *live) recordIdle(interrupted bool) {
	l.steps, l.step = map[string]*Step{}, &Step{}
	l.mu.Lock()
	l.stream = nil
	l.preparing = false
	stopped := interrupted && !l.tidying
	answered := !interrupted && !l.tidying && l.turn.Model != ""
	touched := l.touched()
	if err := l.Store.EndLeave(l.c.ID, stopped); err != nil {
		l.cancel(err)
	}
	l.idle = true
	if !l.tidying { // Words held for the end of a stopped turn stay held.
		l.stopped = interrupted
	}
	l.tidying = false
	told := l.turnEnded(interrupted)
	l.progress = Progress{}
	l.forget()
	if stopped { // The person who stopped it has seen what it wrote so far.
		if err := l.Store.See([]string{l.c.ID}); err != nil {
			l.cancel(err)
		}
	}
	if l.pending == nil {
		l.status("idle", "기다림")
	}
	l.mu.Unlock()
	if answered {
		l.beside(l.name)
	}
	if told {
		l.beside(func(ctx context.Context) { l.left(ctx, l.c, touched) })
	}
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

func (l *live) recordHuman(word session.Message, newTurn bool) {
	l.mu.Lock()
	if newTurn || l.turnSeq == 0 {
		l.turnSeq = word.Seq
	}
	l.mu.Unlock()
}

func (l *live) recordItem(ev session.Event) error {
	item := ev.Item
	if err := l.keepThoughts(); err != nil {
		return err
	}
	switch item.Kind {
	case "message":
		err := l.Store.ConversationEvent(l.c.ID, "assistant", "turn", short(item.Text), map[string]int64{"offset": ev.Offset})
		l.mu.Lock()
		l.stream = nil
		l.mu.Unlock()
		return errors.Join(err, l.keepThoughts())
	case "function_call":
		l.started(*item, ev.Offset)
	case "function_call_output":
		return l.recordTool(ev)
	}
	return nil
}

func outputPaths(output string) []string {
	paths := []string{}
	for line := range strings.SplitSeq(output, "\n") {
		_, s, ok := strings.Cut(line, "; full output in ")
		if !ok {
			_, s, ok = strings.Cut(line, "; head and tail in ")
		}
		if ok {
			if path, ok := strings.CutSuffix(s, " ...]"); ok {
				paths = append(paths, path)
			}
		}
	}
	return paths
}
