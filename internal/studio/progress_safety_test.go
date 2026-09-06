package studio

import (
	"context"
	"testing"
)

func TestProgressCorrectionAndSignalSafety(t *testing.T) {
	p := newProgressTracker(ProgressPolicy{Revision: "test", WindowSteps: 1}, "view")
	r := LoopResult{}
	for _, want := range []string{"request_checkpoint", "correct", "suspend"} {
		p.observe(&LoopTool{Name: "workspace.read"}, ToolResult{Status: ToolFailed, Output: []byte("new error")})
		if got := p.advance(&r, "inv"); got.Action != want || got.Generation != 1 {
			t.Fatalf("%+v", got)
		}
	}
	p = newProgressTracker(ProgressPolicy{Revision: "test", WindowSteps: 1}, "view")
	p.observe(&LoopTool{Name: "workspace.write"}, ToolResult{Status: ToolSucceeded, Output: []byte("a b")})
	if p.advance(&r, "inv").Action != "renew" {
		t.Fatal("new material did not renew")
	}
	p.observe(&LoopTool{Name: "workspace.write"}, ToolResult{Status: ToolSucceeded, Output: []byte("a\n b ")})
	if p.advance(&r, "inv").Action != "request_checkpoint" {
		t.Fatal("whitespace renewed")
	}
	p.observe(&LoopTool{Name: "source.read"}, ToolResult{Status: ToolSucceeded, Output: []byte("a")})
	if p.advance(&r, "inv").Action != "correct" {
		t.Fatal("source slice renewed")
	}
	p.observe(&LoopTool{Name: "workspace.write"}, ToolResult{Status: ToolSucceeded, Output: []byte("real correction")})
	if c := p.advance(&r, "inv"); c.Action != "renew" || c.NoProgressWindows != 0 {
		t.Fatalf("%+v", c)
	}
}

func TestProgressPolicyRequiredAndCheckpointAppendOnly(t *testing.T) {
	s, c, port := loopFixture(t)
	executor := NewAgentExecutor(s, loopHTTP(s, "http://127.0.0.1:1"), port)
	c.Progress = ProgressPolicy{}
	if _, err := executor.Execute(context.Background(), c); err == nil {
		t.Fatal("unset progress policy accepted")
	}
	c.Progress = ProgressPolicy{Revision: "test", WindowSteps: 2}
	if _, fresh, err := s.beginLoop(context.Background(), c); err != nil || !fresh {
		t.Fatal(err)
	}
	checkpoint := ProgressCheckpoint{Step: 1, Generation: 1}
	if err := s.saveProgress(context.Background(), c.Lane, c.Run, checkpoint); err != nil {
		t.Fatal(err)
	}
	checkpoint.Generation = 9
	if err := s.saveProgress(context.Background(), c.Lane, c.Run, checkpoint); err == nil {
		t.Fatal("checkpoint overwritten")
	}
	if _, _, err := s.beginLoop(context.Background(), c); err == nil {
		t.Fatal("checkpoint enabled crash replay")
	}
}
