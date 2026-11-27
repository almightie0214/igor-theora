package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestGoalChatTool(t *testing.T) {
	t.Run("visibility", checkGoalChatVisibility)
	t.Run("invalid arguments", checkGoalChatArguments)
	t.Run("paging and truncation", checkGoalChatPaging)
	t.Run("callback errors", checkGoalChatCallbackErrors)
	t.Run("tool result marker", checkGoalChatResultMarker)
}

func checkGoalChatVisibility(t *testing.T) {
	for _, role := range []string{"implementer", "reviewer", "advisor", "cause", "designer", "retro", "checker", "librarian"} {
		for _, enabled := range []bool{false, true} {
			s := Spec{Role: role}
			if enabled {
				s.GoalChat = func(context.Context, int64) (string, error) { return "", nil }
			}
			found := false
			for _, tool := range specTools(s) {
				if tool.Name != "read_goal_chat" {
					continue
				}
				found = true
				assertGoalChatSchema(t, tool)
			}
			if found != enabled {
				t.Fatalf("role=%s enabled=%v advertised=%v", role, enabled, found)
			}
		}
	}
	s, p := testSpec(t, response(call("read_goal_chat", `{"input":7}`)), response(roleEnd("implementer")))
	var events []goalChatEvent
	s.Sink = recordGoalChatEvents(&events)
	if _, err := Run(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	if hasGoalChatTool(p.requests[0].Tools) {
		t.Fatal("nil GoalChat advertised read_goal_chat")
	}
	if got := goalChatCallOutput(t, p.requests[1].Items, "read_goal_chat"); got != "unknown tool: read_goal_chat" {
		t.Fatalf("unexposed call output=%q", got)
	}
	if got, ok := goalChatReadMarker(t, events, "read_goal_chat"); ok {
		t.Fatalf("unexposed call recorded goal_chat_read=%d", got)
	}
	out, denied, stats := executeToolObserved(t.Context(), Spec{Role: "implementer"}, call("read_goal_chat", `{"input":7}`), nil)
	if !denied || !strings.HasPrefix(out, "tool_denied:") || stats.goalChatInput != 0 {
		t.Fatalf("unavailable call: out=%q denied=%v stats=%+v", out, denied, stats)
	}
}

func assertGoalChatSchema(t *testing.T, tool codex.ToolSpec) {
	t.Helper()
	var schema struct {
		Required             []string
		AdditionalProperties *bool `json:"additionalProperties"`
		Properties           map[string]struct{ Type string }
	}
	if err := json.Unmarshal(tool.Parameters, &schema); err != nil {
		t.Fatal(err)
	}
	if len(schema.Required) != 1 || schema.Required[0] != "input" ||
		schema.AdditionalProperties == nil || *schema.AdditionalProperties ||
		schema.Properties["input"].Type != "integer" ||
		schema.Properties["offset"].Type != "integer" ||
		schema.Properties["limit"].Type != "integer" ||
		len(schema.Properties) != 3 {
		t.Fatalf("invalid read_goal_chat schema: %s", tool.Parameters)
	}
}

func checkGoalChatArguments(t *testing.T) {
	s := Spec{
		Role: "implementer",
		GoalChat: func(context.Context, int64) (string, error) {
			t.Fatal("invalid argument reached GoalChat callback")
			return "", nil
		},
	}
	for _, raw := range []string{
		`{}`, `null`, `[]`, `{"input":1} {}`,
		`{"input":0}`, `{"input":-3}`, `{"input":null}`, `{"input":"1"}`, `{"input":1.5}`,
		`{"Input":1}`, `{"input":1,"extra":1}`,
		`{"input":1,"offset":null}`, `{"input":1,"limit":null}`,
		`{"input":1,"offset":0}`, `{"input":1,"offset":-1}`,
		`{"input":1,"limit":0}`, `{"input":1,"limit":-1}`, `{"input":1,"limit":2001}`, `{"input":1,"limit":1.5}`,
	} {
		out, denied, stats := executeToolObserved(t.Context(), s, call("read_goal_chat", raw), nil)
		if denied || !strings.HasPrefix(out, "tool_error:") || stats.goalChatInput != 0 {
			t.Fatalf("invalid args %s: out=%q denied=%v stats=%+v", raw, out, denied, stats)
		}
	}
}

func checkGoalChatPaging(t *testing.T) {
	sample := "line one\nline two\nline three\nline four\n"
	for _, tc := range []struct {
		name, text, raw, want string
		wantInput             int64
	}{
		{"full", sample, `{"input":42}`, "Task input 42: 4 lines, showing 1-4\n1: line one\n2: line two\n3: line three\n4: line four\n", 42},
		{"paged", sample, `{"input":42,"offset":2,"limit":2}`, "Task input 42: 4 lines, showing 2-3\n2: line two\n3: line three\n", 42},
		{"last line", sample, `{"input":42,"offset":4,"limit":1}`, "Task input 42: 4 lines, showing 4-4\n4: line four\n", 42},
		{"just past end", sample, `{"input":42,"offset":5,"limit":1}`, "Task input 42: 4 lines, showing 0-0\n", 0},
		{"far past end", sample, `{"input":42,"offset":2000,"limit":1}`, "Task input 42: 4 lines, showing 0-0\n", 0},
		{"empty text", "", `{"input":42}`, "Task input 42: 0 lines, showing 0-0\n", 0},
	} {
		s := Spec{
			Role: "implementer",
			GoalChat: func(_ context.Context, input int64) (string, error) {
				if input != 42 {
					return "", fmt.Errorf("unexpected input %d", input)
				}
				return tc.text, nil
			},
		}
		out, denied, stats := executeToolObserved(t.Context(), s, call("read_goal_chat", tc.raw), nil)
		if denied || out != tc.want || stats.goalChatInput != tc.wantInput {
			t.Fatalf("%s: out=%q denied=%v stats=%+v", tc.name, out, denied, stats)
		}
	}
	checkGoalChatLongLine(t)
	checkGoalChatManyLines(t)
}

func checkGoalChatLongLine(t *testing.T) {
	t.Helper()
	longText := strings.Repeat("가a🙂", 25000)
	s := Spec{
		Role:     "reviewer",
		GoalChat: func(context.Context, int64) (string, error) { return longText, nil },
	}
	var restored strings.Builder
	for offset := 1; restored.Len() < len(longText); offset++ {
		raw := fmt.Sprintf(`{"input":9,"offset":%d,"limit":1}`, offset)
		out, denied, stats := executeToolObserved(t.Context(), s, call("read_goal_chat", raw), nil)
		if denied || stats.goalChatInput != 9 || len(out) > toolOutputLimit || !utf8.ValidString(out) {
			t.Fatalf("chunk %d: denied=%v stats=%+v bytes=%d", offset, denied, stats, len(out))
		}
		head, body, ok := strings.Cut(out, "\n")
		if !ok || !strings.Contains(head, fmt.Sprintf("lines, showing %d-%d", offset, offset)) {
			t.Fatalf("chunk %d header=%q", offset, head)
		}
		chunk, ok := strings.CutPrefix(strings.TrimSuffix(body, "\n"), fmt.Sprintf("%d: ", offset))
		if !ok || chunk == "" {
			t.Fatalf("chunk %d body=%q", offset, body)
		}
		restored.WriteString(chunk)
	}
	if restored.String() != longText {
		t.Fatal("offset pages did not restore the complete long line")
	}
}

func checkGoalChatManyLines(t *testing.T) {
	t.Helper()
	manyLines := strings.Repeat("a numbered chat line\n", 4000)
	s := Spec{
		Role:     "reviewer",
		GoalChat: func(context.Context, int64) (string, error) { return manyLines, nil },
	}
	out, denied, stats := executeToolObserved(t.Context(), s, call("read_goal_chat", `{"input":10}`), nil)
	if denied || stats.goalChatInput != 10 || len(out) > toolOutputLimit {
		t.Fatalf("many lines: denied=%v stats=%+v bytes=%d", denied, stats, len(out))
	}
	head, _, _ := strings.Cut(out, "\n")
	if !strings.HasPrefix(head, "Task input 10: 4000 lines, showing 1-") || strings.HasSuffix(head, "-4000") {
		t.Fatalf("expected truncated showing range, got %q", head)
	}
}

func checkGoalChatCallbackErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"plain error", errors.New("no Goal chat source")},
		{"path denial error", pathDenial("must still be tool_error")},
	} {
		s := Spec{
			Role: "implementer",
			GoalChat: func(context.Context, int64) (string, error) {
				return "", tc.err
			},
		}
		out, denied, stats := executeToolObserved(t.Context(), s, call("read_goal_chat", `{"input":5}`), nil)
		if denied || !strings.HasPrefix(out, "tool_error:") || !strings.Contains(out, tc.err.Error()) || stats.goalChatInput != 0 {
			t.Fatalf("%s: out=%q denied=%v stats=%+v", tc.name, out, denied, stats)
		}
	}
	// Ten callback failures must not trigger tool_denied termination.
	s, p := testSpec(t)
	s.Limits.NoProgressWindow = 100
	s.GoalChat = func(context.Context, int64) (string, error) { return "", errors.New("not in this Goal") }
	for range 10 {
		p.responses = append(p.responses, response(call("read_goal_chat", `{"input":5}`)))
	}
	p.responses = append(p.responses, response(roleEnd("implementer")))
	res, err := Run(t.Context(), s)
	if err != nil || res.Kind != "submit" {
		t.Fatalf("callback errors counted as denials: kind=%q err=%v", res.Kind, err)
	}
}

