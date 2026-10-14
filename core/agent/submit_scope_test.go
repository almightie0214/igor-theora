package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestSubmitAdjacentNoticeContinues(t *testing.T) {
	t.Parallel()
	first := call("submit", `{"summary":"first","tests_run":[]}`)
	first.CallID = "first"
	second := call("submit", `{"summary":"with reason","tests_run":[],"adjacent":[{"file":"other.go","rule":"2b","reason":"required field"}]}`)
	second.CallID = "second"
	s, p := testSpec(t, response(first), response(second))
	const notice = "not submitted: missing adjacent for other.go"
	checks := 0
	s.CheckAdjacent = func(value Submit) (string, error) {
		checks++
		if checks == 1 {
			if value.Summary != "first" || len(value.Adjacent) != 0 {
				t.Fatalf("first check input=%+v", value)
			}
			return notice, nil
		}
		if value.Summary != "with reason" || len(value.Adjacent) != 1 || value.Adjacent[0].File != "other.go" {
			t.Fatalf("resubmit input=%+v", value)
		}
		return "", nil
	}
	var outputs []codex.Item
	s.Sink = func(kind string, data json.RawMessage) error {
		if kind == ToolResult {
			var item codex.Item
			if err := json.Unmarshal(data, &item); err != nil {
				return err
			}
			outputs = append(outputs, item)
		}
		return nil
	}
	r, err := Run(context.Background(), s)
	if err != nil || r.Kind != "submit" || r.Submit == nil || r.Submit.Summary != "with reason" || checks != 2 || len(p.requests) != 2 {
		t.Fatalf("result=%+v checks=%d requests=%d err=%v", r, checks, len(p.requests), err)
	}
	if len(outputs) != 2 || outputs[0].Name != "submit" || outputs[0].CallID != "first" || outputs[0].Output != notice || outputs[1].Output != "submitted" {
		t.Fatalf("stored results=%+v", outputs)
	}
	items := p.requests[1].Items
	if last := items[len(items)-1]; !reflect.DeepEqual(last, outputs[0]) {
		t.Fatalf("next request did not consume stored notice: %+v", items)
	}
	assertAnsweredCalls(t, items)
}

