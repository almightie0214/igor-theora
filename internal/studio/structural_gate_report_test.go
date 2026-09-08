package studio

import (
	"strings"
	"testing"
)

func TestStructuralGateRejectsIncompleteProcessEvidence(t *testing.T) {
	complete := processReceipt{Activated: true, Exited: true, DescendantsCleared: true, DrainComplete: true}
	for _, mutate := range []func(*processReceipt){
		func(r *processReceipt) { r.Truncated = true },
		func(r *processReceipt) { r.DescendantsCleared = false },
		func(r *processReceipt) { r.DrainComplete = false },
		func(r *processReceipt) { r.StopReason = "timeout" },
		func(r *processReceipt) { r.WaitError = "wait failed" },
	} {
		r := complete
		mutate(&r)
		if structuralProcessComplete(r) == nil {
			t.Fatal("incomplete process accepted", r)
		}
	}
}

func TestStructuralGateReportContradictions(t *testing.T) {
	report := `{"schema_version":1,"policy_revision":"fixture","root":".","summary":{"complete":true,"blocking_findings":0,"soft_warnings":1},"findings":[{"severity":"soft"}],"errors":[]}`
	for _, tc := range []struct {
		report string
		exit   int
	}{
		{report, 2},
		{report, 1},
		{strings.Replace(report, `"severity":"soft"`, `"severity":"hard"`, 1), 0},
		{strings.Replace(report, `"complete":true`, `"complete":false`, 1), 0},
		{report + "\n{}", 0},
		{"{}", 0},
	} {
		a := StructuralGateArtifact{Outcome: StructuralGateOperationalFailure, Check: processReceipt{Stdout: []byte(tc.report), ExitCode: tc.exit}}
		if err := classifyStructuralGate(&a); err == nil || a.Outcome != StructuralGateOperationalFailure {
			t.Fatal("invalid gate report accepted", a)
		}
	}
}
