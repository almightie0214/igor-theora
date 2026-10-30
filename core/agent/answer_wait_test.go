package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestWaitAnswer(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"answer and expiry", checkWaitAnswerResults},
		{"arguments", checkWaitAnswerArguments},
		{"availability", checkWaitAnswerAvailability},
		{"errors", checkWaitAnswerErrors},
		{"cache refresh", checkWaitAnswerRefresh},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkWaitAnswerResults(t *testing.T) {
	for _, expired := range []bool{false, true} {
		t.Run(map[bool]string{false: "answer", true: "expired"}[expired], func(t *testing.T) {
			s, p := testSpec(t, response(call("wait_answer", `{}`), call("write_file", `{"path":"ignored","content":"bad"}`)), response(roleEnd("implementer")))
			ready, closed, called, consumed := false, false, 0, 0
			notice := "## lane 1 run 27\nsubmitted\n합류 보고: 고유한 답 대기 수정 결과"
			var results []codex.Item
			s.Close = func() { closed = true }
			s.Sink = func(kind string, data json.RawMessage) error {
				if kind == ToolResult {
					var item codex.Item
					if err := json.Unmarshal(data, &item); err != nil {
						return err
					}
					results = append(results, item)
				}
				return nil
			}
			s.WaitAnswer = func(ctx context.Context) (bool, string, error) {
				called++
				if err := ctx.Err(); err != nil {
					t.Errorf("wait received a cancelled context: %v", err)
					return false, "", err
				}
				ready = !expired
				return expired, notice, nil
			}
			s.TaskInputs = func(context.Context) ([]TaskInput, error) {
				if ready {
					return []TaskInput{{ID: 7, Kind: "human_answer", Body: "answer from human"}}, nil
				}
				return nil, nil
			}
			s.TaskRequest = func(_ context.Context, _ json.RawMessage, ids []int64) error {
				if len(ids) == 0 {
					return nil
				}
				if len(ids) != 1 || ids[0] != 7 {
					t.Errorf("unexpected task input ids: %v", ids)
					return errors.New("unexpected task input ids")
				}
				ready = false
				consumed++
				return nil
			}
			r, err := Run(loopContext(t), s)
			if err != nil || !closed || called != 1 {
				t.Fatalf("result=%s called=%d closed=%v err=%v", r.Kind, called, closed, err)
			}
			if len(results) == 0 || results[0].CallID != "wait_answer" || results[0].Output == "" {
				t.Fatalf("wait result not recorded: %+v", results)
			}
			if !strings.Contains(results[0].Output, notice) {
				t.Fatalf("joined report missing from recorded output: %q", results[0].Output)
			}
			if expired {
				loopEqual(t, []any{r.Kind, len(p.requests), consumed}, []any{"answer_wait", 1, 0})
			} else {
				loopEqual(t, []any{r.Kind, len(p.requests), consumed}, []any{"submit", 2, 1})
				if out := skillOutput(t, p.requests[1].Items, "wait_answer"); !strings.Contains(out, notice) {
					t.Fatalf("joined report missing from next request output: %q", out)
				}
				body := "# Task input 7 (human_answer)\n\nanswer from human"
				found := 0
				for _, item := range p.requests[1].Items {
					if item.Role == "user" && item.Text == body {
						found++
					}
				}
				loopEqual(t, found, 1)
			}
			assertAnsweredCalls(t, r.Conversation.Items)
			if _, err := os.Stat(filepath.Join(s.Worktree, "ignored")); !os.IsNotExist(err) {
				t.Fatalf("trailing call executed: %v", err)
			}
		})
	}
}

func checkWaitAnswerArguments(t *testing.T) {
	for _, raw := range []string{`null`, `[]`, `{} {}`, `{"extra":1}`, `{"Extra":null}`} {
		t.Run(raw, func(t *testing.T) {
			s, p := testSpec(t, response(call("wait_answer", raw)), response(roleEnd("implementer")))
			s.WaitAnswer = func(context.Context) (bool, string, error) {
				t.Errorf("invalid arguments invoked wait")
				return false, "", errors.New("invalid arguments invoked wait")
			}
			r, err := Run(loopContext(t), s)
			if err != nil || r.Kind != "submit" || len(p.requests) != 2 {
				t.Fatalf("kind=%s requests=%d err=%v", r.Kind, len(p.requests), err)
			}
			if out := skillOutput(t, p.requests[1].Items, "wait_answer"); !strings.HasPrefix(out, "tool_error:") {
				t.Fatal(out)
			}
		})
	}
}

