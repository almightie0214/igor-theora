package agent

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
)

type designStreamProvider func(context.Context, codex.Request) (codex.Response, error)

func (p designStreamProvider) Complete(ctx context.Context, req codex.Request) (codex.Response, error) {
	return p(ctx, req)
}

type designStreamRig struct {
	loop  *loop
	clock *fixedClock
	notes []designStreamNote
}

func newDesignStream(t *testing.T) *designStreamRig {
	r := &designStreamRig{clock: &fixedClock{}}
	r.loop = &loop{spec: Spec{Role: "designer", Clock: r.clock, Sink: func(kind string, data json.RawMessage) error {
		var note struct {
			Stream designStreamNote `json:"design_stream"`
		}
		if kind != Note || json.Unmarshal(data, &note) != nil {
			t.Fatalf("unexpected event %s: %s", kind, data)
		}
		r.notes = append(r.notes, note.Stream)
		return nil
	}}}
	var req codex.Request
	if err := r.loop.designObserver(&req); err != nil || req.Observer == nil {
		t.Fatalf("observer=%v error=%v", req.Observer != nil, err)
	}
	r.send(t, codex.StreamEvent{Op: "begin", Target: codex.TargetAccount{Provider: "codex", Model: "first"}})
	return r
}

func (r *designStreamRig) send(t *testing.T, event codex.StreamEvent) {
	if err := r.loop.stream.observe(event); err != nil {
		t.Fatal(err)
	}
}

func replyFragment(text string) codex.StreamEvent {
	return codex.StreamEvent{Op: "append", Item: 1, ItemID: "same", Kind: "arguments", Name: "reply", Text: text}
}

func streamText(notes []designStreamNote) string {
	var text string
	for _, n := range notes {
		if n.Op == "append" {
			text += n.Text
		}
		if n.Op == "reset" {
			text = ""
		}
	}
	return text
}

func TestDesignStream(t *testing.T) {
	t.Parallel()
	s, _ := testSpec(t)
	s.Role = "designer"
	var records []EventRecord
	var notes []designStreamNote
	s.Sink = func(kind string, data json.RawMessage) error {
		records = append(records, EventRecord{Kind: kind, Payload: string(data)})
		var n struct {
			Stream *designStreamNote `json:"design_stream"`
		}
		if kind == Note && json.Unmarshal(data, &n) == nil && n.Stream != nil {
			notes = append(notes, *n.Stream)
		}
		return nil
	}
	s.Provider = designStreamProvider(func(_ context.Context, req codex.Request) (codex.Response, error) {
		for _, e := range []codex.StreamEvent{
			{Op: "begin", Target: codex.TargetAccount{Provider: "claude", Model: "actual"}},
			{Op: "append", Kind: "reasoning", Text: "private signature"},
			{Op: "append", Kind: "arguments", Name: "save_draft", Text: "private draft"},
			replyFragment(`{"text":"미리`),
		} {
			if err := req.Observer(e); err != nil {
				return codex.Response{}, err
			}
		}
		if streamText(notes) != "미리" || records[len(records)-1].Kind != Note {
			t.Fatalf("preview not visible before terminal: %+v", records)
		}
		if err := req.Observer(replyFragment(` 보기"}`)); err != nil {
			return codex.Response{}, err
		}
		return response(call("reply", `{"text":"검증한 최종 답"}`)), nil
	})
	r, err := Run(context.Background(), s)
	if err != nil || r.Kind != "reply" || r.Maestro.Text != "검증한 최종 답" {
		t.Fatalf("%+v %v", r, err)
	}
	checkDesignStreamResult(t, records, notes)
}

