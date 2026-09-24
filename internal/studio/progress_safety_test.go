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
		if got.Action != want || want != "investigate" && got.LeaseThroughStep != got.Step+1 || want == "correct" && got.Guidance == "" || want == "investigate" && got.Report == "" {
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
	if err != nil || len(events) != 1 || events[0].Kind != "progress" || events[0].Reference != "failure_correction" {
		t.Fatalf("events=%+v err=%v", events, err)
	}
	checkpoint = ProgressCheckpoint{Step: 3, Action: "correct", Signal: "no_new_material", Invocation: "inv-3", Guidance: "private correction"}
	if err := s.saveProgress(context.Background(), command.Lane, command.Run, checkpoint); err != nil {
		t.Fatal(err)
	}
	events, err = s.QueryEvidence(context.Background(), command.Lane, command.Run, 0, 10)
	if err != nil || len(events) != 2 || events[1].Reference != "correct" {
		t.Fatalf("events=%+v err=%v", events, err)
	}
}

func TestCorrectedFailureInvestigatesBeforeNextWindow(t *testing.T) {
	p := newProgressTracker(ProgressPolicy{Revision: "test", WindowSteps: 4}, "view")
	r := LoopResult{}
	call := ToolCall{Tool: "process.run", Executable: "node", Args: []string{"web/test.mjs"}}
	p.observe(call, ToolResult{Status: ToolFailed, Output: []byte("rows 0")})
	p.advance(&r, "inv-1")
	p.advance(&r, "inv-2")
	p.observe(call, ToolResult{Status: ToolFailed, Output: []byte("rows 0")})
	p.advance(&r, "inv-3")
	correct := p.advance(&r, "inv-4")
	if correct.Action != "correct" {
		t.Fatalf("missing correction: %+v", correct)
	}
	p.observe(call, ToolResult{Status: ToolFailed, Output: []byte("rows 0")})
	if got := p.advance(&r, "inv-5"); got.Action != "investigate" {
		t.Fatalf("recurrence escaped until a later window: %+v", got)
	}
}

func TestProgressReplayRestoresWindowStateWithoutStaleRecurrence(t *testing.T) {
	call := ToolCall{Tool: "process.run", Executable: "node", Args: []string{"web/test.mjs"}}
	r := LoopResult{}
	p := newProgressTracker(ProgressPolicy{Revision: "test", WindowSteps: 2}, "view")
	p.observe(call, ToolResult{Status: ToolFailed, Output: []byte("rows 0")})
	first := p.advance(&r, "inv-1")
	restarted := newProgressTracker(ProgressPolicy{Revision: "test", WindowSteps: 2}, "view")
	restarted.checkpoint = first
	if got := restarted.advance(&r, "inv-2"); got.Action != "renew" {
		t.Fatalf("restart lost in-window progress: %+v", got)
	}

	p = newProgressTracker(ProgressPolicy{Revision: "test", WindowSteps: 2}, "view")
	p.observe(call, ToolResult{Status: ToolFailed, Output: []byte("rows 0")})
	p.advance(&r, "inv-1")
	p.observe(call, ToolResult{Status: ToolFailed, Output: []byte("rows 0")})
	correct := p.advance(&r, "inv-2")
	restarted = newProgressTracker(ProgressPolicy{Revision: "test", WindowSteps: 2}, "view")
	restarted.checkpoint = correct
	restarted.advance(&r, "inv-3")
	if got := restarted.advance(&r, "inv-4"); got.Action == "investigate" {
		t.Fatalf("replayed recurrence leaked into a new window: %+v", got)
	}
}

