package session_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
)

func TestResumeRequestAndRecall(t *testing.T) {
	synctest.Test(t, testResumeRequestAndRecall)
}

func testResumeRequestAndRecall(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	api := &sessionAPI{window: 100}
	var want codex.Request
	turn := 0
	api.send = func(_ context.Context, r codex.Request) (codex.Response, error) {
		turn++
		switch turn {
		case 1:
			thinking := codex.Item{Kind: "reasoning", ReasoningAccount: "other", Raw: json.RawMessage(`{"type":"thinking","thinking":"plan","signature":"sig"}`)}
			return answer(5, thinking, call("r", "read", `{"path":"a"}`)), nil
		case 2:
			return answer(10, assistant("검토 중")), nil
		default:
			want = r
			cancel()
			return codex.Response{Tried: []codex.Tried{{Usage: codex.Usage{Input: 5, Output: 3, CachedInput: 4}}}}, ctx.Err()
		}
	}
	s := implementerSession(t, api, new(worker))
	s.Brief, s.AgentsMD = "고정 입력", "처음 규칙"
	s.Tools.Harness = []session.HarnessTool{harnessTool()}
	inbox := make(chan session.Message, 1)
	inbox <- session.Message{From: "coordinator", Text: "다시 찾을 낱말"}
	s.Inbox = inbox
	if res, err := session.Run(ctx, s); !errors.Is(err, context.Canceled) || res.Reason != session.Canceled {
		t.Fatal(res, err)
	}

	log := transcriptLines(t, s.Transcript)
	old := log[slices.IndexFunc(log, func(l line) bool { return l.Source == "coordinator" })]
	p := &provider{replies: []codex.Response{
		reply(call("id", "recall", fmt.Sprintf(`{"id":%d}`, old.ID)), call("word", "recall", `{"word":"낱말"}`)),
		reply(call("done", "handoff", "{}")),
	}}
	s.Resume, s.Provider, s.Contract, s.AgentsMD, s.Brief = true, p, "", "새 규칙", "새 입력"
	time.Sleep(12 * time.Minute)
	s.AfterTool = func(call, _ codex.Item) error {
		if call.CallID == "id" {
			time.Sleep(34 * time.Second)
		}
		return nil
	}
	rebound := false
	s.Tools.Harness = []session.HarnessTool{{ToolSpec: codex.ToolSpec{Name: "handoff"}, Run: func(context.Context, json.RawMessage) (string, session.Reason, error) {
		rebound = true
		return "새 실행 함수", "handoff", nil
	}}}
	if res, err := session.Run(t.Context(), s); err != nil || res.Reason != "handoff" || !rebound || res.Usage != (codex.Usage{}) {
		t.Fatal(res, err, rebound)
	}
	if !reflect.DeepEqual(p.requests[0], want) {
		t.Fatalf("resumed request differs\ngot %+v\nwant %+v", p.requests[0], want)
	}
	out := outputs(p.requests[1])
	if out["id"] != string(old.Item) || !strings.Contains(out["word"], fmt.Sprintf("#%d ", old.ID)) ||
		!strings.HasSuffix(out["word"], "\nusage: input=0/1000 compact=0% session=23 cached=55% elapsed=12m34s") {
		t.Fatal(out)
	}
	transcriptLines(t, s.Transcript)
	// A harness end also leaves its final output in the next request.
	p = &provider{replies: []codex.Response{reply(report("done"))}}
	s.Provider = p
	if res, err := session.Run(t.Context(), s); err != nil || res.Reason != session.Reported || toolBody(t, outputs(p.requests[0])["done"]) != "새 실행 함수" {
		t.Fatal(res, err)
	}
}

