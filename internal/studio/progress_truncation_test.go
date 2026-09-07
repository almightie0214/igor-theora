package studio

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestProgressTruncatedLeadingWhitespaceDoesNotRenew(t *testing.T) {
	s, c, _ := loopFixture(t)
	if _, _, err := s.beginLoop(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	p := newProgressTracker(ProgressPolicy{Revision: "truncation-fixture", WindowSteps: 1}, "view")
	r := LoopResult{}
	for i, want := range []string{"request_checkpoint", "correct", "suspend"} {
		content := strings.Repeat(" ", i) + strings.Repeat("x", MaxToolOutputBytes+1)
		tool := &LoopTool{Name: "workspace.write", Path: fmt.Sprintf("large-%d.txt", i), Content: content}
		result, err := s.DispatchTool(context.Background(), ToolCall{Lane: c.Lane, Run: c.Run, Invocation: fmt.Sprintf("inv-%d", i), ID: fmt.Sprintf("call-%d", i), Tool: tool.Name, Path: tool.Path, Content: []byte(content)})
		if err != nil || result.Status != ToolSucceeded || !result.Truncated {
			t.Fatalf("broker: %+v %v", result, err)
		}
		p.observe(tool, result)
		checkpoint := p.advance(&r, result.Invocation)
		if checkpoint.Generation != 1 || checkpoint.Action != want {
			t.Fatalf("leading whitespace renewed truncated material: %+v", checkpoint)
		}
	}
}
