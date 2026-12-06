package session_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func (*provider) RefreshWindow(context.Context, string, string) (int, int, error) {
	return 1000, 1000, nil
}

func (*provider) Window(context.Context, string, string) (int, error) { return 1000, nil }

type provider struct {
	replies   []codex.Response
	requests  []codex.Request
	lastErr   error
	onRequest func(context.Context)
}

func (p *provider) Complete(ctx context.Context, req codex.Request) (codex.Response, error) {
	p.requests = append(p.requests, req)
	if p.onRequest != nil {
		p.onRequest(ctx)
	}
	if len(p.replies) == 0 {
		return codex.Response{}, errors.New("unexpected additional request")
	}
	r := p.replies[0]
	p.replies = p.replies[1:]
	if len(p.replies) == 0 {
		return r, p.lastErr
	}
	return r, nil
}

func (*worker) Spawn([]string, map[string]string, string, func([]byte)) (io.ReadWriteCloser, string, error) {
	return nil, "", errors.New("unexpected spawn")
}
func (*worker) FormatOutput(b []byte) ([]byte, error) { return b, nil }

type worker struct {
	stall       time.Duration
	calls       []string
	dir         string
	env         map[string]string
	timeout     time.Duration
	shellResult sandbox.Result
	shellErr    error
	editErr     error
}

func (w *worker) Run(_ context.Context, c sandbox.Command) (sandbox.Result, error) {
	w.calls = append(w.calls, "shell "+c.Line)
	w.dir, w.env, w.timeout, w.stall = c.Dir, c.Env, c.Timeout, c.Stall
	return w.shellResult, w.shellErr
}

func (*worker) Status(uint64) (sandbox.Result, bool, error) { return sandbox.Result{}, false, nil }

func (w *worker) ReadFile(path string, limit int64) ([]byte, error) {
	w.calls = append(w.calls, "read "+path)
	return []byte("원문\n"), nil
}

func (w *worker) WriteFile(path string, content []byte) error {
	w.calls = append(w.calls, fmt.Sprintf("write %s %q", path, content))
	return nil
}

func (w *worker) Edit(path, old, replacement string) error {
	w.calls = append(w.calls, fmt.Sprintf("edit %s %q %q", path, old, replacement))
	return w.editErr
}

func call(id, name, args string) codex.Item {
	return codex.Item{Kind: "function_call", CallID: id, Name: name, Arguments: args}
}

func reply(items ...codex.Item) codex.Response {
	return codex.Response{Status: "completed", Items: items}
}

func report(status string) codex.Item {
	return call("end", "report", fmt.Sprintf(`{"status":%q,"summary":"해석"}`, status))
}

func outputs(req codex.Request) map[string]string {
	byID := map[string]string{}
	for _, item := range req.Items {
		if item.Kind == "function_call_output" {
			byID[item.CallID] = item.Output
		}
	}
	return byID
}

var usageSuffix = regexp.MustCompile(`\nusage: input=\d+/\d+ compact=\d+% session=\d+ cached=\d+% elapsed=\S+$`)

func toolBody(t *testing.T, out string) string {
	t.Helper()
	pos := usageSuffix.FindStringIndex(out)
	if pos == nil {
		t.Fatalf("missing usage line in %q", out)
	}
	return out[:pos[0]]
}

func implementerSession(t *testing.T, p session.Provider, w session.Executor) session.Session {
	t.Helper()
	return session.Session{Role: "implementer", Contract: "contract", Provider: p, Tools: session.Tools{Executor: w}, Transcript: filepath.Join(testdir.New(t), "transcript.jsonl")}
}

