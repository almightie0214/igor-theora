package studio

import (
	"testing"
)

func TestProgressCorrectionAndSignalSafety(t *testing.T) {
	p := newProgressTracker(ProgressPolicy{Revision: "test", WindowSteps: 1}, "view")
	r := LoopResult{}
	for _, want := range []string{"correct", "correct", "correct", "correct"} {
		p.checkpoint.Report = "I am making progress"
		p.observe(&LoopTool{Name: "workspace.read"}, ToolResult{Status: ToolFailed, Output: []byte("new error")})
		if got := p.advance(&r, "inv"); got.Action != want || got.Generation != 1 || got.Guidance == "" || got.LeaseThroughStep != got.Step+1 {
			t.Fatalf("%+v", got)
		}
	}
	p = newProgressTracker(ProgressPolicy{Revision: "test", WindowSteps: 1}, "view")
	p.observe(&LoopTool{Name: "workspace.write"}, ToolResult{Status: ToolSucceeded, Output: []byte("a b")})
	if p.advance(&r, "inv").Action != "renew" {
		t.Fatal("new material did not renew")
	}
	p.observe(&LoopTool{Name: "workspace.write"}, ToolResult{Status: ToolSucceeded, Output: []byte("a\n b ")})
	if p.advance(&r, "inv").Action != "correct" {
		t.Fatal("whitespace renewed")
	}
	p.observe(&LoopTool{Name: "source.read"}, ToolResult{Status: ToolSucceeded, Output: []byte("a")})
	if p.advance(&r, "inv").Action != "correct" {
		t.Fatal("source slice renewed")
	}
	p.observe(&LoopTool{Name: "workspace.write"}, ToolResult{Status: ToolSucceeded, Output: []byte("real correction")})
	if c := p.advance(&r, "inv"); c.Action != "renew" || c.NoProgressWindows != 0 || c.Guidance != "" {
		t.Fatalf("%+v", c)
	}
}