func TestResumeCompaction(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	api := &sessionAPI{window: 100}
	var want codex.Request
	turn, memos := 0, 0
	api.send = func(_ context.Context, r codex.Request) (codex.Response, error) {
		if isMemo(r) {
			memos++
			return answer(1, assistant(fmt.Sprintf(`{"discarded":["버림%d"]}`, memos))), nil
		}
		turn++
		switch turn {
		case 1:
			return answer(10, call("old", "shell", `{"command":"dir"}`)), nil
		case 2:
			return answer(81, call("latest", "read", `{"path":"file"}`)), nil
		case 3:
			want = r
			cancel()
			return codex.Response{}, ctx.Err()
		case 4:
			if !reflect.DeepEqual(r, want) || len(r.Items) != 4 || r.Items[2].CallID != "latest" || outputs(r)["old"] != "" || !strings.Contains(r.Items[1].Text, "버림1") {
				t.Fatal("compacted request changed or restored the old tail")
			}
			return answer(81, call("last", "read", `{"path":"file"}`)), nil
		default:
			if !strings.Contains(outputs(r)["last"], "\nusage: input=81/100 compact=101% session=173 cached=49% elapsed=") {
				t.Fatal(outputs(r)["last"])
			}
			if len(r.Items) != 4 || !strings.Contains(r.Items[1].Text, "버림1") || !strings.Contains(r.Items[1].Text, "버림2") {
				t.Fatal("merge lost original segment sources")
			}
			return answer(1, report("done")), nil
		}
	}
	s := implementerSession(t, api, new(worker))
	s.Brief = "goal"
	inbox := make(chan session.Message, 1)
	inbox <- session.Message{From: "human", Text: strings.Repeat("원문", 3000)}
	s.Inbox = inbox
	if res, err := session.Run(ctx, s); !errors.Is(err, context.Canceled) || res.Reason != session.Canceled {
		t.Fatal(res, err)
	}
	s.Resume = true
	if res, err := session.Run(t.Context(), s); err != nil || res.Reason != session.Reported || memos != 2 {
		t.Fatal(res, err, memos)
	}
}

type interruptedWorker struct {
	worker
	cancel context.CancelFunc
}

func (w *interruptedWorker) Run(ctx context.Context, _ sandbox.Command) (sandbox.Result, error) {
	w.cancel()
	return sandbox.Result{}, ctx.Err()
}

func TestResumeInterruptedCalls(t *testing.T) {
	const lost = "error: 하네스가 다시 시작되어 이 호출의 결과를 알 수 없다. 필요하면 다시 부른다."
	for _, name := range []string{"shell", "handoff"} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			p := &provider{replies: []codex.Response{reply(call("known", "read", `{"path":"a"}`), call("first", name, `{"command":"dir"}`), call("second", "handoff", "{}"))}}
			s := implementerSession(t, p, &interruptedWorker{cancel: cancel})
			h := harnessTool()
			h.Run = func(context.Context, json.RawMessage) (string, session.Reason, error) {
				cancel()
				return "canceled", "", ctx.Err()
			}
			s.Tools.Harness = []session.HarnessTool{h}
			if res, err := session.Run(ctx, s); !errors.Is(err, context.Canceled) || res.Reason != session.Canceled {
				t.Fatal(res, err)
			}
			p = &provider{replies: []codex.Response{reply(report("done"))}}
			fresh := new(worker)
			s.Resume, s.Provider, s.Tools.Executor = true, p, fresh
			h.Run = func(context.Context, json.RawMessage) (string, session.Reason, error) {
				t.Fatal("re-executed call")
				return "", "", nil
			}
			s.Tools.Harness = []session.HarnessTool{h}
			if res, err := session.Run(t.Context(), s); err != nil || res.Reason != session.Reported {
				t.Fatal(res, err)
			}
			out := outputs(p.requests[0])
			if out["known"] != "원문\n" || out["first"] != lost || out["second"] != lost || len(fresh.calls) != 0 {
				t.Fatal(out, fresh.calls)
			}
			var ids []string
			for _, l := range transcriptLines(t, s.Transcript) {
				if l.Source == "tool_output" {
					var item codex.Item
					if err := json.Unmarshal(l.Item, &item); err != nil {
						t.Fatal(err)
					}
					if item.Output == lost {
						ids = append(ids, item.CallID)
					}
				}
			}
			if !slices.Equal(ids, []string{"first", "second"}) {
				t.Fatal(ids)
			}
		})
	}
}

