package testdir

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

var serial atomic.Uint64

// Call encodes alternating parameter names and values as a provider tool call.
func Call(name string, fields ...any) codex.Item {
	params := map[string]any{}
	for i := 0; i < len(fields); i += 2 {
		params[fields[i].(string)] = fields[i+1]
	}
	data, err := json.Marshal(params)
	if err != nil {
		panic(err)
	}
	return codex.Item{Kind: "function_call", Name: name, CallID: fmt.Sprintf("call%d", serial.Add(1)), Arguments: string(data)}
}

// Reply wraps model output items in a completed provider response.
func Reply(items ...codex.Item) codex.Response {
	return codex.Response{Status: "completed", Items: items}
}

// Text returns a completed assistant message.
func Text(text string) codex.Response {
	return Reply(codex.Item{Kind: "message", Role: "assistant", Text: text})
}

// HasTool checks whether the provider was offered a named function.
func HasTool(q codex.Request, name string) bool {
	return slices.ContainsFunc(q.Tools, func(t codex.ToolSpec) bool { return t.Name == name })
}

// ContainsText searches message text and tool output.
func ContainsText(q codex.Request, text string) bool {
	return slices.ContainsFunc(q.Items, func(i codex.Item) bool { return strings.Contains(i.Text, text) || strings.Contains(i.Output, text) })
}

// HasMessage matches a complete message from the given role.
func HasMessage(q codex.Request, role, text string) bool {
	return slices.ContainsFunc(q.Items, func(i codex.Item) bool { return i.Role == role && i.Text == text })
}

// ToolOutput finds the output for callID, or the latest tool output when callID is empty.
func ToolOutput(q codex.Request, callID string) string {
	for _, item := range slices.Backward(q.Items) {
		if item.Kind == "function_call_output" && (callID == "" || item.CallID == callID) {
			return item.Output
		}
	}
	return ""
}

func HostWorker(ctx context.Context, exe, dir string, policy sandbox.Policy, env sandbox.Env) (taskloop.Worker, error) {
	return sandbox.StartHost(ctx, exe, dir, env.State, policy.Stall)
}

func CallReply(name string, fields ...any) codex.Response {
	return Reply(Call(name, fields...))
}

func NoFindings() codex.Response { return CallReply("report", "findings", []any{}) }

// JSONInput decodes a JSON object sent as a user message.
func JSONInput[T any](q codex.Request) (T, error) {
	for _, item := range q.Items {
		var value T
		if item.Role == "user" && strings.HasPrefix(strings.TrimSpace(item.Text), "{") && json.Unmarshal([]byte(item.Text), &value) == nil {
			return value, nil
		}
	}
	return *new(T), fmt.Errorf("no JSON input in %v", q.Items)
}
