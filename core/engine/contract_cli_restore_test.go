package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestCLIRestore(t *testing.T) {
	t.Parallel()
	t.Run("native exposure names", checkCLINativeExposureNames)
	for _, native := range []bool{false, true} {
		t.Run(fmt.Sprintf("designer continuation/native=%t", native), fixtureBubble(func(t *testing.T) { checkDesignerCLIContinuation(t, native) }))
	}
	for _, measured := range []bool{false, true} {
		t.Run(fmt.Sprintf("measured_%t", measured), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) { checkCLIRestore(t, measured) })
		})
	}
}

func checkCLINativeExposureNames(t *testing.T) {
	for _, name := range []string{"reply", "save_draft", "update_card", "skill"} {
		for _, kind := range []string{"cli_tool_call", "function_call"} {
			events := []store.Event{{Kind: agent.ToolCall, Payload: briefJSON(map[string]string{"type": kind, "name": name, "call_id": "native", "arguments": "{}"})}}
			exposed, err := designCallsExposed(events)
			if err != nil || exposed != (kind == "cli_tool_call") {
				t.Fatalf("name=%s kind=%s exposed=%t err=%v", name, kind, exposed, err)
			}
		}
	}
	if _, err := designCallsExposed([]store.Event{{Kind: agent.ToolCall, Payload: "{"}}); err == nil {
		t.Fatal("invalid JSON accepted")
	}
}

func checkDesignerCLIContinuation(t *testing.T, native bool) {
	f := newDesignFixture(t, nil)
	first := queueDesign(t, f, 0, "CLI first turn")
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 && native {
			if req.CLI == nil || req.CLI.Tool == nil {
				return codex.Response{}, fmt.Errorf("CLI context missing")
			}
			if err := req.CLI.Tool(codex.StreamEvent{Op: "tool_call", CallID: "native-skill", Name: "skill", Text: "{}"}); err != nil {
				return codex.Response{}, err
			}
		}
		r := designAnswer(req, "CLI answer")
		r.Agent = true
		return r, nil
	})
	f.tick()
	finishDesigner(t, f)
	first = readDesignTurn(t, f, first)
	if first.Error != "" || first.Answer != "CLI answer" {
		t.Fatal(first)
	}
	exposed, err := f.db.AssistantExposedRuns(f.ctx, []int64{first.RunID})
	designOK(t, err)
	if exposed[first.RunID] != native {
		t.Fatalf("exposure=%v want=%t", exposed, native)
	}
	second := queueDesign(t, f, first.ChatID, "CLI next turn")
	f.tick()
	finishDesigner(t, f)
	second = readDesignTurn(t, f, second)
	if second.Error != "" || second.Answer != "CLI answer" {
		t.Fatal(second)
	}
	if chain := designChainAt(t, f, second); chain.Prior != first.RunID {
		t.Fatalf("continuation lost first turn: %+v", chain)
	}
	continued := false
	for _, event := range designRunEvents(t, f, second) {
		if event.Kind == agent.Note && strings.Contains(event.Payload, `"assistant_taint":"continued"`) {
			continued = true
		}
	}
	if continued != native {
		t.Fatalf("continued taint=%t want=%t", continued, native)
	}
}

