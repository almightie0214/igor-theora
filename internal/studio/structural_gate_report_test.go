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

func TestStructuralGateRejectsAmbiguousReport(t *testing.T) {
	report := `{"policy_digest":"1111111111111111111111111111111111111111111111111111111111111111","root":".","summary":{"complete":true,"blocking_findings":0,"soft_warnings":0},"findings":[],"errors":[]}`
	for _, tc := range []struct{ name, old, replacement string }{
		{"invalid digest", `"policy_digest":"1111111111111111111111111111111111111111111111111111111111111111"`, `"policy_digest":"not-a-digest"`},
		{"duplicate", `"complete":true`, `"complete":false,"complete":true`},
		{"case alias", `"complete":true`, `"Complete":false,"complete":true`},
		{"unicode alias", `"blocking_findings":0`, `"blocking_finding\u017f":1,"blocking_findings":0`},
		{"erased findings", `"findings":[]`, `"findings":[{"severity":"hard"}],"findings":[]`},
		{"invalid utf8", `"1111111111111111111111111111111111111111111111111111111111111111"`, string([]byte{'"', 0xff, '"'})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := strings.Replace(report, tc.old, tc.replacement, 1)
			a := StructuralGateArtifact{Outcome: StructuralGateOperationalFailure, Check: processReceipt{Stdout: []byte(raw)}}
			if err := classifyStructuralGate(&a); err == nil || a.Outcome != StructuralGateOperationalFailure {
				t.Fatal("ambiguous checker report accepted", a.Outcome, err)
			}
		})
	}
}

func TestStructuralGateReportContradictions(t *testing.T) {
	report := `{"policy_digest":"1111111111111111111111111111111111111111111111111111111111111111","root":".","summary":{"complete":true,"blocking_findings":0,"soft_warnings":1},"findings":[{"severity":"soft"}],"errors":[]}`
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
