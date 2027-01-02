package conversation

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

func (l *live) record(ev session.Event) {
	switch {
	case ev.Human != nil:
		l.recordHuman(*ev.Human, ev.NewTurn)
	case ev.Delta != nil:
		l.recordDelta(*ev.Delta)
	case ev.Response != nil:
		l.recordResponse(ev)
	case ev.RunningTools != nil:
		l.runningTools(ev.RunningTools)
	case ev.Compacting:
		l.compacting()
	case ev.Compaction != nil:
		l.compacted(ev)
	case ev.Context != nil:
		l.fills(*ev.Context)
	case ev.MCP != nil:
		l.connected(*ev.MCP)
	case ev.Rewound:
		l.recorded(l.Store.RewindHeard(l.c.ID))
	case ev.Idle:
		l.recordIdle(ev.Interrupted)
	case ev.Request != nil && !ev.Memo:
		l.recordRequest(ev.Request.Thoughts)
	case ev.Item != nil:
		l.recorded(l.recordItem(ev))
	default:
		l.refusalNotice(ev)
	}
}

func (l *live) runningTools(calls []codex.Item) {
	if len(calls) > 0 {
		l.recorded(l.keepThoughts())
	}
	l.working(calls)
}

func (l *live) refusalNotice(ev session.Event) {
	switch {
	case ev.Refused != nil:
		l.recorded(l.notice(l.c.ID, ev.Refused.Line(), nil))
	case ev.NoReply != nil:
		l.recorded(l.notice(l.c.ID, deniedLine(ev.NoReply), nil))
	}
}

func deniedLine(d *session.DeniedCall) string {
	target := stepTarget(stepKind(d.Call.Name), d.Call)
	what := store.Line(strings.TrimSpace(d.Tool+" "+target), 200)
	why := store.Line(strings.TrimPrefix(d.Reason, "error: "), 400)
	return lang.Say("%s 요청은 거부됐습니다. %s에 나머지 작업을 이어 달라고 했지만 답 없이 끝났습니다. 거부 이유: %s", what, d.CLI, why)
}

// recorded ends the session when what it did was not written down.
func (l *live) recorded(err error) {
	if err != nil {
		l.cancel(err)
	}
}

func (l *live) recordResponse(ev session.Event) {
	l.leftover(ev.CLICleanupError())
	l.recorded(l.spend("assistant", *ev.Response))
	if ev.Memo {
		return
	}
	if resp := ev.Response; resp.Model != "" {
		l.mu.Lock()
		l.called = config.Target{Provider: resp.Provider, Model: resp.Model, Effort: resp.Effort}
		if ev.Err == nil {
			l.turn.answeredBy(l.called)
		}
		l.mu.Unlock()
	}
	if ev.Err == nil {
		l.recorded(errors.Join(l.switched(*ev.Response), l.keepThoughts()))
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
		l.status("working", lang.Say("일하는 중"))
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
	l.Browser.Rest(l.c.ID)
	l.Desk.Rest(l.c.ID)
	l.mu.Lock()
	l.stream = nil
	l.preparing = false
	stopped := interrupted && !l.tidying || l.saysNothing()
	answered := !interrupted && !l.tidying && l.turn.Model != ""
	touched := l.touched()
	l.idle = true
	if !l.tidying { // Words held for the end of a stopped turn stay held.
		l.stopped = interrupted
	}
	l.tidying = false
	told, seq := l.turnEnded(interrupted), l.turnSeq
	l.progress = Progress{}
	l.forget()
	if stopped { // The person who stopped it has seen what it wrote so far. One that has nothing to tell has nothing to see.
		if err := l.Store.See([]string{l.c.ID}); err != nil {
			l.cancel(err)
		}
	}
	if l.pending == nil {
		l.status("idle", lang.Say("기다림"))
	}
	if l.held != nil {
		l.heldIdle(interrupted)
		l.mu.Unlock()
		return
	}
	l.mu.Unlock()
	l.pullAfter(l.c.ID, seq, !interrupted)
	if answered && !l.c.Side {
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
	l.declines = nil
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
		text, _ := splitNext(item.Text)
		err := l.Store.ConversationEvent(l.c.ID, "assistant", "turn", store.Line(text, 140), map[string]int64{"offset": ev.Offset})
		l.mu.Lock()
		l.stream = nil
		if l.held != nil {
			l.held.answer = text
		}
		l.mu.Unlock()
		return errors.Join(err, l.keepThoughts())
	case "function_call":
		l.started(*item, ev.Offset)
	case "function_call_output":
		return l.recordTool(ev)
	}
	return nil
}
