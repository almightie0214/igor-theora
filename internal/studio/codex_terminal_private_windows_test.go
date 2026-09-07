package studio

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestTerminalPrivateMirrorDoesNotReplaceDoneBytes(t *testing.T) {
	r, _ := capacityFixture()
	r.LocalReserveTokens = 16000

	stream := reasoningSummaryStream(t, true)
	original, err := DecodeCodexInvocation(r, []byte(stream))
	if err != nil {
		t.Fatal(err)
	}
	changed := changedCompletedStream(t, stream, func(response map[string]any) {
		item := response["output"].([]any)[2].(map[string]any)
		item["encrypted_content"] = "different-terminal-cipher"
		item["summary"] = []any{}
		item["content"] = []any{}
		item["status"] = "completed"
	})
	out, err := DecodeCodexInvocation(r, []byte(changed))
	if err != nil || len(out.Private) != 1 || !bytes.Equal(out.Private[0].ExactBody, original.Private[0].ExactBody) {
		t.Fatal("private item.done authority lost", err)
	}
	public, _ := json.Marshal(out.Events)
	if strings.Contains(string(public), "private-summary-sentinel") || strings.Contains(string(public), "cipher") {
		t.Fatal("private duplicate exposed")
	}
}
