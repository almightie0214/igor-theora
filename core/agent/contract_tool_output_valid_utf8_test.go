package agent

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestToolOutputValidUTF8(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, raw, want string }{
		{"read_file", "DESIGN은 연\xed\x95", "DESIGN은 연\uFFFD"},
		{"skill", "a\xff\xfe\x80b\xffc", "a\uFFFDb\uFFFDc"},
		{"mcp", "tool_error: bad \xff\xfe", "tool_error: bad \uFFFD"},
		{"valid", "유효한 UTF-8 🙂\n\uFFFD", "유효한 UTF-8 🙂\n\uFFFD"},
		{"boundary", strings.Repeat("\xffA", 30000), clipOutput(strings.Repeat("\uFFFDA", 30000), toolOutputLimit)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkUTF8OutputRecord(t, tc.name, tc.raw, tc.want)
		})
	}
	t.Run("run", checkUTF8RunOutput)
	t.Run("read_output", checkUTF8OutputPages)
}

func checkUTF8OutputPages(t *testing.T) {
	raw := strings.Repeat("\xffA", 30000) + "END"
	want := strings.Repeat("\uFFFDA", 30000) + "END"
	s := Spec{Role: "implementer", OutputDir: t.TempDir(), ReadOutput: func(string) (string, error) { return raw, nil }}
	if err := writeFullOutput(s.OutputDir, "utf8-call", raw); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"utf8-call", "gate-1-1"} {
		readAllOutputPages(t, s, id, want)
	}
	stored, err := os.ReadFile(filepath.Join(s.OutputDir, "utf8-call.txt"))
	if err != nil || string(stored) != raw {
		t.Fatalf("read_output changed file: bytes=%d err=%v", len(stored), err)
	}
}

func checkUTF8RunOutput(t *testing.T) {
	rawBytes := strings.Repeat("A", toolOutputLimit-64) + strings.Repeat("\xffA", 32) + "\xed\x95"
	s := Spec{Role: "implementer", Worktree: t.TempDir(), OutputDir: t.TempDir(), RunAllow: [][]string{{"print"}},
		executor: &scriptedExecutor{run: func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
			return gate.CommandResult{Stdout: []byte(rawBytes), ExitCode: 7}, nil
		}}}
	args, err := json.Marshal(map[string]any{"argv": []string{"print"}})
	if err != nil {
		t.Fatal(err)
	}
	out, denied, _ := executeToolObserved(context.Background(), s, codex.Item{Name: "run", CallID: "utf8-call", Arguments: string(args)}, nil)
	if denied || !utf8.ValidString(out) || len(out) > toolOutputLimit || !strings.Contains(out, "\n[exit 7]") || !strings.Contains(out, "[truncated ") {
		t.Fatalf("run: bytes=%d valid=%v denied=%v tail=%q", len(out), utf8.ValidString(out), denied, out[max(0, len(out)-100):])
	}
	checkUTF8OutputRecord(t, "run", out, out)
	raw, err := os.ReadFile(filepath.Join(s.OutputDir, "utf8-call.txt"))
	want := strings.Repeat("A", toolOutputLimit-64) + strings.Repeat("\xffA", 32) + "\xed\x95"
	if err != nil || string(raw) != want {
		t.Fatalf("raw output file changed: bytes=%d err=%v", len(raw), err)
	}
}

func checkUTF8OutputRecord(t *testing.T, name, raw, want string) {
	s := Spec{}
	events := captureRequestEvents(&s)
	l := loop{spec: s}
	if err := l.finishCall(codex.Item{Name: name, CallID: "utf8-call"}, raw, batchStats{}); err != nil {
		t.Fatal(err)
	}
	item := l.result.Conversation.Items[0]
	if !utf8.ValidString(item.Output) || item.Output != want || len(item.Output) > toolOutputLimit {
		t.Fatalf("conversation output: bytes=%d valid=%v matches=%v", len(item.Output), utf8.ValidString(item.Output), item.Output == want)
	}
	if len(*events) != 1 || (*events)[0].Kind != ToolResult {
		t.Fatalf("events=%v", *events)
	}
	var recorded codex.Item
	if err := json.Unmarshal([]byte((*events)[0].Payload), &recorded); err != nil {
		t.Fatal(err)
	}
	if !utf8.ValidString(recorded.Output) || recorded.Output != item.Output {
		t.Fatal("tool_result output differs from conversation")
	}
	req := codex.Request{Items: l.result.Conversation.Items}
	data, err := l.requestPayload(req)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"tool_result":"utf8-call"`) {
		t.Fatalf("missing tool_result reference: %s", data)
	}
	if err := l.emit(ModelRequest, data); err != nil {
		t.Fatal(err)
	}
	assertRequestRecords(t, *events, []codex.Request{req})
}
