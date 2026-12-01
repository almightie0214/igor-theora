package agent

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/core/codex"
	"testing"
)

func TestDesignSteer(t *testing.T) {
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
			if err != nil || r.Kind != "steered" || r.Reply != nil || r.Review != nil {
				t.Fatal(r, err)
			}
			checkSteerTools(t, r, point, d)
		})
	}
}

func (d *steerDraft) SaveDraft(args DraftArguments) (string, error) {
	d.accept() // Accept mid-call to exercise the boundary before the next call.
	return d.draftRecorder.SaveDraft(args)
}

type steerDraft struct {
	draftRecorder
	accept func()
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
	if outputs != want || (point == "tool" && len(d.arguments) != 1) {
		t.Fatal("finished tool result lost or extra tool executed", outputs, d.arguments)
	}
}

type draftRecorder struct {
	arguments []DraftArguments
	out       string
	err       error
}

func (d *draftRecorder) SaveDraft(args DraftArguments) (string, error) {
	d.arguments = append(d.arguments, args)
	return d.out, d.err
}

func (d *draftRecorder) NewChat(text string, attachments []string) (string, error) {
	return d.out, d.err
}

func (d *draftRecorder) ForwardChat(project, text string) (string, error) {
	return d.out, d.err
}

func (d *draftRecorder) UpdateCard(id, status, reason string, body *string) (string, error) {
	return d.out, d.err
}

func (d *draftRecorder) GoalShow(string, bool) (string, error) { return d.out, d.err }
func (d *draftRecorder) ProjectList() (string, error)          { return d.out, d.err }