func TestSession(t *testing.T) {
	reasoning := codex.Item{Kind: "reasoning", Raw: json.RawMessage(`{"type":"reasoning","id":"r"}`)}
	first := reply(call("1", "shell", `{"command":"go test","dir":"src","env":{"LANG":"ko"},"timeout_seconds":7}`),
		call("2", "read", `{"path":"a"}`), call("3", "write", `{"path":"b","content":"원문\n"}`),
		call("4", "edit", `{"path":"b","old":"원문","new":""}`), reasoning)
	second := reply(report("done"), call("late", "write", `{"path":"b","content":"too late"}`))
	first.Tried = []codex.Tried{{Usage: codex.Usage{Input: 4, Known: codex.UsageKnown{Input: true}}}}
	first.Usage = codex.Usage{Input: 79, Output: 3, CachedInput: 22, Known: codex.UsageKnown{Input: true, Output: true}}
	second.Usage = codex.Usage{Input: 9, Output: 1, CacheWrite5m: 2, CacheWrite1h: 3, Known: codex.UsageKnown{Input: true}}
	p := &provider{replies: []codex.Response{first, second}}
	w := &worker{shellResult: sandbox.Result{Stdout: []byte("out"), Stderr: []byte("err"), Exit: 9}}
	after := map[string]int{}
	var requests []codex.Request
	var responses []codex.Response
	s := session.Session{Role: "implementer", Transcript: filepath.Join(testdir.New(t), "transcript.jsonl"),
		Provider: p, Tools: session.Tools{Executor: w, Stall: 3 * time.Minute}, Contract: "세션 계약", AgentsMD: "rules A\n", ClaudeMD: "rules C\n", Brief: "task\n지난 회차\n",
		Record: func(e session.Event) {
			switch {
			case e.Request != nil:
				requests = append(requests, *e.Request)
			case e.Response != nil:
				responses = append(responses, *e.Response)
			case e.Item != nil:
				if strings.Contains(e.Item.Output, "usage:") {
					t.Fatalf("recorded output %q", e.Item.Output)
				}
			default:
				t.Fatal("empty record")
			}
		},
		AfterTool: func(c, out codex.Item) error {
			if c.CallID != out.CallID || out.Output == "" || strings.Contains(out.Output, "usage:") {
				t.Fatalf("callback pair %+v %+v", c, out)
			}
			after[c.CallID]++
			return nil
		},
	}
	result, err := session.Run(t.Context(), s)
	if err != nil || result.Reason != session.Reported || result.Report == nil || *result.Report != (session.Report{Status: "done", Summary: "해석"}) {
		t.Fatalf("result %+v, report %v, err %v", result, result.Report, err)
	}
	wantUsage := codex.Usage{Input: 92, Output: 4, CachedInput: 22, CacheWrite5m: 2, CacheWrite1h: 3, Known: codex.UsageKnown{Input: true}}
	if result.Usage != wantUsage {
		t.Fatalf("usage %+v, want %+v", result.Usage, wantUsage)
	}
	if len(p.requests) != 2 || !reflect.DeepEqual(requests, p.requests) || !reflect.DeepEqual(responses, []codex.Response{first, second}) {
		t.Fatal("requests or response records differ")
	}
	checkSessionRequest(t, requests[0], s)
	checkToolExchange(t, requests[1], first, w)
	want := map[string]int{"1": 1, "2": 1, "3": 1, "4": 1, "end": 1}
	if !maps.Equal(after, want) {
		t.Fatalf("AfterTool calls %v, want %v", after, want)
	}
}

func checkSessionRequest(t *testing.T, req codex.Request, s session.Session) {
	t.Helper()
	if req.Instructions != s.Contract {
		t.Fatalf("request settings %+v", req)
	}
	for i, want := range []string{"# AGENTS.md\n" + s.AgentsMD, "# CLAUDE.md\n" + s.ClaudeMD, s.Brief} {
		if len(req.Items) != 3 || req.Items[i].Role != "user" || req.Items[i].Text != want {
			t.Fatalf("prompt items %+v", req.Items)
		}
	}
	var names []string
	for _, tool := range req.Tools {
		names = append(names, tool.Name)
		if !json.Valid(tool.Parameters) {
			t.Fatalf("invalid %s schema", tool.Name)
		}
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"edit", "read", "recall", "report", "shell", "shell_output", "shell_stop", "write"}) {
		t.Fatalf("tools %v", names)
	}
}