func TestResumeTornLine(t *testing.T) {
	for _, source := range []string{"model", "tool_output"} {
		t.Run(source, func(t *testing.T) {
			p := &provider{replies: []codex.Response{reply(call("one", "read", `{"path":"x"}`), report("done"))}}
			s := implementerSession(t, p, new(worker))
			if res, err := session.Run(t.Context(), s); err != nil || res.Reason != session.Reported {
				t.Fatal(res, err)
			}
			data, err := os.ReadFile(s.Transcript)
			if err != nil {
				t.Fatal(err)
			}
			needle := []byte(`"source":"` + source + `"`)
			offset := bytes.LastIndex(data, needle)
			if offset < 0 {
				t.Fatal("missing source", source)
			}
			start := bytes.LastIndexByte(data[:offset], '\n') + 1
			if err := os.Truncate(s.Transcript, int64(offset+len(needle))); err != nil {
				t.Fatal(err)
			}
			p = &provider{replies: []codex.Response{reply(report("done"))}}
			s.Provider, s.Resume = p, true
			if res, err := session.Run(t.Context(), s); err != nil || res.Reason != session.Reported {
				t.Fatal(res, err)
			}
			out := outputs(p.requests[0])
			if len(out) != 2 || !strings.HasPrefix(out["end"], "error:") {
				t.Fatal(out)
			}
			after, err := os.ReadFile(s.Transcript)
			if err != nil || !bytes.HasPrefix(after, data[:start]) {
				t.Fatal("complete lines changed", err)
			}
			transcriptLines(t, s.Transcript)
		})
	}
}

func TestResumeBackground(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := &provider{replies: []codex.Response{reply(call("a", "shell", `{"command":"server","background":true}`))}}
	s := implementerSession(t, p, new(worker))
	s.AfterTool = func(c, out codex.Item) error { cancel(); return nil }
	if res, err := session.Run(ctx, s); !errors.Is(err, context.Canceled) || res.Reason != session.Canceled {
		t.Fatal(res, err)
	}
	w := new(worker)
	api := &sessionAPI{window: 1000}
	n := 0
	var id string
	api.send = func(_ context.Context, r codex.Request) (codex.Response, error) {
		n++
		switch n {
		case 1:
			return answer(1, call("new", "shell", `{"command":"again","background":true}`)), nil
		case 2:
			id = strings.TrimPrefix(toolBody(t, outputs(r)["new"]), "id=")
			if id == "42" || id == "" {
				t.Fatal(id)
			}
			return answer(1, call("old", "shell_output", `{"id":42}`), call("stop", "shell_stop", `{"id":42}`), call("live", "shell_output", `{"id":`+id+`}`)), nil
		default:
			out := outputs(r)
			for _, c := range []string{"old", "stop"} {
				if !strings.HasPrefix(out[c], "error:") || !strings.Contains(out[c], "끊겼다") {
					t.Fatal(out)
				}
			}
			if !strings.Contains(out["live"], "listening") {
				t.Fatal(out)
			}
			return answer(1, report("done")), nil
		}
	}
	s.Resume, s.Provider, s.Tools.Executor, s.AfterTool = true, api, w, nil
	if res, err := session.Run(t.Context(), s); err != nil || res.Reason != session.Reported || !slices.Equal(w.calls, []string{"background again", "output 42", "stop 42"}) {
		t.Fatal(res, err, w.calls)
	}
}

