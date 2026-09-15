package studio

import (
	"context"
	"os"
	"testing"
)

func TestLoopCorrectsInvalidPatchArguments(t *testing.T) {
	for _, tc := range []struct{ name, args string }{
		{"missing create content", `{"files":[{"path":"p.txt","operation":"create"}]}`},
		{"missing hunk new", `{"files":[{"path":"p.txt","operation":"update","hunks":[{"old":"keep"}]}]}`},
		{"nested type", `{"files":[{"path":"p.txt","operation":"create","content":1}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, c, port := nativeToolsRuntime(t, []string{"workspace.read", "workspace.patch"})
			executeCodexCorrection(t, s, c, port, nativeCallStream("workspace_patch", "c1", tc.args), string(ToolCodeInvalidArgument))
		})
	}
}

func TestInvocationTurnPatchCauseRejectsWriteSibling(t *testing.T) {
	s, loop, port := nativeToolsRuntime(t, []string{"workspace.read", "workspace.write", "workspace.patch"})
	c := composeNativeRequest(t, s, loop, port)
	stream := nativeItemsStream(
		nativeFunctionItem("f1", "c1", "workspace_write", `{"path":"y","content":"z"}`),
		nativeFunctionItem("f2", "c2", "workspace_patch", `{"files":[{"path":"p.txt","operation":"create"}]}`),
	)
	first := dispatchPreparedStream(t, s, c, stream)
	turn := consumeProcessingTurn(t, s, c, first.Dispatch)
	assertCauseAttribution(t, first, turn, ToolCodeInvalidArgument)
	m, err := s.Manifest(context.Background(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.Admission.Execution.Workspace + string(os.PathSeparator) + "y"); err == nil {
		t.Fatal("write executed")
	}
}