func checkToolExchange(t *testing.T, req codex.Request, first codex.Response, w *worker) {
	t.Helper()
	if !reflect.DeepEqual(req.Items[3:8], first.Items) {
		t.Fatal("assistant items lost between turns")
	}
	wantOut := map[string]string{"1": "exit_code=9\nstdout:\nout\nstderr:\nerr", "2": "원문\n", "3": "ok", "4": "ok"}
	got := outputs(req)
	if !strings.HasPrefix(got["4"], "ok\nusage: input=79/1000 compact=9% session=86 cached=26% elapsed=") {
		t.Fatalf("last tool output %q", got["4"])
	}
	got["4"] = toolBody(t, got["4"])
	if !maps.Equal(got, wantOut) {
		t.Fatalf("tool outputs %v", got)
	}
	wantCalls := []string{"shell go test", "read a", `write b "원문\n"`, `edit b "원문" ""`}
	if !slices.Equal(w.calls, wantCalls) || w.dir != "src" || !maps.Equal(w.env, map[string]string{"LANG": "ko"}) || w.timeout != 7*time.Second || w.stall != 3*time.Minute {
		t.Fatalf("worker %+v", w)
	}
}

func TestTruncatedCallCanBeRetried(t *testing.T) {
	write := call("first", "write", `{"path":"a","content":"x"}`)
	incomplete := reply(write)
	incomplete.Status = "incomplete"
	write.CallID = "retry"
	p := &provider{replies: []codex.Response{incomplete, reply(write), reply(report("done"))}}
	w := &worker{}
	result, err := session.Run(t.Context(), implementerSession(t, p, w))
	if err != nil || result.Reason != session.Reported || !slices.Equal(w.calls, []string{`write a "x"`}) {
		t.Fatalf("result %+v, err %v, worker %v", result, err, w.calls)
	}
	if out := outputs(p.requests[1])["first"]; !strings.Contains(toolBody(t, out), "truncated") || !strings.Contains(out, "session=0 cached=0%") {
		t.Fatalf("missing retry diagnostic: %q", out)
	}
}

func TestToolErrorsReturnToModel(t *testing.T) {
	editErr := errors.New(`edit "a": expected exactly one occurrence`)
	bad := []codex.Item{
		call("unknown", "other", "{}"), call("broken", "shell", "{"), call("trailing", "write", `{"path":"a","content":"ok"}{}`),
		call("missing", "write", `{"path":"a"}`), call("null", "edit", `{"path":"a","old":"x","new":null}`),
		call("extra", "read", `{"path":"a","offset":1}`), call("badEnv", "shell", `{"command":"dir","env":{"X":null}}`),
		call("overflow", "shell", `{"command":"dir","timeout_seconds":99999999999}`),
		call("badStatus", "report", `{"status":"question","summary":"x"}`), call("blank", "report", `{"status":"done","summary":" "}`),
		call("worker", "edit", `{"path":"a","old":"x","new":"y"}`),
	}
	p := &provider{replies: []codex.Response{reply(bad...), reply(report("done"))}}
	w := &worker{editErr: editErr}
	var after []string
	result, err := session.Run(t.Context(), session.Session{Role: "implementer", Contract: "contract", Transcript: filepath.Join(testdir.New(t), "transcript.jsonl"), Provider: p, Tools: session.Tools{Executor: w}, AfterTool: func(c, out codex.Item) error {
		after = append(after, out.CallID)
		return nil
	}})
	if err != nil || result.Report == nil || result.Report.Status != "done" {
		t.Fatalf("report %v, err %v", result.Report, err)
	}
	got := outputs(p.requests[1])
	for i, c := range bad {
		if !strings.HasPrefix(got[c.CallID], "error: ") || len(after) != len(bad)+1 || after[i] != c.CallID {
			t.Fatalf("call %s: %q, after %v", c.CallID, got[c.CallID], after)
		}
	}
	if !strings.Contains(got["worker"], editErr.Error()) || !slices.Equal(w.calls, []string{`edit a "x" "y"`}) {
		t.Fatalf("worker %+v, output %q", w, got["worker"])
	}
}