func checkDesignStreamResult(t *testing.T, records []EventRecord, notes []designStreamNote) {
	if streamText(notes) != "" || notes[len(notes)-1].Op != "reset" {
		t.Fatal(notes)
	}
	if notes[0].Provider != "claude" || notes[0].Model != "actual" || notes[0].Request != 1 || notes[0].Attempt != 1 {
		t.Fatal(notes)
	}
	for _, n := range notes[1:] {
		if n.Provider != "" || n.Model != "" {
			t.Fatal(n)
		}
	}
	last := records[len(records)-2]
	if last.Kind != ToolResult || !strings.Contains(last.Payload, "ok") {
		t.Fatalf("reset before validation: %+v", records)
	}
	data, _ := json.Marshal(notes)
	if strings.Contains(string(data), "private") || strings.Contains(string(data), "draft_action") {
		t.Fatal(string(data))
	}
}

func TestDesignStreamInvalidReply(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{
		`{"text":"preview","draft_action":{"action":"erase","revision":1,"goal":"draft"}}`,
		`{"text":"preview","draft_action":{"action":"register","revision":0,"goal":"draft"}}`,
		`{"text":"preview","decision":{"title":"invalid"}}`,
	} {
		t.Run(raw, func(t *testing.T) {
			s, _ := testSpec(t)
			s.Role = "designer"
			var notes []designStreamNote
			s.Sink = func(kind string, data json.RawMessage) error {
				var n struct {
					Stream *designStreamNote `json:"design_stream"`
				}
				if kind == Note && json.Unmarshal(data, &n) == nil && n.Stream != nil {
					notes = append(notes, *n.Stream)
				}
				return nil
			}
			n := 0
			s.Provider = designStreamProvider(func(_ context.Context, req codex.Request) (codex.Response, error) {
				n++
				if n == 2 {
					if streamText(notes) != "" {
						t.Fatal("invalid preview retained", notes)
					}
					return response(call("reply", `{"text":"valid"}`)), nil
				}
				if err := req.Observer(codex.StreamEvent{Op: "begin"}); err != nil {
					return codex.Response{}, err
				}
				if err := req.Observer(replyFragment(`{"text":"preview`)); err != nil {
					return codex.Response{}, err
				}
				if streamText(notes) != "preview" {
					t.Fatal(notes)
				}
				if err := req.Observer(replyFragment(strings.TrimPrefix(raw, `{"text":"preview`))); err != nil {
					return codex.Response{}, err
				}
				return response(call("reply", raw)), nil
			})
			r, err := Run(context.Background(), s)
			if err != nil || n != 2 || r.Maestro.Text != "valid" || notes[len(notes)-1].Op != "reset" {
				t.Fatalf("%+v %v %+v", r, err, notes)
			}
		})
	}
}

func TestDesignStreamBatching(t *testing.T) {
	t.Parallel()
	r := newDesignStream(t)
	r.send(t, replyFragment(`{"text":"a`))
	if len(r.notes) != 2 {
		t.Fatal(r.notes)
	}
	for i := 0; i < 99; i++ {
		r.send(t, replyFragment("b"))
	}
	if len(r.notes) != 2 {
		t.Fatal("one write per fragment", len(r.notes))
	}
	r.clock.advance(99 * time.Millisecond)
	r.send(t, replyFragment("c"))
	if len(r.notes) != 2 {
		t.Fatal("early time flush", r.notes)
	}
	r.clock.advance(time.Millisecond)
	r.send(t, replyFragment("d"))
	if len(r.notes) != 3 || len(r.notes[2].Text) != 101 {
		t.Fatal(r.notes)
	}
	r.send(t, replyFragment(strings.Repeat("x", 4095)))
	if len(r.notes) != 3 {
		t.Fatal("early size flush")
	}
	r.send(t, replyFragment("y"))
	if len(r.notes) != 4 || len(r.notes[3].Text) != 4096 {
		t.Fatal(r.notes)
	}
	t.Run("boundaries", testDesignStreamBoundary)
	t.Run("interleaved items", func(t *testing.T) {
		r := newDesignStream(t)
		r.send(t, replyFragment(`{"text":"first`))
		r.send(t, replyFragment("tail"))
		r.send(t, codex.StreamEvent{Op: "append", Item: 2, Kind: "arguments", Name: "save_draft", Text: "private"})
		if len(r.notes) != 3 || r.notes[2].Text != "tail" {
			t.Fatal("ignored item failed to flush", r.notes)
		}
		r.send(t, codex.StreamEvent{Op: "append", Item: 3, Kind: "text", Text: "working"})
		r.send(t, codex.StreamEvent{Op: "append", Item: 3, Kind: "text", Text: " more"})
		r.send(t, replyFragment("ending"))
		if len(r.notes) != 6 || r.notes[5].Text != " more" {
			t.Fatal("existing item failed to flush", r.notes)
		}
		if err := r.loop.stream.finish(false); err != nil {
			t.Fatal(err)
		}
		if r.notes[6].Text != "ending" {
			t.Fatal(r.notes)
		}
	})
	t.Run("sink", testDesignStreamSink)
	t.Run("terminal usage", testDesignStreamTerminalUsage)
}

