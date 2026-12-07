package session_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	authprovider "github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type sessionAPI struct {
	provider
	send   func(context.Context, codex.Request) (codex.Response, error)
	resize func() (int, int, error)
	window int
}

func (p *sessionAPI) Complete(ctx context.Context, r codex.Request) (codex.Response, error) {
	return p.send(ctx, r)
}
func (p *sessionAPI) Window(_ context.Context, provider, model string) (int, error) {
	if provider != "actual" || model != "fallback" {
		return 0, errors.New("window requested for wrong model")
	}
	return p.window, nil
}
func (p *sessionAPI) RefreshWindow(_ context.Context, provider, model string) (int, int, error) {
	if provider != "actual" || model != "fallback" {
		return 0, 0, errors.New("wrong refresh target")
	}
	return p.resize()
}
func answer(input int, items ...codex.Item) codex.Response {
	r := reply(items...)
	r.Provider, r.Model, r.Account = "actual", "fallback", "other"
	r.Usage.Input, r.Usage.CachedInput = input, input/2
	return r
}
func isMemo(r codex.Request) bool {
	return len(r.Items) > 0 && strings.HasPrefix(r.Items[len(r.Items)-1].Text, "작업 메모를")
}
func assistant(text string) codex.Item {
	return codex.Item{Kind: "message", Role: "assistant", Text: text}
}

type line struct {
	ID     int
	Source string
	Item   json.RawMessage
	Usage  string
}

func transcriptLines(t *testing.T, path string) []line {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var lines []line
	for row := range strings.SplitSeq(strings.TrimSpace(string(raw)), "\n") {
		var l line
		if err := json.Unmarshal([]byte(row), &l); err != nil || l.ID != len(lines)+1 {
			t.Fatalf("line %d: %v %s", len(lines)+1, err, row)
		}
		lines = append(lines, l)
	}
	return lines
}

