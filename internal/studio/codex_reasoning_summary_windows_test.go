package studio

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func reasoningSummaryStream(t *testing.T, encrypted bool) string {
	t.Helper()
	var out strings.Builder
	for _, line := range strings.Split(privateToolStream(t), "\n\n") {
		if line == "" {
			continue
		}
		var event map[string]any
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &event); err != nil {
			t.Fatal(err)
		}
		if event["type"] == "response.output_item.done" && event["output_index"] == float64(2) {
			for _, kind := range []string{"response.reasoning_summary_part.added", "response.reasoning_summary_text.delta", "response.reasoning_summary_text.done", "response.reasoning_summary_part.done"} {
				extra := map[string]any{"type": kind, "item_id": "p", "summary_index": 0, "delta": "private-summary-sentinel", "text": "private-summary-sentinel", "part": map[string]any{"type": "summary_text", "text": "private-summary-sentinel"}}
				raw, _ := json.Marshal(extra)
				fmt.Fprintf(&out, "data: %s\n\n", raw)
			}
			setReasoningSummary(event["item"].(map[string]any), encrypted)
		}
		if event["type"] == "response.completed" {
			setReasoningSummary(event["response"].(map[string]any)["output"].([]any)[2].(map[string]any), encrypted)
		}
		raw, _ := json.Marshal(event)
		fmt.Fprintf(&out, "data: %s\n\n", raw)
	}
	return out.String()
}

func setReasoningSummary(item map[string]any, encrypted bool) {
	item["summary"] = []any{map[string]any{"type": "summary_text", "text": "private-summary-sentinel"}}
	if !encrypted {
		delete(item, "encrypted_content")
	}
}

func TestCodexReasoningSummaryKeepsPrivateAndTerminal(t *testing.T) {
	for _, encrypted := range []bool{true, false} {
		r, _ := capacityFixture()
		out, err := DecodeCodexInvocation(r, []byte(reasoningSummaryStream(t, encrypted)))
		if err != nil || out.Result.Terminal.Effect != "ended" || len(out.Private) != 1 {
			t.Fatalf("supported summary/private capture: %v", err)
		}
		public, _ := json.Marshal(out.Events)
		if strings.Contains(string(public), "private-summary-sentinel") || !strings.Contains(string(out.Private[0].ExactBody), "private-summary-sentinel") {
			t.Fatal("private summary lost or published")
		}
		r.Private = []InvocationPrivateRef{out.Private[0].Ref}
		if _, err = EncodeCodexInvocation(r, nil, out.Private); err == nil {
			t.Fatal("unsupported private replay silently enabled")
		}
	}
}
