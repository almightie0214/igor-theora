package claude

import (
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestClaudePacketCacheBreakpoint(t *testing.T) {
	packet := codex.Item{Kind: "message", Role: "user", Text: "task packet"}
	suffix := []codex.Item{
		{Kind: "function_call", CallID: "c", Name: "read_file", Arguments: `{}`},
		{Kind: "function_call_output", CallID: "c", Output: "contents"},
	}
	for _, items := range [][]codex.Item{
		{packet},
		append([]codex.Item{packet}, suffix...),
		append([]codex.Item{packet, {Kind: "message", Role: "user", Text: "# Checkpoint\n{}"}}, suffix...),
	} {
		raw, err := encodeRequest(codex.Request{Instructions: "rules", Items: items})
		if err != nil {
			t.Fatal(err)
		}
		body := jsonValue(t, raw).(map[string]any)
		system := body["system"].([]any)
		messages := body["messages"].([]any)
		control := map[string]any{"type": "ephemeral", "ttl": "1h"}
		first := messages[0].(map[string]any)["content"].([]any)[0].(map[string]any)
		lastBlocks := messages[len(messages)-1].(map[string]any)["content"].([]any)
		for _, block := range []map[string]any{system[1].(map[string]any), first, lastBlocks[len(lastBlocks)-1].(map[string]any)} {
			if !reflect.DeepEqual(block["cache_control"], control) {
				t.Fatalf("cache boundary missing: %s", raw)
			}
		}
		if first["text"] != packet.Text {
			t.Fatalf("packet changed: %v", first)
		}
		count := 0
		for _, msg := range messages {
			for _, block := range msg.(map[string]any)["content"].([]any) {
				if block.(map[string]any)["cache_control"] != nil {
					count++
				}
			}
		}
		// One system boundary, packet and tail; packet-only has one shared boundary.
		want := 3
		if len(items) == 1 {
			want = 2
		}
		if count+1 != want {
			t.Fatalf("breakpoints = %d; want %d: %s", count+1, want, raw)
		}
	}
}
