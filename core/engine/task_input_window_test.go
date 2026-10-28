package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
)

func checkTaskInputWindow(t *testing.T) {
	for _, mode := range []string{"live", "stored", "oversized"} {
		t.Run(mode, func(t *testing.T) { taskInputWindowRow(t, mode) })
	}
}

func taskInputWindowRow(t *testing.T, mode string) {
	f := newFixture(t, oneTask(), nil)
	taskInputSQL(t, f, "UPDATE run_control SET task_inputs_active=1")
	_, a := seedTaskImplementRun(t, f, "t1")
	s := taskInputSpec(f, a)
	seedTaskInputWindow(t, f, a, s.Packet)
	body := "keep me through window refusal"
	if mode == "oversized" {
		body = strings.Repeat("unread directive ", 8000)
	}
	tellTaskInput(t, f, body)
	ctx, cancel := context.WithCancel(f.waitCtx)
	defer cancel()
	x := &inputWindow{t: t, mode: mode, body: body, window: 100000, cancel: cancel}
	f.provider.set("t1/implementer", x.complete)
	f.provider.set("/implementer", x.complete)
	s = restoredTaskInputSpec(t, f, a)
	result, err := agent.Run(ctx, s)
	if !x.checkFirst(result, err) {
		return
	}
	pending, err := f.db.PendingTaskInputs(f.waitCtx, a.runID)
	if err != nil || len(pending) != 0 {
		t.Fatalf("stored delivery=%v err=%v", pending, err)
	}
	x.normal = 0
	result, err = agent.Run(f.waitCtx, restoredTaskInputSpec(t, f, a))
	if err != nil || result.Kind != "submit" || x.normal != 2 {
		t.Fatalf("restored normal=%d deltas=%d result=%s err=%v", x.normal, x.deltas, result.Kind, err)
	}
}

type inputWindow struct {
	t                      *testing.T
	mode, body             string
	normal, deltas, window int
	cancel                 context.CancelFunc
}

func (x *inputWindow) checkFirst(result agent.Result, err error) bool {
	if x.mode == "live" {
		if err != nil || result.Kind != "submit" || x.normal != 2 || x.deltas != 1 {
			x.t.Fatalf("normal=%d deltas=%d result=%s err=%v", x.normal, x.deltas, result.Kind, err)
		}
		return false
	}
	if x.mode == "stored" {
		if !errors.Is(err, context.Canceled) || x.deltas != 1 || x.normal != 1 {
			x.t.Fatalf("stored normal=%d deltas=%d err=%v", x.normal, x.deltas, err)
		}
	} else {
		var runErr *agent.RunError
		if !errors.As(err, &runErr) || runErr.Failure != "compaction_failed" || x.deltas != 0 || x.normal != 1 {
			x.t.Fatalf("oversized normal=%d deltas=%d err=%v", x.normal, x.deltas, err)
		}
		x.window = 400000
	}
	return true
}

func (x *inputWindow) complete(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
	if agent.CheckpointRequest(req) {
		x.deltas++
		if strings.Contains(requestText(req), x.body) {
			x.t.Fatal("unread input reached the summary instead of a main turn")
		}
		if x.mode == "stored" && x.deltas == 1 {
			x.cancel()
		}
		return response(codex.Item{Kind: "message", Role: "assistant", Text: `{"notes":["older work"]}`}), nil
	}
	x.normal++
	assertTaskInputBodies(x.t, req, x.body)
	if x.normal == 1 {
		if req.NeedsWindow <= x.window {
			x.t.Fatal("fixture does not exceed the offered window")
		}
		return codex.Response{}, &codex.ErrWindowTooSmall{Provider: "codex", Model: "implementer", ContextTokens: x.window}
	}
	if !strings.Contains(requestText(req), "# Checkpoint") {
		x.t.Fatal("main turn did not pass through compaction")
	}
	return response(toolCall("submit", map[string]any{"summary": "input read", "tests_run": []string{}})), nil
}

func seedTaskInputWindow(t *testing.T, f *fixture, a *attemptState, packet string) {
	request := codex.Request{Items: []codex.Item{
		{Kind: "message", Role: "user", Text: packet},
		{Kind: "message", Role: "assistant", Text: strings.Repeat("old history ", 80000)},
		{Kind: "message", Role: "user", Text: "continue"},
	}}
	appendRestartEvent(t, f, a.runID, agent.ModelRequest, request, f.clock.Now())
	resp := response(codex.Item{Kind: "message", Role: "assistant", Text: "latest main answer"})
	resp.Usage.Input = 240000
	appendRestartEvent(t, f, a.runID, agent.ModelResponse, resp, f.clock.Now())
}

func restoredTaskInputSpec(t *testing.T, f *fixture, a *attemptState) agent.Spec {
	events, err := f.db.Events(f.waitCtx, a.runID)
	if err != nil {
		t.Fatal(err)
	}
	prior, found, err := conversationFromEvents(events)
	if err != nil || !found {
		t.Fatalf("conversation=%v err=%v", found, err)
	}
	s := taskInputSpec(f, a)
	s.Prior, s.Recorded = prior, requestRecords(events)
	// This trial sends no file tools; keep the mechanical Git snapshot outside its boundary.
	s.Worktree = ""
	// Force the restored request to use the recorded measurement, not a guessed ratio.
	if prior.CharsPerToken <= 0 {
		t.Fatal("unmeasured fixture")
	}
	return s
}