func TestSubmitAdjacentNoticeDropsTrailingCalls(t *testing.T) {
	t.Parallel()
	first := call("submit", `{"summary":"first","tests_run":[]}`)
	first.CallID = "first"
	trailing := call("submit", `{"summary":"trailing","tests_run":[]}`)
	trailing.CallID = "trailing"
	write := call("write_file", `{"path":"ignored.go","content":"bad"}`)
	write.CallID = "write"
	second := call("submit", `{"summary":"next response","tests_run":[]}`)
	second.CallID = "second"
	list := call("list_dir", `{"path":"."}`)
	s, p := testSpec(t, response(first, trailing, write), response(list, second))
	checks := 0
	s.CheckAdjacent = func(Submit) (string, error) {
		checks++
		if checks == 1 {
			return "not submitted: other.go", nil
		}
		return "", nil
	}
	var executed []string
	var raw codex.Response
	s.Sink = func(kind string, data json.RawMessage) error {
		if kind == ModelResponse && len(raw.Items) == 0 {
			return json.Unmarshal(data, &raw)
		}
		if kind == ToolCall || kind == ToolResult {
			var item codex.Item
			if err := json.Unmarshal(data, &item); err != nil {
				return err
			}
			executed = append(executed, item.CallID)
		}
		return nil
	}
	r, err := Run(context.Background(), s)
	if err != nil || r.Submit == nil || r.Submit.Summary != "next response" || len(p.requests) != 2 || checks != 2 {
		t.Fatalf("result=%+v checks=%d requests=%d err=%v", r, checks, len(p.requests), err)
	}
	if strings.Join(executed, ",") != "first,first,list_dir,list_dir,second,second" || len(raw.Items) != 3 {
		t.Fatalf("executed=%v raw=%+v", executed, raw)
	}
	for _, items := range [][]codex.Item{p.requests[1].Items, r.Conversation.Items} {
		assertAnsweredCalls(t, items)
		for _, item := range items {
			if item.CallID == "trailing" || item.CallID == "write" {
				t.Fatalf("unexecuted call retained: %+v", item)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(s.Worktree, "ignored.go")); !os.IsNotExist(err) {
		t.Fatalf("trailing write executed: %v", err)
	}
}

func TestSubmitAdjacentCheckOrder(t *testing.T) {
	t.Parallel()
	const valid = `{"summary":"done","tests_run":[]}`
	cases := []struct {
		name, args, round, order, rejection string
		globalErr, adjacentErr              bool
		nilCheck                            bool
	}{
		{name: "decode", args: `null`, rejection: "JSON object"},
		{name: "adjacent", args: `{"summary":"done","tests_run":[],"adjacent":[{"file":"x.go","rule":"bad","reason":"field"}]}`, rejection: "adjacent rule"},
		{name: "dispositions", args: valid, round: "# Findings\n1. fix this", rejection: "dispositions"},
		{name: "global", args: valid, globalErr: true, order: "global", rejection: "global scope"},
		{name: "nil callback", args: valid, nilCheck: true, order: "global"},
		{name: "empty notice", args: valid, order: "global,adjacent"},
		{name: "callback error", args: valid, adjacentErr: true, order: "global,adjacent", rejection: "adjacent check failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, p := testSpec(t, response(call("submit", tc.args)))
			s.RoundMessage = tc.round
			var order []string
			s.CheckSubmit = func() error {
				order = append(order, "global")
				if tc.globalErr {
					return errors.New("global scope")
				}
				return nil
			}
			if !tc.nilCheck {
				s.CheckAdjacent = func(Submit) (string, error) {
					order = append(order, "adjacent")
					if tc.adjacentErr {
						return "must not become a notice", errors.New("adjacent check failed")
					}
					return "", nil
				}
			}
			r, err := Run(context.Background(), s)
			if strings.Join(order, ",") != tc.order {
				t.Fatalf("order=%v want=%s", order, tc.order)
			}
			if tc.rejection == "" {
				if err != nil || r.Kind != "submit" || r.Submit == nil || len(p.requests) != 1 {
					t.Fatalf("result=%+v requests=%d err=%v", r, len(p.requests), err)
				}
				return
			}
			if err == nil || r.Kind != "" || r.Submit != nil || len(p.requests) != 2 {
				t.Fatalf("rejected submit accepted: result=%+v requests=%d err=%v", r, len(p.requests), err)
			}
			items := p.requests[1].Items
			out := items[len(items)-1].Output
			if !strings.HasPrefix(out, "submit rejected: ") || !strings.Contains(out, tc.rejection) {
				t.Fatalf("rejection=%q", out)
			}
		})
	}
}

func TestSubmitAdjacentNoticeSinkError(t *testing.T) {
	t.Parallel()
	s, p := testSpec(t, response(call("submit", `{"summary":"done","tests_run":[]}`)))
	const notice = "not submitted: other.go"
	s.CheckAdjacent = func(Submit) (string, error) { return notice, nil }
	failure := errors.New("cannot store notice")
	attempted := false
	s.Sink = func(kind string, data json.RawMessage) error {
		if kind == ToolResult {
			var item codex.Item
			if err := json.Unmarshal(data, &item); err != nil {
				return err
			}
			if item.Name != "submit" || item.Output != notice {
				t.Fatalf("unexpected tool result: %+v", item)
			}
			attempted = true
			return failure
		}
		return nil
	}
	r, err := Run(context.Background(), s)
	assertFailure(t, err, "internal_error")
	if !errors.Is(err, failure) || !attempted || r.Kind != "" || r.Submit != nil || len(p.requests) != 1 {
		t.Fatalf("result=%+v requests=%d attempted=%v err=%v", r, len(p.requests), attempted, err)
	}
}

func TestSubmitAdjacentNoticeKeepsLimits(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, failure string
		checks        int
	}{
		{"provider stopped", "internal_error", 1},
		{"progress", "no_progress", 2},
		{"tokens", "budget_exhausted", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reply := response(call("submit", `{"summary":"done","tests_run":[]}`))
			s, p := testSpec(t, reply, reply)
			s.Limits.NoProgressWindow = 1
			if tc.name == "provider stopped" {
				p.responses = p.responses[:1]
			}
			if tc.name == "tokens" {
				s.Limits.MaxTotalTokens = 3
				for i := range p.responses {
					p.responses[i].Usage.Output = 2
				}
			}
			checks := 0
			s.CheckAdjacent = func(Submit) (string, error) {
				checks++
				return "not submitted: other.go", nil
			}
			r, err := Run(context.Background(), s)
			assertFailure(t, err, tc.failure)
			if r.Kind != "" || r.Submit != nil || checks != tc.checks || len(p.requests) != 2 {
				t.Fatalf("result=%+v checks=%d requests=%d err=%v", r, checks, len(p.requests), err)
			}
		})
	}
}