func checkCLIRestore(t *testing.T, measured bool) {
	f := newFixture(t, oneTask(), nil)
	var events []store.Event
	provider := f.provider
	provider.set("/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n > 2 {
			return codex.Response{}, fmt.Errorf("unexpected request %d", n)
		}
		resp := response()
		resp.Agent = !measured || n > 0
		resp.Usage.Input = 37
		if resp.Agent {
			resp.Usage.Input = 1234567
			if req.CLI == nil || req.CLI.Tool == nil {
				return resp, fmt.Errorf("CLI progress callback missing")
			}
			for _, event := range []codex.StreamEvent{
				{Op: "tool_call", CallID: "native", Name: "Read", Text: `{"path":"native-only"}`},
				{Op: "tool_result", CallID: "native", Name: "Read", Text: "native output must not enter conversation"},
			} {
				if err := req.CLI.Tool(event); err != nil {
					return resp, err
				}
			}
		}
		args := map[string]any{"summary": "restored CLI submission", "tests_run": []string{}}
		if n == 0 {
			args["summary"] = ""
		} else if n == 1 {
			args["summary"] = strings.Repeat("x", 73)
		}
		call := toolCall("submit", args)
		call.CallID = fmt.Sprintf("submit-%d", n)
		resp.Items = []codex.Item{call}
		return resp, nil
	})
	spec := agent.Spec{
		Role: "implementer", Model: "implementer", Provider: provider, Clock: f.clock,
		RoleContracts: f.deps.RoleContractsDir, Packet: "CLI restoration",
		TempDir: t.TempDir(),
		Sink: func(kind string, payload json.RawMessage) error {
			events = append(events, store.Event{Seq: int64(len(events) + 1), Kind: kind, Payload: string(payload)})
			return nil
		},
	}
	result, err := agent.Run(f.waitCtx, spec)
	if err != nil || result.Kind != "submit" {
		t.Fatalf("run=%s err=%v", result.Kind, err)
	}
	checkCLIRestoreEvents(t, events, result.Conversation, measured)
}

func checkCLIRestoreEvents(t *testing.T, events []store.Event, live agent.Conversation, measured bool) {
	t.Helper()
	restored, found, err := conversationFromEvents(events)
	if err != nil || !found {
		t.Fatalf("restore found=%t err=%v", found, err)
	}
	wantRatio := 1.0
	if measured {
		for i, event := range events {
			if event.Kind != agent.ModelResponse {
				continue
			}
			baseline, ok, err := conversationFromEvents(events[:i+1])
			if err != nil || !ok || baseline.CharsPerToken <= 1 {
				t.Fatalf("HTTP baseline=%+v found=%t err=%v", baseline, ok, err)
			}
			wantRatio = baseline.CharsPerToken
			break
		}
	}
	if restored.CharsPerToken != wantRatio || live.CharsPerToken != wantRatio {
		t.Fatalf("ratio restored=%g live=%g want=%g", restored.CharsPerToken, live.CharsPerToken, wantRatio)
	}
	checkCLIRestoreItems(t, events, restored.Items)
	// Item names are event-only metadata on function_call_output.
	for i := range live.Items {
		if live.Items[i].Kind == "function_call_output" {
			live.Items[i].Name = ""
		}
	}
	if !reflect.DeepEqual(restored.Items, live.Items) {
		t.Fatalf("restored items differ from live conversation:\nrestored=%+v\nlive=%+v", restored.Items, live.Items)
	}
}

func checkCLIRestoreItems(t *testing.T, events []store.Event, restored []codex.Item) {
	t.Helper()
	requests, err := RunRequests(events)
	if err != nil || len(requests) != 3 {
		t.Fatalf("requests=%d err=%v", len(requests), err)
	}
	for _, items := range [][]codex.Item{restored, requests[1].Items, requests[2].Items} {
		foundRejection := false
		for _, item := range items {
			if item.CallID == "native" || strings.Contains(item.Output, "native output") {
				t.Fatalf("native progress entered conversation: %+v", item)
			}
			if item.Kind == "function_call_output" && item.CallID == "submit-0" {
				foundRejection = strings.Contains(item.Output, "submit rejected: summary first line")
			}
		}
		if !foundRejection {
			t.Fatal("submit rejection missing from restored conversation or next request")
		}
	}
	checkCLIRestoreNativeLogs(t, events)
}

func checkCLIRestoreNativeLogs(t *testing.T, events []store.Event) {
	t.Helper()
	// Native logs must be present for their absence from context to be meaningful.
	var nativeCalls, nativeResults int
	for _, event := range events {
		var fields map[string]any
		if err := json.Unmarshal([]byte(event.Payload), &fields); err != nil {
			t.Fatal(err)
		}
		if fields["call_id"] == "native" {
			if event.Kind == agent.ToolCall {
				nativeCalls++
			}
			if event.Kind == agent.ToolResult && fields["type"] == "cli_tool_output" {
				nativeResults++
			}
		}
	}
	if nativeCalls < 2 || nativeCalls != nativeResults {
		t.Fatalf("native calls=%d results=%d", nativeCalls, nativeResults)
	}
}