func checkWaitAnswerAvailability(t *testing.T) {
	for _, mode := range []string{"absent", "lane", "reviewer", "without"} {
		t.Run(mode, func(t *testing.T) {
			s, p := testSpec(t, response(call("wait_answer", `{}`)), response(roleEnd("implementer")))
			s.WaitAnswer = func(context.Context) (bool, string, error) {
				t.Errorf("unavailable wait invoked")
				return false, "", errors.New("unavailable wait invoked")
			}
			switch mode {
			case "absent":
				s.WaitAnswer = nil
			case "lane":
				s.Lane = true
			case "reviewer":
				s.Role = "reviewer"
				p.responses[1] = response(roleEnd("reviewer"))
			case "without":
				s.Without = []string{"wait_answer"}
			}
			_, err := Run(loopContext(t), s)
			loopEqual(t, err, nil)
			for _, tool := range p.requests[0].Tools {
				if tool.Name == "wait_answer" {
					t.Fatal("unavailable wait advertised")
				}
			}
			loopEqual(t, skillOutput(t, p.requests[1].Items, "wait_answer"), "unknown tool: wait_answer")
		})
	}
}

func checkWaitAnswerErrors(t *testing.T) {
	for _, mode := range []string{"internal", "parent", "duration", "sink"} {
		t.Run(mode, func(t *testing.T) {
			s, p := testSpec(t, response(call("wait_answer", `{}`)))
			parent, cancel := context.WithCancel(loopContext(t))
			defer cancel()
			s.Limits.MaxRunDuration = time.Minute
			fault := errors.New("wait failed")
			s.WaitAnswer = func(ctx context.Context) (bool, string, error) {
				switch mode {
				case "parent":
					cancel()
				case "duration":
					s.Clock.(*fixedClock).advance(3 * time.Hour)
					return true, "", ctx.Err()
				case "sink":
					return true, "", nil
				default:
					return false, "joined report before wait failure", fault
				}
				<-ctx.Done()
				return false, "", ctx.Err()
			}
			if mode == "sink" {
				s.Sink = func(kind string, _ json.RawMessage) error {
					if kind == ToolResult {
						return fault
					}
					return nil
				}
			}
			r, err := Run(parent, s)
			if mode == "duration" {
				if err != nil || r.Kind != "answer_wait" {
					t.Fatalf("long wait: result=%+v err=%v", r, err)
				}
				return
			}
			want := map[string]string{"internal": "internal_error", "parent": "interrupted", "sink": "internal_error"}[mode]
			assertFailure(t, err, want)
			loopEqual(t, len(p.requests), 1)
			if mode == "internal" || mode == "sink" {
				loopEqual(t, errors.Is(err, fault), true)
			}
			if mode == "internal" {
				loopEqual(t, skillOutput(t, r.Conversation.Items, "wait_answer"), "joined report before wait failure")
			}
		})
	}
}

func checkWaitAnswerRefresh(t *testing.T) {
	ctx := loopContext(t)
	x := &toolRefreshTrial{mode: "delegate", clock: &toolClock{armed: make(chan toolAlarm, 16)}, signal: make(chan string, 16)}
	s, _ := testSpec(t)
	s.Clock, s.Sink = x.clock, x.sink
	s.WaitAnswer = func(ctx context.Context) (bool, string, error) {
		_, err := x.block(ctx)
		return false, "", err
	}
	s.Provider = designStreamProvider(func(ctx context.Context, req codex.Request) (codex.Response, error) {
		r, err := x.complete(ctx, req)
		if !req.Refresh && x.main == 1 {
			r.Items = []codex.Item{call("wait_answer", `{}`)}
		}
		return r, err
	})
	r, err := Run(ctx, s)
	loopEqual(t, err, nil)
	x.check(t, r)
}