func testDesignStreamBoundary(t *testing.T) {
	r := newDesignStream(t)
	r.send(t, replyFragment(`{"text":"first`))
	r.send(t, replyFragment("tail"))
	r.send(t, codex.StreamEvent{Op: "append", Item: 2, Kind: "text", Text: "working"})
	if r.notes[2].Text != "tail" || r.notes[3].Kind != "commentary" {
		t.Fatal(r.notes)
	}
	r.send(t, codex.StreamEvent{Op: "append", Item: 2, Kind: "text", Text: " more"})
	if err := r.loop.stream.finish(false); err != nil {
		t.Fatal(err)
	}
	if r.notes[len(r.notes)-3].Text != " more" || r.notes[len(r.notes)-1].Op != "end" {
		t.Fatal(r.notes)
	}
	if err := r.loop.stream.close(); err != nil {
		t.Fatal(err)
	}
	if streamText(r.notes) != "" {
		t.Fatal(r.notes)
	}
}

func testDesignStreamTerminalUsage(t *testing.T) {
	for _, stage := range []string{"append", "end", "response"} {
		t.Run(stage, func(t *testing.T) {
			s, _ := testSpec(t)
			s.Role = "designer"
			boom, responseErr := errors.New("terminal preview write failed"), errors.New("response write failed")
			op := stage
			if stage == "response" {
				op = "end"
			}
			appends, responses, tools, calls := 0, 0, 0, 0
			var saved codex.Response
			s.Sink = func(kind string, data json.RawMessage) error {
				var n struct {
					Stream designStreamNote `json:"design_stream"`
				}
				if kind == Note && json.Unmarshal(data, &n) == nil {
					if n.Stream.Op == "append" {
						appends++
					}
					if n.Stream.Op == op && (op != "append" || appends == 2) {
						return boom
					}
				}
				switch kind {
				case ToolCall, ToolResult:
					tools++
				case ModelResponse:
					responses++
					if err := json.Unmarshal(data, &saved); err != nil {
						return err
					}
					if stage == "response" {
						return responseErr
					}
				}
				return nil
			}
			resp := response(call("reply", `{"text":"final"}`))
			resp.Provider, resp.Model = "claude", "actual"
			resp.Usage = codex.Usage{Input: 10, CachedInput: 4, Output: 3}
			resp.Tried = []codex.Tried{{Provider: "codex", Model: "first", ErrorCode: "denied", Usage: codex.Usage{Input: 30, CachedInput: 2, Output: 5}}}
			s.Provider = designStreamProvider(func(_ context.Context, req codex.Request) (codex.Response, error) {
				calls++
				for _, e := range []codex.StreamEvent{{Op: "begin"}, replyFragment(`{"text":"first`), replyFragment(` tail"}`)} {
					if err := req.Observer(e); err != nil {
						return codex.Response{}, err
					}
				}
				return resp, nil
			})
			r, err := Run(context.Background(), s)
			assertFailure(t, err, "internal_error")
			if !errors.Is(err, boom) || (stage == "response" && !errors.Is(err, responseErr)) {
				t.Fatalf("lost write error: %v", err)
			}
			if r.Usage != (codex.Usage{Input: 40, CachedInput: 6, Output: 8}) {
				t.Fatalf("lost completed usage and Tried: %+v", r.Usage)
			}
			if responses != 1 || !reflect.DeepEqual(saved, resp) {
				t.Fatalf("lost actual response/Tried: responses=%d saved=%+v", responses, saved)
			}
			if calls != 1 || tools != 0 || r.Maestro != nil {
				t.Fatalf("tools ran or request retried: calls=%d tools=%d result=%+v", calls, tools, r)
			}
		})
	}
}

