package session_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func harnessTool() session.HarnessTool {
	return session.HarnessTool{
		ToolSpec: codex.ToolSpec{Name: "handoff", Description: "Record a handoff.", Parameters: json.RawMessage(`{"type":"object"}`)},
		Run: func(context.Context, json.RawMessage) (string, session.Reason, error) {
			return "saved", "handoff", nil
		},
	}
}

func TestRoleTools(t *testing.T) {
	for _, tc := range []struct {
		role  string
		names []string
	}{
		{"implementer", []string{"shell", "shell_output", "shell_stop", "read", "write", "edit", "recall", "report", "handoff"}},
		{"reviewer", []string{"shell", "read", "recall", "report", "handoff"}},
		{"orchestrator", []string{"recall", "handoff"}},
	} {
		t.Run(tc.role, func(t *testing.T) {
			p := &provider{replies: []codex.Response{reply(call("end", "handoff", "{}"))}}
			s := session.Session{Role: tc.role, Provider: p, Contract: "contract", Brief: "brief", AgentsMD: "rules",
				Transcript: filepath.Join(testdir.New(t), "log"), Tools: session.Tools{Harness: []session.HarnessTool{harnessTool()}}}
			if tc.role != "orchestrator" {
				s.Tools.Executor = new(worker)
			}
			res, err := session.Run(t.Context(), s)
			if err != nil || res.Reason != "handoff" || len(p.requests) != 1 {
				t.Fatalf("session %v, %v", res, err)
			}
			req := p.requests[0]
			var names []string
			for _, tool := range req.Tools {
				names = append(names, tool.Name)
				if tool.Name == "shell" && strings.Contains(string(tool.Parameters), `"background"`) != (tc.role == "implementer") {
					t.Fatalf("shell schema %s", tool.Parameters)
				}
			}
			if !slices.Equal(names, tc.names) || (tc.role == "orchestrator" && (len(req.Items) != 1 || req.Items[0].Text != s.Brief)) {
				t.Fatalf("tools %v, head %v", names, req.Items)
			}
		})
	}
}

func TestInvalidSession(t *testing.T) {
	for _, tc := range []struct {
		role, contract, tool string
		executor             session.Executor
	}{
		{"orchestrator", "contract", "handoff", new(worker)},
		{"implementer", "contract", "handoff", nil},
		{"reviewer", "contract", "handoff", nil},
		{"unknown", "contract", "handoff", nil},
		{"orchestrator", "", "handoff", nil},
		{"orchestrator", "contract", "shell", nil},
	} {
		p := new(provider)
		h := harnessTool()
		h.Name = tc.tool
		s := session.Session{Role: tc.role, Provider: p, Contract: tc.contract, Transcript: filepath.Join(testdir.New(t), "log"),
			Tools: session.Tools{Executor: tc.executor, Harness: []session.HarnessTool{h}}}
		if res, err := session.Run(t.Context(), s); err == nil || res.Reason != session.Failed || len(p.requests) != 0 {
			t.Fatalf("%+v: result %v, err %v, calls %d", tc, res, err, len(p.requests))
		}
	}
}

func TestHarnessCall(t *testing.T) {
	failure := errors.New("storage unavailable")
	for _, finalErr := range []error{nil, failure} {
		p := &provider{replies: []codex.Response{
			reply(call("query", "handoff", `{"step":1}`)),
			reply(call("end", "handoff", `{"step":2}`), call("late", "handoff", "{}")),
		}}
		h := harnessTool()
		h.Run = func(_ context.Context, args json.RawMessage) (string, session.Reason, error) {
			switch string(args) {
			case `{"step":1}`:
				return "error: decision required", "", nil
			case `{"step":2}`:
				return "recorded decision", "handoff", finalErr
			default:
				t.Fatalf("unexpected call %s", args)
				return "", "", nil
			}
		}
		var recorded []codex.Item
		s := session.Session{Role: "orchestrator", Provider: p, Contract: "contract", Transcript: filepath.Join(testdir.New(t), "log"),
			Tools: session.Tools{Harness: []session.HarnessTool{h}}, Record: func(e session.Event) {
				if e.Item != nil && e.Item.Kind == "function_call_output" {
					recorded = append(recorded, *e.Item)
				}
			}}
		res, err := session.Run(t.Context(), s)
		if !errors.Is(err, finalErr) || len(p.requests) != 2 || outputs(p.requests[1])["query"] != "error: decision required" {
			t.Fatalf("result %v, err %v, requests %v", res, err, p.requests)
		}
		if len(recorded) != 2 || recorded[1].CallID != "end" || recorded[1].Output != "recorded decision" {
			t.Fatalf("outputs %v", recorded)
		}
		if finalErr != nil {
			if res.Reason != session.Failed {
				t.Fatalf("reason %s", res.Reason)
			}
		} else if res.Reason != "handoff" {
			t.Fatalf("result %v, outputs %v", res, recorded)
		}
	}
}