func TestPrefetchAndRecall(t *testing.T) {
	path := filepath.Join(testdir.New(t), "session.jsonl")
	inbox := make(chan session.Message, 2)
	inbox <- session.Message{From: "human", Text: "지켜야 할\n원문 그대로 <&>"}
	inbox <- session.Message{From: "coordinator", Text: "answer  두 칸"}
	close(inbox)
	var ordinary []codex.Request
	var memoReq codex.Request
	var selected, removed line
	started, release := make(chan struct{}), make(chan struct{})
	api := &sessionAPI{window: 100}
	api.send = func(ctx context.Context, r codex.Request) (codex.Response, error) {
		if isMemo(r) {
			memoReq = r
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
			note := fmt.Sprintf(`{"plan":"계획","discarded":[],"next":"다음","keep":[%d,99999]}`, selected.ID)
			return answer(7, assistant(note), call("ignore", "shell", `{"command":"ignored"}`)), nil
		}
		ordinary = append(ordinary, r)
		switch len(ordinary) {
		case 1:
			return answer(60, call("old", "read", `{"path":"log"}`), call("keep", "read", `{"path":"keep"}`)), nil
		case 2:
			select {
			case <-started:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
			for _, l := range transcriptLines(t, path) {
				if l.Source == "tool_output" {
					removed, selected = selected, l
				}
			}
			close(release)
			return answer(81, call("recent", "shell", `{"command":"dir"}`)), nil
		case 3:
			return answer(10, call("find", "recall", fmt.Sprintf(`{"id":%d}`, selected.ID)),
				call("search", "recall", `{"word":"원문"}`)), nil
		default:
			return answer(5, report("done")), nil
		}
	}
	var comp []session.Compaction
	var memoResponses int
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	w := new(worker)
	res, err := session.Run(ctx, session.Session{Role: "implementer", Contract: "contract", Transcript: path, Brief: "task", Inbox: inbox, Provider: api, Tools: session.Tools{Executor: w}, Record: func(e session.Event) {
		if e.Compaction != nil {
			comp = append(comp, *e.Compaction)
		}
		if e.Response != nil && e.Memo {
			memoResponses++
		}
	}})
	if err != nil || res.Reason != session.Reported || memoResponses != 1 || res.Usage.Input != 163 {
		t.Fatalf("%+v %v, memo responses %d", res, err, memoResponses)
	}
	if len(comp) != 1 || !comp[0].Prefetched || !slices.Contains(comp[0].Empty, "hypothesis") || !slices.Equal(comp[0].Dropped, []int{99999}) {
		t.Fatal(comp)
	}
	checkTranscript(t, path, ordinary[0], comp[0])
	checkMemoPrefix(t, ordinary, memoReq)
	if selected.Usage == "" || removed.Usage != "" || strings.Contains(string(selected.Item), "usage:") ||
		outputs(ordinary[1])["keep"] != "원문\n\n"+selected.Usage {
		t.Fatalf("tool output rows: kept %+v, removed %+v", selected, removed)
	}
	checkRecalledTail(t, ordinary, selected, removed, w.calls)
	lines := transcriptLines(t, path)
	if lines[len(lines)-1].Source != "tool_output" {
		t.Fatal("terminal tool output missing")
	}
}

func checkTranscript(t *testing.T, path string, req codex.Request, comp session.Compaction) {
	t.Helper()
	view, err := session.ReadTranscript(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if view.Head.ContractBytes != len(req.Instructions) || view.Head.ToolCount != len(req.Tools) || len(view.Segments) != 1 || len(view.Commands) != 1 || len(view.Tail) == 0 {
		t.Fatalf("transcript summary: %+v", view)
	}
	seg := view.Segments[0]
	if seg.First != comp.First || seg.Last != comp.Last || seg.Reads != 2 || seg.Memo.Plan != "계획" || !slices.Equal(seg.Dropped, comp.Dropped) || !slices.Equal(seg.Empty, comp.Empty) || view.Commands[0].Command != "dir" || view.Tail[0].ID <= seg.Last {
		t.Fatalf("transcript segment or tail: %+v", view)
	}
}

func checkMemoPrefix(t *testing.T, ordinary []codex.Request, memoReq codex.Request) {
	t.Helper()
	a, b, c, d := ordinary[0], ordinary[1], ordinary[2], ordinary[3]
	if !reflect.DeepEqual(a.Items, b.Items[:len(a.Items)]) || !reflect.DeepEqual(c.Items, d.Items[:len(c.Items)]) {
		t.Fatal("ordinary prefix changed")
	}
	if !reflect.DeepEqual(memoReq.Items[:len(memoReq.Items)-1], b.Items) || !reflect.DeepEqual(memoReq.Tools, b.Tools) || memoReq.Instructions != b.Instructions || memoReq.RunID != c.RunID || memoReq.Preferred != b.Preferred || b.Preferred.Account != "other" {
		t.Fatal("memo prefix or routing changed")
	}
}
func checkRecalledTail(t *testing.T, ordinary []codex.Request, selected, removed line, calls []string) {
	t.Helper()
	a, c, d := ordinary[0], ordinary[2], ordinary[3]
	if !reflect.DeepEqual(a.Items[:1], c.Items[:1]) || !slices.Equal(c.LongCache, []int{0, 1}) || len(c.Items) != 4 || c.Items[2].CallID != "recent" || c.Items[3].CallID != "recent" {
		t.Fatal(c.Items)
	}
	for _, want := range []string{"지켜야 할\n원문 그대로 <&>", "answer  두 칸", string(selected.Item)} {
		if !strings.Contains(c.Items[1].Text, want) {
			t.Fatalf("missing %q in %s", want, c.Items[1].Text)
		}
	}
	if strings.Contains(c.Items[1].Text, string(removed.Item)) || strings.Contains(c.Items[1].Text, "usage:") {
		t.Fatal("unexpected output or usage line in memory")
	}
	if outputs(d)["find"] != string(selected.Item) || !strings.Contains(outputs(d)["search"], fmt.Sprintf("#%d ", removed.ID)) || !slices.Equal(calls, []string{"read log", "read keep", "shell dir"}) {
		t.Fatal(outputs(d), calls)
	}
}
func TestSegmentMerge(t *testing.T) {
	for _, merge := range []bool{false, true} {
		t.Run(fmt.Sprint(merge), func(t *testing.T) {
			var requests []codex.Request
			var comp []session.Compaction
			var memos int
			person := "원문\n<&>"
			if merge {
				person = strings.Repeat(person, 3000)
			}
			inbox := make(chan session.Message, 1)
			inbox <- session.Message{From: "coordinator", Text: person}
			api := &sessionAPI{window: 100}
			api.send = func(_ context.Context, r codex.Request) (codex.Response, error) {
				if isMemo(r) {
					memos++
					return answer(1, assistant(fmt.Sprintf(`{"plan":"plan%d","discarded":["old%d"],"hypothesis":"추정%d","next":"next%d","keep":[]}`, memos, memos, memos, memos))), nil
				}
				requests = append(requests, r)
				switch len(requests) {
				case 1, 3:
					return answer(10, call(fmt.Sprint(len(requests)), "shell", `{"command":"go test"}`)), nil
				case 2, 4:
					return answer(81, call(fmt.Sprint(len(requests)), "read", `{"path":"file.go"}`)), nil
				default:
					return answer(1, report("done")), nil
				}
			}
			w := &worker{shellResult: sandbox.Result{Exit: 7, Stopped: "stalled", Stderr: []byte("1\n2\n3\n4\nOMITTED")}}
			res, err := session.Run(t.Context(), session.Session{Role: "implementer", Contract: "contract", Transcript: filepath.Join(testdir.New(t), "log"), Inbox: inbox, Brief: "task", Provider: api, Tools: session.Tools{Executor: w}, Record: func(e session.Event) {
				if e.Compaction != nil {
					comp = append(comp, *e.Compaction)
				}
			}})
			if err != nil || res.Reason != session.Reported || memos != 2 || comp[len(comp)-1].Merged != merge {
				t.Fatalf("%+v %v memos %d comp %+v", res, err, memos, comp)
			}
			checkMemory(t, requests[2], requests[4], person, merge)
		})
	}
}

func checkMemory(t *testing.T, before, after codex.Request, person string, merge bool) {
	t.Helper()

	if !reflect.DeepEqual(before.Items[0], after.Items[0]) || !strings.Contains(after.Items[1].Text, person) || strings.Contains(after.Items[1].Text, "OMITTED") {
		t.Fatal("head, verbatim inbox or error lines")
	}
	if !merge {
		if !reflect.DeepEqual(before.Items[1], after.Items[1]) || after.LongCache[1] != 2 {
			t.Fatal("earlier segment rewritten")
		}
		return
	}
	memory := after.Items[1].Text
	if len(after.Items) != 4 || after.Items[2].CallID != "4" || after.Items[3].CallID != "4" || strings.Count(memory, "go test") != 1 || strings.Contains(memory, "plan1") {
		t.Fatal("bad merge or split turn")
	}
	for _, want := range []string{"old1", "old2", "plan2", "추정2", "next2", "stalled", `"exit_code":7`, "file.go"} {
		if !strings.Contains(memory, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestFailedMemo(t *testing.T) {
	n, memos := 0, 0
	api := &sessionAPI{window: 100}
	api.send = func(_ context.Context, r codex.Request) (codex.Response, error) {
		if isMemo(r) {
			memos++
			return codex.Response{}, errors.New("memo unavailable")
		}
		n++
		switch n {
		case 1:
			return answer(60, call("first", "write", `{"path":"saved","content":"ok"}`)), nil
		case 2:
			return answer(81, call("latest", "read", `{"path":"saved"}`)), nil
		default:
			if !strings.Contains(r.Items[1].Text, "saved") || strings.Contains(r.Items[1].Text, "# 모델 메모") || r.Items[2].CallID != "latest" {
				return codex.Response{}, errors.New("lost mechanical record or recent turn")
			}
			return answer(1, report("done")), nil
		}
	}
	path := filepath.Join(testdir.New(t), "log")
	var event session.Compaction
	res, err := session.Run(t.Context(), session.Session{Role: "implementer", Contract: "contract", Transcript: path, Brief: "task", Provider: api, Tools: session.Tools{Executor: new(worker)}, Record: func(e session.Event) {
		if e.Compaction != nil {
			event = *e.Compaction
		}
	}})
	if err != nil || res.Reason != session.Reported || memos != 2 || event.MemoError == "" || !event.Waited {
		t.Fatal(res, err, memos, event)
	}
	view, err := session.ReadTranscript(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if seg := view.Segments[0]; seg.MemoError != event.MemoError || !slices.Equal(seg.Changed, []string{"saved"}) {
		t.Fatal(seg)
	}
}

func TestBlockedMemoStopsSession(t *testing.T) {
	for _, closing := range []bool{false, true} {
		t.Run(fmt.Sprintf("while_closing_%v", closing), func(t *testing.T) {
			api := &sessionAPI{window: 100}
			memoStarted := make(chan struct{})
			calls := 0
			api.send = func(ctx context.Context, r codex.Request) (codex.Response, error) {
				if isMemo(r) {
					if closing {
						close(memoStarted)
						<-ctx.Done()
					}
					return codex.Response{}, authprovider.ErrAllBlocked
				}
				calls++
				if calls == 1 {
					return answer(65, call("start", "read", `{"path":"file"}`)), nil
				}
				if closing {
					<-memoStarted // Exercise an in-flight provider response during shutdown.
					return answer(10, report("done")), nil
				}
				<-ctx.Done()
				return codex.Response{}, ctx.Err()
			}
			res, err := session.Run(t.Context(), session.Session{Role: "implementer", Contract: "contract", Provider: api,
				Transcript: filepath.Join(testdir.New(t), "log"), Tools: session.Tools{Executor: new(worker)}})
			if !errors.Is(err, authprovider.ErrAllBlocked) || res.Reason != session.Failed || res.Report != nil {
				t.Fatalf("result %+v, error %v", res, err)
			}
		})
	}
}
func TestRefreshAfterOverflow(t *testing.T) {
	for _, size := range []int{100, 50, 0} {
		api := &sessionAPI{window: 100}
		api.resize = func() (int, int, error) {
			if size == 0 {
				return 100, 0, errors.New("offline")
			}
			api.window = size
			return 100, size, nil
		}
		var reqs []codex.Request
		api.send = func(_ context.Context, r codex.Request) (codex.Response, error) {
			if isMemo(r) {
				return answer(1, assistant("{}")), nil
			}
			reqs = append(reqs, r)
			switch len(reqs) {
			case 1:
				return answer(1, call("a", "read", `{"path":"a"}`)), nil
			case 2:
				return answer(45, call("b", "read", `{"path":"b"}`)), nil
			case 3:
				return answer(0), codex.ErrContextOverflow
			default:
				return answer(1, report("done")), nil
			}
		}
		var windows []session.WindowChange
		res, err := session.Run(t.Context(), session.Session{Role: "implementer", Contract: "contract", Transcript: filepath.Join(testdir.New(t), "log"), Brief: "task", Provider: api, Tools: session.Tools{Executor: new(worker)}, Record: func(e session.Event) {
			if e.Window != nil {
				windows = append(windows, *e.Window)
			}
		}})
		if err != nil || len(windows) != 1 || windows[0].Old != 100 || windows[0].New != size {
			t.Fatal(res, err, windows)
		}
		if size == 50 {
			if res.Reason != session.Reported || len(reqs) != 4 || !slices.Equal(reqs[3].LongCache, []int{0, 1}) || reqs[3].Items[2].CallID != "b" {
				t.Fatal(res, reqs)
			}
		} else if res.Reason != session.ContextFull || len(reqs) != 3 {
			t.Fatal(res, len(reqs))
		}
	}
}