func testDesignStreamSink(t *testing.T) {
	for _, op := range []string{"begin", "append", "end", "reset", "truncated"} {
		t.Run(op, func(t *testing.T) {
			s, _ := testSpec(t)
			s.Role = "designer"
			boom := errors.New("disk write failed")
			s.Sink = func(kind string, data json.RawMessage) error {
				var n struct {
					Stream designStreamNote `json:"design_stream"`
				}
				if kind == Note && json.Unmarshal(data, &n) == nil && n.Stream.Op == op {
					return boom
				}
				return nil
			}
			calls := 0
			s.Provider = designStreamProvider(func(_ context.Context, req codex.Request) (codex.Response, error) {
				calls++
				fragment := `{"text":"ok` + strings.Repeat("x", replyPrefixLimit)
				for _, e := range []codex.StreamEvent{{Op: "begin"}, replyFragment(fragment)} {
					if err := req.Observer(e); err != nil {
						return codex.Response{}, &codex.ErrStreamObserver{Cause: err}
					}
				}
				return response(call("reply", `{"text":"ok"}`)), nil
			})
			_, err := Run(context.Background(), s)
			var runErr *RunError
			if !errors.Is(err, boom) || !errors.As(err, &runErr) || runErr.Failure != "internal_error" || calls != 1 {
				t.Fatalf("%v calls=%d", err, calls)
			}
		})
	}
}

