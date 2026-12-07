package session_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
)

func TestAssistantTurnAndInterrupt(t *testing.T) {
	first := codex.Item{Kind: "message", Role: "assistant", Text: "첫 답"}
	p := &provider{replies: []codex.Response{reply(first), reply(call("a", "read", `{"path":"a"}`), call("b", "read", `{"path":"b"}`), call("c", "read", `{"path":"c"}`)), reply(first)}}
	w := new(worker)
	spec := implementerSession(t, p, w)
	inbox := make(chan session.Message, 1)
	interrupt := make(chan struct{})
	spec.Role, spec.Inbox, spec.Interrupt = "assistant", inbox, interrupt
	inbox <- session.Message{From: "human", Seq: 1, Text: "첫 말", Images: []codex.Image{{Mime: "image/png", Data: []byte("attached")}}}
	p.onRequest = func(context.Context) { p.requests[len(p.requests)-1].Stream.Text("부분") }
	var deltas, idles int
	var offset int64
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	spec.Record = func(e session.Event) {
		if e.Delta != nil {
			deltas++
		}
		if e.Item != nil && e.Item.Kind == "message" {
			offset = e.Offset
		}
		if !e.Idle {
			return
		}
		idles++
		if idles == 3 {
			cancel()
			return
		}
		inbox <- session.Message{From: "human", Seq: idles + 1, Text: "다음"}
	}
	spec.Permit = func(ctx context.Context, c codex.Item) (string, error) {
		if c.CallID == "a" {
			return "error: 사람이 거부함", nil
		}
		if c.CallID != "b" {
			t.Fatalf("unexpected permit %s", c.CallID)
		}
		select {
		case interrupt <- struct{}{}:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		<-ctx.Done()
		return "", ctx.Err()
	}
	res, err := session.Run(ctx, spec)
	if res.Reason != session.Canceled || !errors.Is(err, context.Canceled) || deltas == 0 || len(w.calls) != 0 {
		t.Fatalf("result %v, %v, deltas %d, idle %d, calls %v", res, err, deltas, idles, w.calls)
	}
	items := p.requests[0].Items
	if len(items[len(items)-1].Images) != 1 {
		t.Fatalf("missing image")
	}
	out := outputs(p.requests[2])
	if out["a"] != "error: 사람이 거부함" || !strings.Contains(out["b"], "멈") || !strings.Contains(out["c"], "멈") {
		t.Fatalf("outputs: %v", out)
	}
	checkAssistantTranscript(t, spec.Transcript, offset, first.Text)
	checkIdleResume(t, spec, p)
}

func checkAssistantTranscript(t *testing.T, path string, offset int64, text string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(raw), "부분") {
		t.Fatalf("unexpected transcript: %v", err)
	}
	got, err := session.ReadItemAt(t.Context(), path, offset)
	if err != nil || got.Text != text {
		t.Fatalf("read item %+v, %v", got, err)
	}
	seq, _, err := session.Delivered(t.Context(), path)
	if err != nil || !slices.Equal(seq, []int{1, 2, 3}) {
		t.Fatalf("delivered words %d %v", seq, err)
	}
}

func TestAssistantResumeIndexesUnrecordedText(t *testing.T) {
	for _, scenario := range []string{"response envelope", "written item"} {
		t.Run(scenario, func(t *testing.T) {
			p := &provider{replies: []codex.Response{reply(assistant("앞"), assistant("뒤"))}}
			spec := implementerSession(t, p, new(worker))
			spec.Role = "assistant"
			inbox := make(chan session.Message, 2)
			inbox <- session.Message{From: "human", Seq: 4, Text: "말"}
			inbox <- session.Message{From: "harness", Seq: 19, Text: "통보"}
			spec.Inbox = inbox
			var offsets []int64
			var humanSeq int
			runUntilIdle(t, spec, func(e session.Event) {
				if e.Item != nil {
					offsets = append(offsets, e.Offset)
				}
				if e.HumanSeq != 0 {
					humanSeq = e.HumanSeq
				}
			})
			human, notice, err := session.Delivered(t.Context(), spec.Transcript)
			if err != nil || !slices.Equal(human, []int{4}) || humanSeq != 4 || notice != 19 {
				t.Fatalf("delivery %d/%d, notice %d: %v", human, humanSeq, notice, err)
			}
			if len(offsets) != 2 {
				t.Fatal(offsets)
			}
			spec.Resume = true
			spec.IndexedThrough = offsets[0]
			if scenario == "response envelope" {
				if err := os.Truncate(spec.Transcript, offsets[1]); err != nil {
					t.Fatal(err)
				}
			}
			var texts []string
			runUntilIdle(t, spec, func(e session.Event) {
				if e.Item == nil {
					return
				}
				got, err := session.ReadItemAt(t.Context(), spec.Transcript, e.Offset)
				if err != nil || got.Text != e.Item.Text {
					t.Fatalf("offset %d: %+v, %v", e.Offset, got, err)
				}
				texts = append(texts, got.Text)
			})
			if !slices.Equal(texts, []string{"뒤"}) || len(p.requests) != 1 {
				t.Fatalf("texts %v, requests %d", texts, len(p.requests))
			}
		})
	}
}

