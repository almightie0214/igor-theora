package studio

import (
	"testing"
)

func TestPatchRejectsMissingOrNullReplacement(t *testing.T) {
	for _, raw := range []string{
		`{"files":[{"path":"a","operation":"update","hunks":[{"old":"keep"}]}]}`,
		`{"files":[{"path":"a","operation":"update","hunks":[{"old":"keep","new":null}]}]}`,
		`{"files":[{"path":"a","operation":"create"}]}`,
	} {
		if _, err := decodeNativeTool(InvocationToolCall{ID: "call", Invocation: "inv", Name: "workspace.patch", Arguments: []byte(raw)}); err == nil {
			t.Fatalf("incomplete destructive input accepted: %s", raw)
		}
	}
}

func TestGeneralNativeToolsExposed(t *testing.T) {
	definitions := nativeToolDefinitions([]string{"workspace.patch", "process.run"})
	if len(definitions) != 2 {
		t.Fatalf("general tools missing: %+v", definitions)
	}
	for _, c := range []InvocationToolCall{
		{ID: "patch", Invocation: "inv", Name: "workspace.patch", Arguments: []byte(`{"files":[{"path":"a.txt","operation":"update","hunks":[{"old":"before","new":"after"}]}]}`)},
		{ID: "process", Invocation: "inv", Name: "process.run", Arguments: []byte(`{"executable":"C:/Windows/System32/cmd.exe","args":["/d","/c","echo hello"]}`)},
	} {
		if _, err := decodeNativeTool(c); err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
	}
}