func checkGoalChatResultMarker(t *testing.T) {
	okFull := codex.Item{Kind: "function_call", CallID: "c-ok", Name: "read_goal_chat", Arguments: `{"input":7}`}
	okPaged := codex.Item{Kind: "function_call", CallID: "c-paged", Name: "read_goal_chat", Arguments: `{"input":8,"offset":2,"limit":1}`}
	pastEnd := codex.Item{Kind: "function_call", CallID: "c-empty", Name: "read_goal_chat", Arguments: `{"input":8,"offset":2000,"limit":1}`}
	blankText := codex.Item{Kind: "function_call", CallID: "c-blank", Name: "read_goal_chat", Arguments: `{"input":11}`}
	badArgs := codex.Item{Kind: "function_call", CallID: "c-args", Name: "read_goal_chat", Arguments: `{"input":0}`}
	badCallback := codex.Item{Kind: "function_call", CallID: "c-err", Name: "read_goal_chat", Arguments: `{"input":99}`}
	s, p := testSpec(t, response(okFull, okPaged, pastEnd, blankText, badArgs, badCallback), response(roleEnd("implementer")))
	s.GoalChat = func(_ context.Context, input int64) (string, error) {
		switch input {
		case 7:
			return "first\nsecond\n", nil
		case 8:
			return "alpha\nbeta\ngamma\n", nil
		case 11:
			return "", nil
		default:
			return "", fmt.Errorf("Task input %d has no Goal chat answer source", input)
		}
	}
	var events []goalChatEvent
	s.Sink = recordGoalChatEvents(&events)
	res, err := Run(t.Context(), s)
	if err != nil || res.Kind != "submit" || !hasGoalChatTool(p.requests[0].Tools) {
		t.Fatalf("run failed: kind=%q err=%v", res.Kind, err)
	}
	if got := goalChatCallOutput(t, p.requests[1].Items, "c-empty"); got != "Task input 8: 3 lines, showing 0-0\n" {
		t.Fatalf("c-empty output=%q", got)
	}
	if got, ok := goalChatReadMarker(t, events, "c-ok"); !ok || got != 7 {
		t.Fatalf("c-ok goal_chat_read=%d ok=%v", got, ok)
	}
	if got, ok := goalChatReadMarker(t, events, "c-paged"); !ok || got != 8 {
		t.Fatalf("c-paged goal_chat_read=%d ok=%v", got, ok)
	}
	for _, id := range []string{"c-empty", "c-blank", "c-args", "c-err"} {
		if got, ok := goalChatReadMarker(t, events, id); ok {
			t.Fatalf("%s recorded goal_chat_read=%d", id, got)
		}
	}
}