func TestDesignStreamIsolation(t *testing.T) {
	t.Parallel()
	var results []Result
	var requests [][]byte
	for _, emit := range []bool{false, true} {
		s, _ := testSpec(t)
		s.Role = "designer"
		events := captureRequestEvents(&s)
		var sent []codex.Request
		s.Provider = designStreamProvider(func(_ context.Context, req codex.Request) (codex.Response, error) {
			data, err := json.Marshal(req)
			if err != nil {
				return codex.Response{}, err
			}
			requests = append(requests, data)
			sent = append(sent, req)
			if req.Observer == nil {
				t.Fatal("missing main observer")
			}
			if emit {
				for _, e := range []codex.StreamEvent{{Op: "begin"}, replyFragment(`{"text":"preview"}`)} {
					if err := req.Observer(e); err != nil {
						return codex.Response{}, err
					}
				}
			}
			resp := response(call("reply", `{"text":"done"}`))
			resp.Usage = codex.Usage{Input: 100, CachedInput: 50, Output: 20}
			return resp, nil
		})
		r, err := Run(context.Background(), s)
		if err != nil {
			t.Fatal(err)
		}
		assertRequestRecords(t, *events, sent)
		results = append(results, r)
	}
	if !reflect.DeepEqual(results[0], results[1]) || string(requests[0]) != string(requests[1]) {
		t.Fatal("presentation changed request or result/usage")
	}
	for _, role := range []string{"implementer", "reviewer", "maestro", "briefer", "curator", "retro"} {
		l := &loop{spec: Spec{Role: role, Provider: designStreamProvider(func(_ context.Context, req codex.Request) (codex.Response, error) {
			if req.Observer != nil {
				t.Fatalf("role=%s observer installed", role)
			}
			return response(), nil
		})}}
		if _, err := l.complete(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("compaction", testDesignStreamCompaction)
}

func testDesignStreamCompaction(t *testing.T) {
	s, p := compactionSpec(t, 100000, 130000, deltaResponse(`{"notes":["checkpoint"]}`), response(call("reply", `{"text":"done"}`)))
	s.Role = "designer"
	queue := s.Provider
	var main, delta int
	s.Provider = designStreamProvider(func(ctx context.Context, req codex.Request) (codex.Response, error) {
		if req.Instructions == CheckpointInstructions {
			delta++
			if req.Observer != nil {
				t.Fatal("compaction observer exposed")
			}
		} else {
			main++
			if req.Observer == nil {
				t.Fatal("missing main observer")
			}
		}
		return queue.Complete(ctx, req)
	})
	s.Sink = func(string, json.RawMessage) error { return nil }
	r, err := Run(context.Background(), s)
	if err != nil || r.Kind != "reply" || delta != 1 || main != 1 || len(p.requests) != 2 {
		t.Fatalf("%+v %v delta=%d main=%d", r, err, delta, main)
	}
}

func TestDesignStreamTruncated(t *testing.T) {
	t.Parallel()
	for _, ending := range []string{`"}`, `","text":"duplicate"}`, `","bad":?}`} {
		t.Run(ending, func(t *testing.T) {
			r := newDesignStream(t)
			r.send(t, replyFragment(`{"text":"`+strings.Repeat("a", replyPrefixLimit-4)))
			r.send(t, replyFragment(`\uD83D`))
			if len(streamText(r.notes)) != replyPrefixLimit-4 {
				t.Fatal("split surrogate published")
			}
			r.send(t, replyFragment(`\uDE00`))
			if err := r.loop.stream.flush(); err != nil {
				t.Fatal(err)
			}
			if len(streamText(r.notes)) != replyPrefixLimit || !strings.HasSuffix(streamText(r.notes), "😀") {
				t.Fatal("boundary rune lost")
			}
			r.send(t, replyFragment("x"))
			if r.notes[len(r.notes)-1].Op != "truncated" || len(streamText(r.notes)) != replyPrefixLimit {
				t.Fatal("missing cap", r.notes[len(r.notes)-1])
			}
			count := len(r.notes)
			r.send(t, replyFragment("more"))
			if len(r.notes) != count {
				t.Fatal("truncated item kept writing")
			}
			r.send(t, replyFragment(ending))
			if ending != `"}` && (r.notes[len(r.notes)-1].Op != "reset" || streamText(r.notes) != "") {
				t.Fatal("invalid JSON after cap retained")
			}
			if err := r.loop.stream.close(); err != nil {
				t.Fatal(err)
			}
			for _, n := range r.notes {
				if !utf8.ValidString(n.Text) || len(n.Text) > replyPrefixLimit {
					t.Fatal("unsafe text")
				}
			}
		})
	}
	t.Run("commentary unicode", func(t *testing.T) {
		r := newDesignStream(t)
		for _, text := range []string{strings.Repeat("a", replyPrefixLimit-1) + "\xf0\x9f", "\x98\x80", "later"} {
			r.send(t, codex.StreamEvent{Op: "append", Kind: "text", Text: text})
		}
		if len(streamText(r.notes)) != replyPrefixLimit-1 || r.notes[len(r.notes)-1].Op != "truncated" {
			t.Fatal("commentary cap")
		}
	})
}

func TestDesignStreamExit(t *testing.T) {
	t.Parallel()
	for _, cause := range []string{"steer", "cancel", "budget", "failed", "incomplete"} {
		t.Run(cause, func(t *testing.T) {
			s, _ := testSpec(t)
			s.Role = "designer"
			events := captureRequestEvents(&s)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			checks, requests := 0, 0
			if cause == "steer" {
				s.ChatBoundary = func(context.Context) (bool, error) { checks++; return checks == 2, nil }
			}
			s.Provider = designStreamProvider(func(_ context.Context, req codex.Request) (codex.Response, error) {
				requests++
				if requests == 2 {
					return response(call("reply", `{"text":"valid"}`)), nil
				}
				for _, e := range []codex.StreamEvent{{Op: "begin"}, replyFragment(`{"text":"pending`)} {
					if err := req.Observer(e); err != nil {
						return codex.Response{}, err
					}
				}
				resp := response(call("reply", `{"text":"ignored"}`))
				switch cause {
				case "cancel":
					cancel()
					return codex.Response{}, ctx.Err()
				case "budget":
					s.Clock.(*fixedClock).advance(3 * time.Hour)
				case "failed", "incomplete":
					resp.Status = cause
				}
				return resp, nil
			})
			r, err := Run(ctx, s)
			checkDesignStreamExit(t, cause, requests, r, err)
			var last EventRecord
			for _, e := range *events {
				if e.Kind == Note && strings.Contains(e.Payload, `"design_stream":`) {
					last = e
				}
			}
			if !strings.Contains(last.Payload, `"op":"reset"`) {
				t.Fatalf("missing exit reset: %+v", *events)
			}
		})
	}
}

func checkDesignStreamExit(t *testing.T, cause string, requests int, r Result, err error) {
	switch cause {
	case "steer":
		if err != nil || r.Kind != "steered" || r.Maestro != nil {
			t.Fatalf("%+v %v", r, err)
		}
	case "cancel":
		assertFailure(t, err, "interrupted")
	case "budget":
		assertFailure(t, err, "budget_exhausted")
	case "failed":
		assertFailure(t, err, "provider_rejected")
	case "incomplete":
		if err != nil || requests != 2 || r.Maestro.Text != "valid" {
			t.Fatalf("%+v %v", r, err)
		}
	}
}

func TestDesignStreamSplitPrefix(t *testing.T) {
	t.Parallel()
	r := newDesignStream(t)
	raw := " \n" + `{"text":"가😀\\\"\uD83D\uDE00","draft_action":{"goal":"private"}}`
	for i := range len(raw) {
		r.send(t, replyFragment(raw[i:i+1]))
	}
	if err := r.loop.stream.flush(); err != nil {
		t.Fatal(err)
	}
	if got := streamText(r.notes); got != "가😀\\\"😀" {
		t.Fatalf("split preview=%q", got)
	}
	for _, n := range r.notes {
		if !utf8.ValidString(n.Text) || strings.Contains(n.Text, "private") {
			t.Fatal(n)
		}
	}
	r.send(t, replyFragment(`{"trailing":"invalid"}`))
	if streamText(r.notes) != "" {
		t.Fatal("malformed suffix retained preview")
	}
}

func TestDesignStreamAttemptReset(t *testing.T) {
	t.Parallel()
	r := newDesignStream(t)
	r.send(t, replyFragment(`{"text":"old`))
	r.send(t, codex.StreamEvent{Op: "invalidate"})
	if streamText(r.notes) != "" {
		t.Fatal("retry retained preview")
	}
	r.send(t, codex.StreamEvent{Op: "begin", Target: codex.TargetAccount{Provider: "xai", Model: "fallback"}})
	r.send(t, replyFragment(`{"text":"new`))
	r.send(t, codex.StreamEvent{Op: "append", Item: 2, Kind: "arguments", Name: "reply", Text: `{"text":"not first"}`})
	if streamText(r.notes) != "new" || r.notes[len(r.notes)-1].Attempt != 2 {
		t.Fatal(r.notes)
	}
	if err := r.loop.stream.finish(true); err != nil {
		t.Fatal(err)
	}
	if streamText(r.notes) != "" {
		t.Fatal("incomplete retained preview")
	}
	var req codex.Request
	if err := r.loop.designObserver(&req); err != nil {
		t.Fatal(err)
	}
	r.send(t, codex.StreamEvent{Op: "begin"})
	r.send(t, replyFragment(`{"text":"third`))
	last := r.notes[len(r.notes)-1]
	if last.Request != 2 || last.Attempt != 1 || last.Item != 1 {
		t.Fatal(last)
	}
}
