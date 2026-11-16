package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesignStream(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"DesignStream", checkDesignStream},
		{"DesignStreamInvalidReply", checkDesignStreamInvalidReply},
		{"DesignStreamAttemptReset", checkDesignStreamAttemptReset},
		{"MixedCallStream", checkMixedCallStream},
		{"SummaryAcrossRequests", checkSummaryAcrossRequests},
		{"SummaryCleanup", checkSummaryCleanup},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkDesignStream(t *testing.T) {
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
			replyFragment(`{"text":"미리`),
		} {
			if err := req.Observer(e); err != nil {
				return codex.Response{}, err
			}
		}
		if streamText(notes) != "미리" || records[len(records)-1].Kind != Note {
			err := fmt.Errorf("preview not visible before terminal: %+v", records)
			t.Error(err)
			return codex.Response{}, err
		}
		if err := req.Observer(replyFragment(` 보기"}`)); err != nil {
			return codex.Response{}, err
		}
		return response(call("reply", `{"text":"검증한 최종 답"}`)), nil
	})
	r, err := Run(context.Background(), s)
	if err != nil || r.Kind != "reply" || r.Reply == nil || r.Reply.Text != "검증한 최종 답" {
		t.Fatalf("%+v %v", r, err)
	}
	checkDesignStreamResult(t, records, notes)
}

func checkDesignStreamInvalidReply(t *testing.T) {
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
						err := fmt.Errorf("invalid preview retained: %+v", notes)
						t.Error(err)
						return codex.Response{}, err
					}
					return response(call("reply", `{"text":"valid"}`)), nil
				}
				if err := req.Observer(codex.StreamEvent{Op: "begin"}); err != nil {
					return codex.Response{}, err
				}
				if err := req.Observer(codex.StreamEvent{Op: "append", Kind: "summary", Item: 0, Text: "summary"}); err != nil {
					return codex.Response{}, err
				}
				if err := req.Observer(replyFragment(`{"text":"preview`)); err != nil {
					return codex.Response{}, err
				}
				if streamText(notes) != "summarypreview" {
					err := fmt.Errorf("unexpected preview: %+v", notes)
					t.Error(err)
					return codex.Response{}, err
				}
				if err := req.Observer(replyFragment(strings.TrimPrefix(raw, `{"text":"preview`))); err != nil {
					return codex.Response{}, err
				}
				return response(call("reply", raw)), nil
			})
			r, err := Run(context.Background(), s)
			if err != nil || n != 2 || r.Reply == nil || r.Reply.Text != "valid" || notes[len(notes)-1].Op != "reset" {
				t.Fatalf("%+v %v %+v", r, err, notes)
			}
		})
	}
}

func checkMixedCallStream(t *testing.T) {
	t.Parallel()
	for _, fragments := range []bool{false, true} {
		t.Run(fmt.Sprint(fragments), func(t *testing.T) {
			t.Parallel()
			folder := t.TempDir()
			path := filepath.Join(folder, "memory")
			s, _ := testSpec(t)
			s.Role = "designer"
			s.Assistant = newAssistantLoop(t, folder).spec.Assistant
			s.Assistant.MemoryDir, s.Assistant.Tainted = folder, true
			s.Assistant.Review = func(context.Context, AssistantAsk) (map[string]float64, error) {
				return map[string]float64{"destructive": 1}, nil
			}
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
			asked, resets := 0, 0
			s.Assistant.Ask = func(context.Context, AssistantAsk) string {
				asked++
				if streamText(notes) != "working" {
					t.Error("reply visible at approval, or ended commentary lost", notes)
				}
				for _, n := range notes {
					if n.Kind == "reply" && n.Op == "reset" {
						resets++
					}
				}
				if want := map[bool]int{false: 1}[fragments]; resets != want {
					t.Errorf("reply resets before approval = %d, want %d", resets, want)
				}
				return "deny"
			}
			write := call("write_file", string(choiceJSON(t, map[string]string{"path": path, "content": "new"})))
			requests := 0
			s.Provider = designStreamProvider(func(_ context.Context, req codex.Request) (codex.Response, error) {
				requests++
				events := []codex.StreamEvent{{Op: "begin"}}
				if requests == 1 {
					events = append(events, codex.StreamEvent{Op: "append", Kind: "summary", Item: 0, Text: "working"})
					if fragments {
						events = append(events, codex.StreamEvent{Op: "append", Kind: "arguments", Name: "write_file", Item: 2, Text: `{"path":`})
					}
				}
				events = append(events, replyFragment(`{"text":"candidate"}`))
				for _, e := range events {
					if err := req.Observer(e); err != nil {
						return codex.Response{}, err
					}
				}
				if requests == 1 {
					if fragments {
						for _, n := range notes {
							if n.Kind == "reply" {
								t.Error("mixed reply streamed", notes)
							}
						}
					} else if streamText(notes) != "workingcandidate" {
						t.Error("fixture did not publish reply candidate", notes)
					}
					return response(write, call("reply", `{"text":"premature"}`)), nil
				}
				if streamText(notes) != "candidate" {
					t.Error("new response still withheld", notes)
				}
				return response(call("reply", `{"text":"final"}`)), nil
			})
			r, err := Run(t.Context(), s)
			if err != nil || requests != 2 || asked != 1 || r.Reply == nil || r.Reply.Text != "final" {
				t.Fatal(r, err, requests, asked)
			}
		})
	}
}

