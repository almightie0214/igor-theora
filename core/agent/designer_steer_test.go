package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

type steerDraft struct {
	draftRecorder
	accept func()
}

func (d *steerDraft) SaveDraft(design string, goal json.RawMessage) (string, error) {
	d.accept() // The current call finishes; later calls must not start.
	return d.draftRecorder.SaveDraft(design, goal)
}

func TestDesignerSteerBoundary(t *testing.T) {
	t.Parallel()
	for _, point := range []string{"request", "response", "tool", "terminal", "error"} {
		t.Run(point, func(t *testing.T) {
			t.Parallel()
			s, p := testSpec(t, response(call("save_draft", `{"design":"finished draft","goal":{"id":"draft"}}`), call("list_dir", `{"path":"."}`), call("reply", `{"text":"obsolete"}`)))
			s.Role = "designer"
			accepted := point == "request"
			d := &steerDraft{accept: func() { accepted = true }}
			s.Design = d
			if point == "response" {
				p.before = func() { accepted = true }
			}
			if point == "terminal" {
				p.responses = []codex.Response{response(call("reply", `{"text":"obsolete"}`))}
				s.Sink = func(kind string, _ json.RawMessage) error {
					if kind == ToolResult {
						accepted = true
					}
					return nil
				}
			}
			s.ChatBoundary = func(context.Context) (bool, error) {
				if point == "error" {
					return false, errors.New("store unavailable")
				}
				return accepted, nil
			}
			r, err := Run(context.Background(), s)
			if point == "error" {
				if err == nil || len(p.requests) != 0 {
					t.Fatal("boundary error did not stop before request", r, err)
				}
				return
			}
			if err != nil || r.Kind != "steered" || r.Maestro != nil || r.Review != nil {
				t.Fatal(r, err)
			}
			checkSteerTools(t, r, point, d)
		})
	}
}

func checkSteerTools(t *testing.T, r Result, point string, d *steerDraft) {
	outputs := 0
	for _, item := range r.Conversation.Items {
		if item.Kind == "function_call" && item.Name == "list_dir" {
			t.Fatal("unexecuted call retained", r.Conversation)
		}
		if item.Kind == "function_call_output" {
			outputs++
		}
	}
	want := 0
	if point == "tool" || point == "terminal" {
		want = 1
	}
	if outputs != want || (point == "tool" && len(d.designs) != 1) {
		t.Fatal("finished tool result lost or extra tool executed", outputs, d.designs)
	}
}

func TestDesignerSteerCompaction(t *testing.T) {
	t.Parallel()
	for _, role := range []string{"designer", "implementer", "reviewer"} {
		t.Run(role, func(t *testing.T) {
			t.Parallel()
			terminal := call("reply", `{"text":"done"}`)
			if role == "implementer" {
				terminal = call("submit", `{"summary":"done","tests_run":[]}`)
			}
			if role == "reviewer" {
				terminal = call("submit_review", `{"verdict":"pass","findings":[],"summary":"ok","prior":[]}`)
			}
			s, p := compactionSpec(t, 200000, 240000, deltaResponse(`{"notes":["older work"]}`), response(terminal))
			s.Role = role
			old := codex.Item{Kind: "message", Role: "user", Text: "# Turn\nold direction"}
			s.Prior.Items = append(s.Prior.Items[:1], append([]codex.Item{old}, s.Prior.Items[1:]...)...)
			s.RoundMessage = "# Turn\nnew direction 原文"
			checks := 0
			if role == "designer" {
				s.ChatBoundary = func(context.Context) (bool, error) { checks++; return false, nil }
			}
			r, err := Run(context.Background(), s)
			if err != nil || r.Kind == "steered" || len(p.requests) != 2 {
				t.Fatal(r, err, len(p.requests))
			}
			if !strings.Contains(p.requests[0].Items[0].Text, "old direction") {
				t.Fatal("old turn not compacted")
			}
			found := false
			for _, item := range p.requests[1].Items {
				found = found || item.Text == s.RoundMessage
				if item.Text == old.Text {
					t.Fatal("old turn retained")
				}
			}
			if !found || (role == "designer" && checks == 0) {
				t.Fatal("latest turn lost or boundary disabled", checks)
			}
		})
	}
}
