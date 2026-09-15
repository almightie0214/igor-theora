package studio

import (
	"encoding/json"
	"os"
	"testing"
)

func TestPatchRejectsMissingOrNullReplacement(t *testing.T) {
	for _, raw := range []string{
		`{"files":[{"path":"a","operation":"update","hunks":[{"old":"keep"}]}]}`,
		`{"files":[{"path":"a","operation":"update","hunks":[{"old":"keep","new":null}]}]}`,
		`{"files":[{"path":"a","operation":"create"}]}`,
	} {
		_, err := decodeNativeTool(InvocationToolCall{ID: "call", Invocation: "inv", Name: "workspace.patch", Arguments: []byte(raw)})
		got := classifyToolError(err)
		if got == nil || got.Code != ToolCodeInvalidArgument || !got.Code.Correctable() {
			t.Fatalf("incomplete destructive input: %s: %v", raw, err)
		}
	}
}

func TestGeneralNativeToolsExposed(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	processArgs, _ := json.Marshal(map[string]any{"executable": executable, "args": []string{"--fixture"}})
	definitions := nativeToolDefinitions([]string{"workspace.patch", "process.run"})
	if len(definitions) != 2 {
		t.Fatalf("general tools missing: %+v", definitions)
	}
	for _, c := range []InvocationToolCall{
		{ID: "patch", Invocation: "inv", Name: "workspace.patch", Arguments: []byte(`{"files":[{"path":"a.txt","operation":"update","hunks":[{"old":"before","new":"after"}]}]}`)},
		{ID: "process", Invocation: "inv", Name: "process.run", Arguments: processArgs},
	} {
		if _, err := decodeNativeTool(c); err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
	}
}
