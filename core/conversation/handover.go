package conversation

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

// handover is work that the model of a conversation gave to another. That has a session of its own, in which it hears the
// first model in place of a person. It works only while the tool waits for it, so the two never act at the same time.
type handover struct {
	l         *live
	n         int
	inbox     chan []session.Message // begins its next turn
	gate      chan []session.Message // has it go on with the one it is in
	interrupt chan struct{}
	hurry     chan struct{}
	rests     chan rest
	waits     atomic.Bool // it is to stay at the gate before its next request
	at        rest        // how it came to rest last
	call      codex.Item  // the call that waits for it
	did       deeds
}

// rest is how a session stopped working: its turn ended, it stays at the gate, or it is over.
type rest struct {
	atGate, over bool
	err          error
}

// open starts its session, which comes to rest before it does anything. What ends the call until then ends the session too.
func (h *handover) open(ctx context.Context, s session.Session) error {
	h.waits.Store(true)
	life, end := context.WithCancel(context.WithoutCancel(ctx))
	opened := context.AfterFunc(ctx, end)
	h.l.beside(func(ctx context.Context) {
		defer end()
		defer context.AfterFunc(ctx, end)()
		s.BeforeReceive = func() ([]session.Message, error) { return h.before(life) }
		_, err := session.Run(life, s)
		h.rests <- rest{over: true, err: err}
	})
	if h.at = <-h.rests; !opened() && !h.at.over {
		h.at = <-h.rests
	}
	if h.at.over && h.at.err == nil {
		return context.Cause(ctx)
	}
	return h.at.err
}

// before keeps the session from its next request until it is told to go on.
func (h *handover) before(ctx context.Context) ([]session.Message, error) {
	if !h.waits.Load() {
		return nil, nil
	}
	h.rests <- rest{atGate: true}
	select {
	case m := <-h.gate:
		return m, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// begin forgets what it did for an earlier call.
func (h *handover) begin(call codex.Item) {
	h.call, h.did = call, deeds{began: time.Now(), model: h.did.model}
}

// tell has it work on what it is told until it comes to rest. Words of the person to be heard now have it stay where it is, a
// command going on in the background, and a stop ends what it does.
func (h *handover) tell(ctx context.Context, text string) {
	to := h.inbox
	if h.at.atGate {
		to = h.gate
	}
	h.waits.Store(false)
	select {
	case to <- []session.Message{{From: "harness", Instruction: true, Text: text}}:
	case h.at = <-h.rests: // Its session ended meanwhile.
		return
	}
	select {
	case h.at = <-h.rests:
		return
	case <-ctx.Done():
	}
	leave := h.interrupt
	if session.Hurried(ctx) {
		h.waits.Store(true)
		leave = h.hurry
	}
	select {
	case leave <- struct{}{}:
	default:
	}
	h.at = <-h.rests
}

// record shows what it does among the steps of the conversation, and counts what it takes.
func (h *handover) record(ev session.Event) {
	l := h.l
	switch {
	case ev.Delta != nil:
		if ev.Delta.Retry != nil || ev.Delta.Restart {
			l.retrying(ev.Delta.Retry)
		}
	case ev.Response != nil:
		l.leftover(ev.CLICleanupError())
		l.recorded(l.spend("implementer", *ev.Response))
		if !ev.Memo {
			h.did.answered(ev.Response.Model)
		}
	case ev.Refused != nil:
		l.recorded(l.notice(l.c.ID, ev.Refused.Line(), nil))
	case ev.RunningTools != nil:
		if len(ev.RunningTools) == 0 {
			l.working([]codex.Item{h.call})
		} else {
			l.working(ev.RunningTools)
		}
	case ev.Idle:
		h.rests <- rest{}
	case ev.Item != nil:
		l.recorded(h.recordItem(ev))
	}
}

func (h *handover) recordItem(ev session.Event) error {
	switch ev.Item.Kind {
	case "message":
		h.did.said = append(h.did.said, ev.Item.Text)
	case "function_call":
		h.did.said = nil
		h.l.started(*ev.Item, ev.Offset)
		h.l.step.Work = h.n
	case "function_call_output":
		h.did.note(ev)
		return h.l.recordTool(ev)
	}
	return nil
}

// deeds are what Theora saw the other model do for one call. Its own report can leave things out.
type deeds struct {
	began    time.Time
	model    string
	requests int
	files    []touchedFile
	commands []string
	said     []string // after its last call
}

type touchedFile struct {
	path string
	stepChange
}

const (
	shownFiles    = 50
	shownCommands = 10
)

func (d *deeds) answered(model string) {
	if d.requests++; model != "" {
		d.model = model
	}
}

func (d *deeds) note(ev session.Event) {
	w := ev.Work
	if w == nil {
		return
	}
	switch w.Action {
	case "changed":
		i := slices.IndexFunc(d.files, func(f touchedFile) bool { return f.path == w.Path })
		if i < 0 {
			i, d.files = len(d.files), append(d.files, touchedFile{path: w.Path})
		}
		if ev.Change != nil {
			d.files[i].Added += ev.Change.Added
			d.files[i].Deleted += ev.Change.Deleted
		}
	case "shell":
		end := w.Fault()
		switch {
		case w.Exit != nil:
			end = lang.Say("종료 코드 %d", *w.Exit)
		case w.Background != 0:
			end = lang.Say("뒤에서 도는 중")
		}
		d.commands = append(d.commands, store.Line(w.Command, 200)+" → "+end)
	}
}

func (d *deeds) text() string {
	lines := []string{lang.Say("모델 %s · 요청 %d번 · %s", d.model, d.requests, time.Since(d.began).Round(time.Second))}
	if len(d.files) > 0 {
		lines = append(lines, lang.Say("파일 도구로 바꾼 파일 %d개(셸 명령이 바꾼 것은 세지 않음):", len(d.files)))
		for _, f := range d.files[:min(len(d.files), shownFiles)] {
			lines = append(lines, fmt.Sprintf("- %s +%d -%d", f.path, f.Added, f.Deleted))
		}
	}
	if len(d.commands) > 0 {
		lines = append(lines, lang.Say("마지막에 돌린 명령:"))
		for _, c := range d.commands[max(0, len(d.commands)-shownCommands):] {
			lines = append(lines, "- "+c)
		}
	}
	return strings.Join(lines, "\n")
}