func TestResumeMissingNewline(t *testing.T) {
	p := &provider{replies: []codex.Response{reply(report("done"))}}
	s := implementerSession(t, p, new(worker))
	if _, err := session.Run(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(s.Transcript)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(s.Transcript, info.Size()-1); err != nil {
		t.Fatal(err)
	}
	s.Resume = true
	p.replies = []codex.Response{reply(report("done"))}
	if _, err := session.Run(t.Context(), s); err != nil || toolBody(t, outputs(p.requests[1])["end"]) != "ok" {
		t.Fatal("complete final output lost", err)
	}
	transcriptLines(t, s.Transcript)
}

func TestResumeNoProgress(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	api := &sessionAPI{window: 100}
	turn := 0
	api.send = func(context.Context, codex.Request) (codex.Response, error) {
		turn++
		if turn == 3 {
			cancel()
			return codex.Response{}, ctx.Err()
		}
		return answer(1, assistant("진행 중")), nil
	}
	s := implementerSession(t, api, new(worker))
	if res, err := session.Run(ctx, s); !errors.Is(err, context.Canceled) || res.Reason != session.Canceled {
		t.Fatal(res, err)
	}
	p := &provider{replies: []codex.Response{reply(assistant("계속"))}}
	s.Resume, s.Provider = true, p
	if res, err := session.Run(t.Context(), s); err != nil || res.Reason != session.NoProgress || len(p.requests) != 1 {
		t.Fatal(res, err)
	}
}

func TestResumePendingMemo(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	memoRequests := 0
	api := &sessionAPI{window: 100}
	turn := 0
	api.send = func(ctx context.Context, r codex.Request) (codex.Response, error) {
		if isMemo(r) {
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		}
		turn++
		if turn == 1 {
			return answer(65, call("r", "read", `{"path":"a"}`)), nil
		}
		cancel()
		return codex.Response{}, ctx.Err()
	}
	s := implementerSession(t, api, new(worker))
	s.Record = func(e session.Event) {
		if e.Memo && e.Request != nil {
			memoRequests++
		}
	}
	if res, err := session.Run(ctx, s); !errors.Is(err, context.Canceled) || res.Reason != session.Canceled || memoRequests != 1 {
		t.Fatal(res, err)
	}
	api.send = func(_ context.Context, r codex.Request) (codex.Response, error) {
		if isMemo(r) {
			return answer(1, assistant("{}")), nil
		}
		if len(r.Items) != 2 || r.Preferred.Account != "other" {
			t.Fatal(r)
		}
		return answer(1, report("done")), nil
	}
	s.Resume = true
	if res, err := session.Run(t.Context(), s); err != nil || res.Reason != session.Reported || memoRequests != 2 {
		t.Fatal(res, err)
	}
}

func TestResumeImageAfterOutput(t *testing.T) {
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	w := &imageWorker{data: pngData.Bytes()}
	p := &provider{replies: []codex.Response{reply(call("img", "read", `{"path":"pic.png"}`), call("tail", "read", `{"path":"text"}`))}}
	s := implementerSession(t, p, w)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.AfterTool = func(_, _ codex.Item) error { cancel(); return nil }
	if res, err := session.Run(ctx, s); !errors.Is(err, context.Canceled) || res.Reason != session.Canceled {
		t.Fatal(res, err)
	}
	p = &provider{replies: []codex.Response{reply(report("done"))}}
	s.Resume, s.Provider, s.Tools.Executor, s.AfterTool = true, p, new(worker), nil
	if res, err := session.Run(t.Context(), s); err != nil || res.Reason != session.Reported {
		t.Fatal(res, err)
	}
	items := p.requests[0].Items
	last := items[len(items)-1]
	if len(items) != 5 || items[3].CallID != "tail" || last.Text != "pic.png" || len(last.Images) != 1 || !bytes.Equal(last.Images[0].Data, w.data) {
		t.Fatal("missing image after tool outputs")
	}
}

func TestResumeFileMode(t *testing.T) {
	p := &provider{replies: []codex.Response{reply(report("done"))}}
	s := implementerSession(t, p, new(worker))
	s.Resume = true
	if _, err := session.Run(t.Context(), s); !errors.Is(err, os.ErrNotExist) || len(p.requests) != 0 {
		t.Fatal(err, len(p.requests))
	}
	s.Resume = false
	if _, err := session.Run(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Run(t.Context(), s); !errors.Is(err, os.ErrExist) || len(p.requests) != 1 {
		t.Fatal(err, len(p.requests))
	}
	s.Resume = true
	p.replies = []codex.Response{reply(report("done"))}
	if _, err := session.Run(t.Context(), s); err != nil || toolBody(t, outputs(p.requests[1])["end"]) != "ok" {
		t.Fatal(err)
	}
}