type goalChatEvent struct {
	kind    string
	payload json.RawMessage
}

func recordGoalChatEvents(events *[]goalChatEvent) Sink {
	return func(kind string, payload json.RawMessage) error {
		*events = append(*events, goalChatEvent{kind: kind, payload: append(json.RawMessage(nil), payload...)})
		return nil
	}
}

func hasGoalChatTool(tools []codex.ToolSpec) bool {
	for _, tool := range tools {
		if tool.Name == "read_goal_chat" {
			return true
		}
	}
	return false
}

func goalChatCallOutput(t *testing.T, items []codex.Item, callID string) string {
	t.Helper()
	for _, item := range items {
		if item.Kind == "function_call_output" && item.CallID == callID {
			return item.Output
		}
	}
	t.Fatalf("missing output for call %s", callID)
	return ""
}

func goalChatReadMarker(t *testing.T, events []goalChatEvent, callID string) (int64, bool) {
	t.Helper()
	for _, event := range events {
		if event.kind != ToolResult {
			continue
		}
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(event.payload, &raw); err != nil {
			t.Fatal(err)
		}
		var id string
		if json.Unmarshal(raw["call_id"], &id) != nil || id != callID {
			continue
		}
		markerRaw, ok := raw["goal_chat_read"]
		if !ok {
			return 0, false
		}
		var marker struct {
			Input int64 `json:"input"`
		}
		if err := json.Unmarshal(markerRaw, &marker); err != nil {
			t.Fatalf("invalid goal_chat_read marker %s: %v", markerRaw, err)
		}
		return marker.Input, true
	}
	t.Fatalf("missing tool_result event for call %s", callID)
	return 0, false
}