func TestShellExcerpt(t *testing.T) {
	stream := func(prefix string) []byte {
		return []byte(prefix + "START" + strings.Repeat("가", 2000) + "HIDDEN" + strings.Repeat("나", 2000) + prefix + "END")
	}
	w := &worker{shellResult: sandbox.Result{Stdout: stream("out"), Stderr: stream("err"), Exit: -1}, shellErr: errors.New("command interrupted")}
	p := &provider{replies: []codex.Response{reply(call("s", "shell", `{"command":"cmd"}`)), reply(report("blocked"))}}
	spec := implementerSession(t, p, w)
	result, err := session.Run(t.Context(), spec)
	if err != nil || result.Report == nil || result.Report.Status != "blocked" {
		t.Fatalf("result %+v, err %v", result, err)
	}
	view, err := session.ReadTranscript(t.Context(), spec.Transcript)
	if err != nil {
		t.Fatal(err)
	}
	c := view.Commands[0]
	if !c.Truncated || c.OutputBytes != int64(len(w.shellResult.Stdout)+len(w.shellResult.Stderr)) || *c.Exit != -1 {
		t.Fatal(c)
	}
	out := outputs(p.requests[1])["s"]
	for _, part := range []string{"outSTART", "outEND", "errSTART", "errEND", "truncated", "exit_code=-1", w.shellErr.Error()} {
		if !strings.Contains(out, part) {
			t.Fatalf("missing %q", part)
		}
	}
	if strings.Contains(out, "HIDDEN") || !utf8.ValidString(out) || len(out) >= len(w.shellResult.Stdout)+len(w.shellResult.Stderr) || w.timeout != 0 {
		t.Fatal("invalid shell excerpt or default timeout")
	}
}

func TestNoProgressCountsConsecutiveReplies(t *testing.T) {
	msg := reply(codex.Item{Kind: "message", Role: "assistant", Text: "진행 중"})
	read := reply(call("r", "read", `{"path":"a"}`))
	p := &provider{replies: []codex.Response{msg, msg, read, msg, msg, msg}}
	result, err := session.Run(t.Context(), implementerSession(t, p, &worker{}))
	if err != nil || result.Reason != session.NoProgress || result.Report != nil || len(p.requests) != 6 {
		t.Fatalf("result %+v, requests %d, err %v", result, len(p.requests), err)
	}
	for _, turn := range []int{0, 1, 3, 4} {
		prev, next := p.requests[turn], p.requests[turn+1]
		if got := next.Items[len(prev.Items):]; len(got) != 2 || !reflect.DeepEqual(got[0], msg.Items[0]) || got[1].Kind != "message" || strings.Contains(got[1].Text, "usage:") {
			t.Fatalf("items after a turn without calls: %+v", got)
		}
	}
}

func TestProviderFailure(t *testing.T) {
	other := errors.New("provider unavailable")
	for _, tc := range []struct {
		name     string
		response codex.Response
		err      error
		reason   session.Reason
	}{
		{"overflow", reply(), fmt.Errorf("request: %w", codex.ErrContextOverflow), session.ContextFull},
		{"window", reply(), &codex.ErrWindowTooSmall{ContextTokens: 1024}, session.ContextFull},
		{"stream", codex.Response{Status: "failed", ErrorCode: "context_length_exceeded"}, nil, session.ContextFull},
		{"ordinary", reply(), other, session.Failed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.response.Usage.Input = 8
			p := &provider{replies: []codex.Response{tc.response}, lastErr: tc.err}
			result, err := session.Run(t.Context(), implementerSession(t, p, &worker{}))
			var wantErr error
			if tc.reason == session.Failed {
				wantErr = other
			}
			if result.Reason != tc.reason || result.Report != nil || result.Usage.Input != 8 || len(p.requests) != 1 || !errors.Is(err, wantErr) {
				t.Fatalf("result %+v, err %v", result, err)
			}
		})
	}
}

func TestProductiveSessionKeepsCallerDeadline(t *testing.T) {
	ctx := t.Context()
	p := &provider{onRequest: func(sent context.Context) {
		want, hasDeadline := ctx.Deadline()
		if got, ok := sent.Deadline(); ok != hasDeadline || !got.Equal(want) {
			t.Fatalf("provider deadline %v, want %v", got, want)
		}
	}}
	for i := range 128 {
		p.replies = append(p.replies, reply(call(fmt.Sprint(i), "read", `{"path":"a"}`)))
	}
	p.replies = append(p.replies, reply(report("done")))
	w := &worker{}
	result, err := session.Run(ctx, implementerSession(t, p, w))
	if err != nil || result.Reason != session.Reported || len(w.calls) != 128 {
		t.Fatalf("result %+v, err %v, reads %d", result, err, len(w.calls))
	}
}