func checkDesignStreamAttemptReset(t *testing.T) {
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

func checkSummaryAcrossRequests(t *testing.T) {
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
	requests := 0
	s.Provider = designStreamProvider(func(_ context.Context, req codex.Request) (codex.Response, error) {
		requests++
		if requests == 2 && streamText(notes) != "first\n\nparagraph" {
			err := fmt.Errorf("next request cleared summary: %+v", notes)
			t.Error(err)
			return codex.Response{}, err
		}
		for _, e := range []codex.StreamEvent{
			{Op: "begin"},
			{Op: "append", Kind: "summary", Item: 0, Text: "first"},
			{Op: "append", Kind: "summary", Item: 0, Part: 1, Text: "paragraph"},
			replyFragment(`{"text":"candidate"}`),
		} {
			if err := req.Observer(e); err != nil {
				return codex.Response{}, err
			}
		}
		if requests == 1 {
			return response(), nil
		}
		return response(call("reply", `{"text":"final"}`)), nil
	})
	result, err := Run(context.Background(), s)
	if err != nil || requests != 2 || result.Kind != "reply" || streamText(notes) != "first\n\nparagraphfirst\n\nparagraph" {
		t.Fatalf("%+v %v %+v", result, err, notes)
	}
	for _, n := range notes {
		if n.Kind == "commentary" && n.Op == "reset" {
			t.Fatal("ended commentary reset", notes)
		}
	}
}

func checkSummaryCleanup(t *testing.T) {
	for _, boundary := range []string{"invalidate", "begin", "incomplete", "unfinished"} {
		t.Run(boundary, func(t *testing.T) {
			r := newDesignStream(t)
			r.send(t, codex.StreamEvent{Op: "append", Kind: "summary", Text: "discard"})
			r.send(t, replyFragment(`{"text":"candidate"}`))
			if streamText(r.notes) != "discardcandidate" {
				t.Fatal("summary and reply were not visible before cleanup", r.notes)
			}
			if boundary != "unfinished" {
				if err := r.loop.stream.finish(false); err != nil {
					t.Fatal(err)
				}
			}
			var err error
			switch boundary {
			case "invalidate", "begin":
				r.send(t, codex.StreamEvent{Op: boundary})
			case "incomplete":
				err = r.loop.stream.finish(true)
			case "unfinished":
				var req codex.Request
				err = r.loop.designObserver(&req)
			}
			if err != nil || streamText(r.notes) != "" {
				t.Fatalf("%v %+v", err, r.notes)
			}
		})
	}
}

func (p designStreamProvider) Complete(ctx context.Context, req codex.Request) (codex.Response, error) {
	return p(ctx, req)
}

type designStreamProvider func(context.Context, codex.Request) (codex.Response, error)

func replyFragment(text string) codex.StreamEvent {
	return codex.StreamEvent{Op: "append", Item: 1, ItemID: "same", Kind: "arguments", Name: "reply", Text: text}
}

func streamText(notes []designStreamNote) string {
	type address struct {
		request, attempt, item int
		kind                   string
	}
	texts := map[address]string{}
	var order []address
	for _, n := range notes {
		key := address{n.Request, n.Attempt, n.Item, n.Kind}
		if n.Op == "begin" {
			order = append(order, key)
		}
		if n.Op == "append" {
			texts[key] += n.Text
		}
		if n.Op == "reset" {
			delete(texts, key)
		}
	}
	var text string
	for _, key := range order {
		text += texts[key]
	}
	return text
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

type designStreamRig struct {
	loop  *loop
	clock *fixedClock
	notes []designStreamNote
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

func (r *designStreamRig) send(t *testing.T, event codex.StreamEvent) {
	if err := r.loop.stream.observe(event); err != nil {
		t.Fatal(err)
	}
}