func runUntilIdle(t *testing.T, spec session.Session, record func(session.Event)) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	spec.Record = func(e session.Event) {
		record(e)
		if e.Idle {
			cancel()
		}
	}
	r, err := session.Run(ctx, spec)
	if r.Reason != session.Canceled || !errors.Is(err, context.Canceled) {
		t.Fatalf("result %+v: %v", r, err)
	}
}

func checkIdleResume(t *testing.T, spec session.Session, p *provider) {
	t.Helper()
	spec.Resume = true
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	spec.Record = func(e session.Event) {
		if e.Idle {
			stop()
		}
	}
	res, err := session.Run(ctx, spec)
	if res.Reason != session.Canceled || !errors.Is(err, context.Canceled) || len(p.requests) != 3 {
		t.Fatalf("resume %+v %v, requests %d", res, err, len(p.requests))
	}
}

type stoppingShell struct {
	worker
	interrupt chan struct{}
}

func (w *stoppingShell) Run(ctx context.Context, c sandbox.Command) (sandbox.Result, error) {
	w.calls = append(w.calls, "foreground "+c.Line)
	select {
	case w.interrupt <- struct{}{}:
	case <-ctx.Done():
	}
	<-ctx.Done()
	return sandbox.Result{Exit: -1, Stopped: "canceled"}, nil
}

func TestAssistantStopsForeground(t *testing.T) {
	w := &stoppingShell{interrupt: make(chan struct{})}
	p := &provider{replies: []codex.Response{reply(call("bg", "shell", `{"background":true,"command":"server"}`), call("fg", "shell", `{"command":"build"}`)), reply(call("poll", "shell_output", `{"id":42}`)), reply()}}
	spec := implementerSession(t, p, w)
	inbox := make(chan session.Message, 1)
	spec.Role, spec.Inbox, spec.Interrupt = "assistant", inbox, w.interrupt
	spec.Permit = func(context.Context, codex.Item) (string, error) { return "", nil }
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var idle int
	spec.Record = func(e session.Event) {
		if e.Idle {
			idle++
			if idle == 1 {
				inbox <- session.Message{From: "human", Text: "출력 읽기"}
			} else {
				cancel()
			}
		}
	}
	res, err := session.Run(ctx, spec)
	if res.Reason != session.Canceled || !errors.Is(err, context.Canceled) {
		t.Fatalf("run %+v %v", res, err)
	}
	want := []string{"background server", "foreground build", "output 42", "stop 42"}
	if !slices.Equal(w.calls, want) || !strings.Contains(outputs(p.requests[1])["fg"], "멈") {
		t.Fatalf("calls %v, requests %+v", w.calls, p.requests)
	}
}

func TestAssistantInterruptsRequest(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	interrupt := make(chan struct{}, 1)
	p := &provider{replies: []codex.Response{reply(), reply()}}
	p.onRequest = func(turn context.Context) {
		if len(p.requests) == 1 {
			interrupt <- struct{}{}
			<-turn.Done()
		}
	}
	spec := implementerSession(t, p, new(worker))
	inbox := make(chan session.Message, 1)
	spec.Role, spec.Inbox, spec.Interrupt = "assistant", inbox, interrupt
	var idle int
	spec.Record = func(e session.Event) {
		if !e.Idle {
			return
		}
		idle++
		if idle == 1 {
			interrupt <- struct{}{}
			inbox <- session.Message{From: "human", Text: "다음"}
		} else {
			cancel()
		}
	}
	res, err := session.Run(ctx, spec)
	if res.Reason != session.Canceled || !errors.Is(err, context.Canceled) || len(p.requests) != 2 || idle != 2 {
		t.Fatalf("run %+v %v, requests %d, idle %d", res, err, len(p.requests), idle)
	}
}
