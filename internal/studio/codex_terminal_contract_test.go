package studio

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func changedCompletedStream(t *testing.T, raw string, change func(map[string]any)) string {
	t.Helper()
	var out strings.Builder
	for _, line := range strings.Split(raw, "\n\n") {
		if line == "" {
			continue
		}
		var e map[string]any
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &e); err != nil {
			t.Fatal(err)
		}
		if e["type"] == "response.completed" {
			change(e["response"].(map[string]any))
		}
		body, _ := json.Marshal(e)
		fmt.Fprintf(&out, "data: %s\n\n", body)
	}
	return out.String()
}

func TestCodexAcceptsCompactCompleted(t *testing.T) {
	r, _ := capacityFixture()
	for _, form := range []string{"missing", "null", "empty"} {
		raw := changedCompletedStream(t, codecStream(), func(response map[string]any) {
			delete(response, "status")
			switch form {
			case "missing":
				delete(response, "output")
			case "null":
				response["output"] = nil
			case "empty":
				response["output"] = []any{}
			}
		})
		out, err := DecodeCodexInvocation(r, []byte(raw))
		if err != nil || out.Result.Terminal.Reason != "tool_calls" || len(out.Mappings) != 1 {
			t.Errorf("compact %s: %v", form, err)
		}
	}
}

func TestCodexIgnoresNonsemanticToolMirrorFields(t *testing.T) {
	r, _ := capacityFixture()
	raw := changedCompletedStream(t, codecStream(), func(response map[string]any) {
		item := response["output"].([]any)[1].(map[string]any)
		delete(item, "status")
		item["content"] = []any{}
		item["summary"] = []any{}
	})
	if _, err := DecodeCodexInvocation(r, []byte(raw)); err != nil {
		t.Fatal("optional Tool metadata mirror rejected", err)
	}
}

func TestCodexTerminalReasonsAndSafeFieldObservations(t *testing.T) {
	for _, tc := range []struct {
		name, reason, field string
		change              func(map[string]any)
	}{
		{"id", "terminal_id_mismatch", "id", func(r map[string]any) { r["id"] = "secret-id-sentinel" }},
		{"status", "terminal_status_mismatch", "status", func(r map[string]any) { r["status"] = "failed" }},
		{"name", "terminal_output_mismatch", "name", func(r map[string]any) { r["output"].([]any)[1].(map[string]any)["name"] = "secret-name-sentinel" }},
		{"arguments", "terminal_output_mismatch", "arguments", func(r map[string]any) {
			r["output"].([]any)[1].(map[string]any)["arguments"] = `{"path":"secret-path-sentinel"}`
		}},
		{"call-id", "terminal_output_mismatch", "call_id", func(r map[string]any) { r["output"].([]any)[1].(map[string]any)["call_id"] = "secret-call-sentinel" }},
		{"text", "terminal_output_mismatch", "content.text", func(r map[string]any) {
			r["output"].([]any)[0].(map[string]any)["content"].([]any)[0].(map[string]any)["text"] = "secret-text-sentinel"
		}},
		{"missing-id", "terminal_output_mismatch", "id", func(r map[string]any) { delete(r["output"].([]any)[1].(map[string]any), "id") }},
		{"usage", "terminal_usage_invalid", "", func(r map[string]any) { r["usage"].(map[string]any)["input_tokens"] = -1 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := capacityFixture()
			out, err := DecodeCodexInvocation(r, []byte(changedCompletedStream(t, codecStream(), tc.change)))
			if err == nil || out.StreamFailure == nil || out.StreamFailure.Reason != tc.reason {
				t.Fatal("terminal reason lost", err)
			}
			if tc.field != "" && (out.StreamFailure.TerminalMismatch == nil || out.StreamFailure.TerminalMismatch.Field != tc.field) {
				t.Fatal("field diagnostic missing")
			}
			encoded, _ := json.Marshal(out.StreamFailure)
			if strings.Contains(string(encoded), "sentinel") {
				t.Fatal("terminal values leaked")
			}
			if len(out.Events) != 0 || out.Result.Terminal.Effect != "" {
				t.Fatal("contradiction became terminal")
			}
		})
	}
}

func TestCompactTerminalCannotCloseOpenItem(t *testing.T) {
	r, _ := capacityFixture()
	raw := "data: {\"type\":\"response.created\",\"response\":{\"id\":\"r\",\"status\":\"in_progress\"}}\n\ndata: {\"type\":\"response.output_item.added\",\"output_index\":0,\"item\":{\"id\":\"m\",\"type\":\"message\"}}\n\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"r\"}}\n\n"
	out, err := DecodeCodexInvocation(r, []byte(raw))
	if err == nil || out.StreamFailure.Reason != "terminal_output_mismatch" || out.StreamFailure.TerminalMismatch.Field != "open_item" {
		t.Fatal("open item became complete")
	}
}

func TestCodexTerminalStatusPresence(t *testing.T) {
	for _, target := range []string{"response", "message", "function_call"} {
		for _, status := range []string{"missing", "null", "completed", "in_progress", "failed"} {
			t.Run(target+"/"+status, func(t *testing.T) {
				raw := changedCompletedStream(t, codecStream(), func(response map[string]any) {
					item := response
					if target == "message" {
						item = response["output"].([]any)[0].(map[string]any)
					}
					if target == "function_call" {
						item = response["output"].([]any)[1].(map[string]any)
					}
					switch status {
					case "missing":
						delete(item, "status")
					case "null":
						item["status"] = nil
					default:
						item["status"] = status
					}
				})
				out, err := DecodeCodexInvocation(codecRequest(), []byte(raw))
				contradiction := status == "in_progress" || status == "failed"
				if (err != nil) != contradiction {
					t.Fatalf("presence contract: %v", err)
				}
				if contradiction && (len(out.Events) != 0 || out.Result.Terminal.Effect != "") {
					t.Fatal("contradiction became terminal")
				}
			})
		}
	}
}