func TestFailureTrackingKeepsAlternatingSignaturesAndClearsOnSuccess(t *testing.T) {
	p := newProgressTracker(ProgressPolicy{Revision: "test", WindowSteps: 2}, "view")
	r := LoopResult{}
	a := ToolCall{Tool: "process.run", Executable: "node", Args: []string{"a.mjs"}}
	b := ToolCall{Tool: "process.run", Executable: "node", Args: []string{"b.mjs"}}
	p.observe(a, ToolResult{Status: ToolFailed, Output: []byte("rows 0")})
	p.advance(&r, "inv-1")
	p.advance(&r, "inv-2")
	p.observe(a, ToolResult{Status: ToolFailed, Output: []byte("rows 0")})
	p.observe(b, ToolResult{Status: ToolFailed, Output: []byte("different failure")})
	p.advance(&r, "inv-3")
	if got := p.advance(&r, "inv-4"); got.Action != "correct" || !strings.Contains(got.FailureTarget, "a.mjs") {
		t.Fatalf("later failure hid the recurrence: %+v", got)
	}
	p.observe(a, ToolResult{Status: ToolSucceeded, Output: []byte(strings.Repeat("ok", MaxToolOutputBytes)), Truncated: true})
	p.advance(&r, "inv-5")
	p.observe(a, ToolResult{Status: ToolFailed, Output: []byte("rows 0")})
	if got := p.advance(&r, "inv-6"); got.Action == "investigate" {
		t.Fatalf("successful truncated result left failure active: %+v", got)
	}
}

func TestCorrectedRecurrenceOutranksAnotherRepeatedFailure(t *testing.T) {
	p := newProgressTracker(ProgressPolicy{Revision: "test", WindowSteps: 2}, "view")
	r := LoopResult{}
	a := ToolCall{Tool: "process.run", Executable: "node", Args: []string{"a.mjs"}}
	b := ToolCall{Tool: "process.run", Executable: "node", Args: []string{"b.mjs"}}
	p.observe(a, ToolResult{Status: ToolFailed, Output: []byte("failure a")})
	p.advance(&r, "inv-1")
	p.observe(a, ToolResult{Status: ToolFailed, Output: []byte("failure a")})
	if got := p.advance(&r, "inv-2"); got.Action != "correct" {
		t.Fatalf("missing correction for A: %+v", got)
	}
	p.observe(b, ToolResult{Status: ToolFailed, Output: []byte("failure b")})
	p.advance(&r, "inv-3")
	p.observe(b, ToolResult{Status: ToolFailed, Output: []byte("failure b")})
	p.observe(a, ToolResult{Status: ToolFailed, Output: []byte("failure a")})
	if got := p.advance(&r, "inv-4"); got.Action != "investigate" || !strings.Contains(got.FailureTarget, "a.mjs") {
		t.Fatalf("uncorrected B masked corrected A: %+v", got)
	}
}

func TestTruncatedFailuresDoNotFormStableSignature(t *testing.T) {
	p := newProgressTracker(ProgressPolicy{Revision: "test", WindowSteps: 1}, "view")
	r := LoopResult{}
	call := ToolCall{Tool: "process.run", Executable: "node", Args: []string{"large.mjs"}}
	for _, output := range []string{"same prefix ... tail a", "same prefix ... tail b"} {
		p.observe(call, ToolResult{Status: ToolFailed, Output: []byte(output), Truncated: true})
		if got := p.advance(&r, "inv"); got.Action != "renew" || got.FailureStateCount != 0 {
			t.Fatalf("truncated failure became a stable signature: %+v", got)
		}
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

func TestProgressToolTargetIsBoundedAndExact(t *testing.T) {
	processA, label := progressToolTarget(ToolCall{Tool: "process.run", Executable: "node", Args: []string{strings.Repeat("x", 32*1024)}})
	processB, _ := progressToolTarget(ToolCall{Tool: "process.run", Executable: "node", Args: []string{strings.Repeat("x", 32*1024-1) + "y"}})
	readA, _ := progressToolTarget(ToolCall{Tool: "source.read", Source: "call-a", Offset: 0, Limit: 10})
	readB, _ := progressToolTarget(ToolCall{Tool: "source.read", Source: "call-b", Offset: 0, Limit: 10})
	patchA, _ := progressToolTarget(ToolCall{Tool: "workspace.patch", Files: []PatchFile{{Path: "a.go", Operation: "update"}}})
	patchB, _ := progressToolTarget(ToolCall{Tool: "workspace.patch", Files: []PatchFile{{Path: "b.go", Operation: "update"}}})
	if len(label) > 200 || processA == processB || readA == readB || patchA == patchB {
		t.Fatalf("label=%d process=%t read=%t patch=%t", len(label), processA == processB, readA == readB, patchA == patchB)
	}
}