func TestCancellationDuringRequest(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := &provider{
		replies: []codex.Response{reply(call("w", "write", `{"path":"a","content":"late"}`))},
		onRequest: func(sent context.Context) {
			cancel()
			if !errors.Is(sent.Err(), context.Canceled) {
				t.Fatal("provider did not receive caller cancellation")
			}
		},
	}
	w := &worker{}
	result, err := session.Run(ctx, implementerSession(t, p, w))
	if !errors.Is(err, context.Canceled) || result.Reason != session.Canceled || len(w.calls) != 0 {
		t.Fatalf("result %+v, err %v, worker %v", result, err, w.calls)
	}
}

func TestUsageWhenOnlyFailedAttemptsAreReported(t *testing.T) {
	usage := codex.Usage{Output: 9, Known: codex.UsageKnown{Output: true}}
	p := &provider{replies: []codex.Response{{Tried: []codex.Tried{{Usage: usage}}}}, lastErr: codex.ErrContextOverflow}
	result, err := session.Run(t.Context(), implementerSession(t, p, &worker{}))
	if err != nil || result.Reason != session.ContextFull || result.Usage != usage {
		t.Fatalf("result %+v, err %v", result, err)
	}
}

func TestStopBetweenCalls(t *testing.T) {
	snapshotErr := errors.New("snapshot failed")
	read := call("r", "read", `{"path":"a"}`)
	for _, tc := range []struct {
		name          string
		first         codex.Item
		reason        session.Reason
		wantErr       error
		wantSnapshots int
	}{
		{"canceled before request", read, session.Canceled, context.Canceled, 0},
		{"canceled after tool", read, session.Canceled, context.Canceled, 1},
		{"snapshot error", read, session.Failed, snapshotErr, 1},
		{"snapshot error on report", report("done"), session.Failed, snapshotErr, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			p := &provider{replies: []codex.Response{reply(tc.first, call("w", "write", `{"path":"b","content":"late"}`))}}
			w := &worker{}
			if tc.wantSnapshots == 0 {
				cancel()
			}
			count := 0
			result, err := session.Run(ctx, session.Session{Role: "implementer", Contract: "contract", Transcript: filepath.Join(testdir.New(t), "transcript.jsonl"), Provider: p, Tools: session.Tools{Executor: w}, AfterTool: func(_, _ codex.Item) error {
				count++
				if tc.reason == session.Canceled {
					cancel()
					return nil
				}
				return snapshotErr
			}})
			if !errors.Is(err, tc.wantErr) || result.Reason != tc.reason || result.Report != nil {
				t.Fatalf("result %+v, err %v", result, err)
			}
			if len(p.requests) != tc.wantSnapshots || count != tc.wantSnapshots || slices.Contains(w.calls, `write b "late"`) {
				t.Fatalf("result %+v, err %v, requests %d, snapshots %d, worker %v", result, err, len(p.requests), count, w.calls)
			}
		})
	}
}

func (w *worker) Background(c sandbox.Command) (uint64, error) {
	w.calls = append(w.calls, "background "+c.Line)
	return 42, nil
}

func (w *worker) Output(id uint64) (sandbox.Result, bool, error) {
	w.calls = append(w.calls, fmt.Sprint("output ", id))
	return sandbox.Result{Stdout: []byte("listening")}, false, nil
}

func (w *worker) Stop(id uint64) error {
	w.calls = append(w.calls, fmt.Sprint("stop ", id))
	return nil
}

func TestBackgroundSession(t *testing.T) {
	p := &provider{replies: []codex.Response{
		reply(call("a", "shell", `{"command":"server","background":true}`)),
		reply(call("b", "shell_output", `{"id":42}`)),
		reply(call("c", "shell_stop", `{"id":42}`)), reply(report("done"))}}
	w := new(worker)
	r, err := session.Run(t.Context(), implementerSession(t, p, w))
	if err != nil || r.Reason != session.Reported || !slices.Equal(w.calls, []string{"background server", "output 42", "stop 42"}) {
		t.Fatalf("%+v %v %v", r, w.calls, err)
	}
	out := outputs(p.requests[3])
	if toolBody(t, out["a"]) != "id=42" || !strings.Contains(out["b"], "listening") || toolBody(t, out["c"]) != "ok" {
		t.Fatal(out)
	}
}
