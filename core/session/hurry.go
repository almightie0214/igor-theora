package session

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

var hurried = lang.Errorf("사람이 말을 보냄")

// Hurried tells whether the context of a tool that Leaves ended for words to be heard now.
func Hurried(ctx context.Context) bool { return errors.Is(context.Cause(ctx), hurried) }

// hurry tells the work of a turn that the person has words to be heard now. A model's answer ends there, a command goes on
// in the background, and what did not begin does not: the model hears the words first and decides again.
type hurry struct {
	mu    sync.Mutex
	waits bool
	leave func() // ends the wait at work, nil while it cannot be left. It must not take the lock.
}

// look asks whether words wait, and has the work at hand left for them.
func (h *hurry) look(wait func() bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.waits = wait()
	if h.waits && h.leave != nil {
		h.leave()
	}
}

func (h *hurry) waiting() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.waits
}

// take takes the words. Under the lock, a look either comes before it or finds what came since.
func (h *hurry) take(words func() ([]Message, error)) ([]Message, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.waits = false
	return words()
}

// leaving says how to leave the work that begins now, and returns how to leave what it is part of.
func (h *hurry) leaving(leave func()) (outer, done func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	outer, h.leave = h.leave, leave
	if h.waits {
		leave()
	}
	return outer, func() {
		h.mu.Lock()
		h.leave = outer
		h.mu.Unlock()
	}
}

// during gives work a context that ends for the words. left ends the work and tells whether they ended it.
func (h *hurry) during(ctx context.Context) (working context.Context, left func() bool) {
	working, cancel := context.WithCancelCause(ctx)
	_, done := h.leaving(func() { cancel(hurried) })
	return working, func() bool {
		done()
		cancel(nil)
		return ctx.Err() == nil && errors.Is(context.Cause(working), hurried)
	}
}

// listen follows the words that come during a turn.
func (s *conversation) listen() (stop func()) {
	if s.Hurry == nil {
		return func() {}
	}
	over, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		for {
			select {
			case <-over:
				return
			case <-s.Hurry:
				s.hurry.look(s.WordsWait)
			}
		}
	}()
	return func() { close(over); <-ended }
}

// unheard is what a call gives that did not run, or was left, for the words that wait.
func unheard() ToolResult {
	return ToolResult{Failed: true, Text: "error: " + lang.Say("사람이 말을 보내 실행하지 않았거나 끝까지 기다리지 않음. 바로 뒤의 말을 읽고, 여전히 필요하면 다시 부른다.")}
}

// written keeps the answer as it streams, for what the person read of it to stay when it is left.
type written []string

func (w *written) add(delta codex.StreamEvent) {
	if delta.Restart {
		*w = nil
	}
	if delta.Text == "" {
		return
	}
	if delta.Part || len(*w) == 0 {
		*w = append(*w, "")
	}
	(*w)[len(*w)-1] += delta.Text
}

// errAnew ends an agent's turn for one that begins again with a PDF in its input.
var errAnew = errors.New("the request is made again with a PDF")

// answer has the model answer a request, and tells whether that was left, for words to be heard now or for a request with
// a PDF that came meanwhile. The next request then takes its place.
func (s *conversation) answer(ctx context.Context, req codex.Request) (resp codex.Response, ids []int, left bool, err error) {
	heard, over := s.hurry.during(ctx)
	answering, cancel := context.WithCancelCause(heard)
	defer cancel(nil)
	s.anew = func() { cancel(errAnew) }
	resp, ids, err = s.exchange(answering, req)
	if (attachmentRefused(err) || errors.Is(err, codex.ErrContextOverflow)) && answering.Err() == nil {
		resp, ids, err = s.retryWithout(answering, resp, ids, err)
	}
	anew, words := errors.Is(context.Cause(answering), errAnew), over()
	if err == nil || !anew && !words {
		return resp, ids, false, err
	}
	s.keepWritten()
	if words {
		s.leaveAnswer()
	}
	return resp, ids, true, err
}

// keepWritten keeps what the model had written of an answer that ends there.
func (s *conversation) keepWritten() {
	for _, text := range s.written {
		if strings.TrimSpace(text) != "" {
			s.said(text)
		}
	}
	s.written = nil
}

// leaveAnswer tells the model why its answer ends there.
func (s *conversation) leaveAnswer() {
	s.appendItem("harness", message(lang.Say("사람이 말을 보내 하던 응답을 여기서 끊었다. 바로 뒤의 말을 읽고, 하던 일을 그대로 이어 갈지 바꿀지 다시 정한다.")))
}

// said records words of the model that no finished response holds, in their place.
func (s *conversation) said(text string) {
	item := codex.Item{Kind: "message", Role: "assistant", Text: text}
	s.appendItem("agent_words", item)
	s.publishText(s.ids[len(s.ids)-1], item)
}
