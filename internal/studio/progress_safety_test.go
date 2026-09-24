package studio

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestProgressCorrectionAndSignalSafety(t *testing.T) {
	p := newProgressTracker(ProgressPolicy{Revision: "test", WindowSteps: 1}, "view")
	r := LoopResult{}
	for _, want := range []string{"renew", "correct", "investigate", "investigate"} {
		p.checkpoint.Report = "I am making progress"
		p.observe(ToolCall{Tool: "workspace.read"}, ToolResult{Status: ToolFailed, Output: []byte("new error")})
		got := p.advance(&r, "inv")
		if got.Action != want || got.LeaseThroughStep != got.Step+1 || want == "correct" && got.Guidance == "" || want == "investigate" && got.Report == "" {
			t.Fatalf("%+v", got)
		}
	}
	p = newProgressTracker(ProgressPolicy{Revision: "test", WindowSteps: 1}, "view")
	p.observe(ToolCall{Tool: "workspace.write"}, ToolResult{Status: ToolSucceeded, Output: []byte("a b")})
	if p.advance(&r, "inv").Action != "renew" {
		t.Fatal("new material did not renew")
	}
	p.observe(ToolCall{Tool: "workspace.write"}, ToolResult{Status: ToolSucceeded, Output: []byte("a\n b ")})
	if p.advance(&r, "inv").Action != "correct" {
		t.Fatal("whitespace renewed")
	}
	p.observe(ToolCall{Tool: "source.read"}, ToolResult{Status: ToolSucceeded, Output: []byte("a")})
	if p.advance(&r, "inv").Action != "correct" {
		t.Fatal("source slice renewed")
	}
	p.observe(ToolCall{Tool: "workspace.write"}, ToolResult{Status: ToolSucceeded, Output: []byte("real correction")})
	if c := p.advance(&r, "inv"); c.Action != "renew" || c.NoProgressWindows != 0 || c.Guidance != "" {
		t.Fatalf("%+v", c)
	}
}

func TestRepeatedFailureIsInvestigationNotPersistenceWait(t *testing.T) {
	cause := &repeatedToolFailureError{report: "same failure after correction"}
	err := progressObservationError(cause)
	var repeated *repeatedToolFailureError
	if !errors.As(err, &repeated) || len(runtimeWaitReasons(err)) != 0 {
		t.Fatalf("repeated failure was converted to a retry wait: %v", err)
	}
}

func TestProgressCorrectionIsPublicEvidence(t *testing.T) {
	s, command, _ := loopFixture(t)
	if _, _, err := s.beginLoop(context.Background(), command); err != nil {
		t.Fatal(err)
	}
	checkpoint := ProgressCheckpoint{Step: 2, Action: "correct", Signal: "repeated_tool_failure", Invocation: "inv-2", Guidance: "private correction"}
	if err := s.saveProgress(context.Background(), command.Lane, command.Run, checkpoint); err != nil {
		t.Fatal(err)
	}
	events, err := s.QueryEvidence(context.Background(), command.Lane, command.Run, 0, 10)
	if err != nil || len(events) != 1 || events[0].Kind != "progress" || events[0].Reference != "correct" {
		t.Fatalf("events=%+v err=%v", events, err)
	}
}

func TestRepeatedToolFailureOverridesPatchChurn(t *testing.T) {
	p := newProgressTracker(ProgressPolicy{Revision: "test", WindowSteps: 2}, "view")
	r := LoopResult{}
	patch := func(output string) {
		p.observe(ToolCall{Tool: "workspace.patch", Path: "web/test.mjs"}, ToolResult{Status: ToolSucceeded, Output: []byte(output)})
	}
	fail := func() {
		p.observe(ToolCall{Tool: "process.run", Executable: "node", Args: []string{"web/test.mjs"}}, ToolResult{Status: ToolFailed, Output: []byte("browser assertion: rows 0")})
	}

	patch("first change")
	p.advance(&r, "inv-1")
	fail()
	if got := p.advance(&r, "inv-2"); got.Action != "renew" {
		t.Fatalf("first failure is new evidence: %+v", got)
	}
	patch("second change")
	p.advance(&r, "inv-3")
	fail()
	correct := p.advance(&r, "inv-4")
	if correct.Action != "correct" || !strings.Contains(correct.Guidance, "process.run") {
		t.Fatalf("same failure did not produce a concrete correction: %+v", correct)
	}
	p = newProgressTracker(ProgressPolicy{Revision: "test", WindowSteps: 2}, "view")
	p.checkpoint = correct
	patch("third change")
	p.advance(&r, "inv-5")
	fail()
	investigate := p.advance(&r, "inv-6")
	if investigate.Action != "investigate" || investigate.Report == "" {
		t.Fatalf("same failure after correction did not request investigation: %+v", investigate)
	}
}
