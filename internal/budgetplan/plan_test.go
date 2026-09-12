package budgetplan

import (
	"errors"
	"math"
	"testing"
)

func testRequest(used, total uint64) Request {
	r := Request{Allocation: Allocation{Position: 1, Total: total, Policy: Policy{Reference: "flow-policy", Supervisor: "crew-contract"}}, Observation: Observation{Account: "node", Run: "run", Meter: "meter", Work: "checkpoint", Used: &used}}
	r.ID = r.Identity()
	return r
}

func testAssessment(r Request) Assessment {
	return Assessment{Request: r.ID, State: "advancing", Evidence: []string{"test/receipt"}, Plan: "remaining validation", Remaining: []WorkEstimate{{Work: "validate", Basis: "remaining tests", Calls: 2, InputPerCall: 12000, OutputPerCall: 6000}}, Margin: 4000, MarginBasis: "possible validation repair", Assumptions: "two validation calls", Confidence: "medium"}
}

func TestTokenCheckBoundaryAndGrant(t *testing.T) {
	for _, used := range []uint64{99999, 100000, 112000} {
		r := testRequest(used, 100000)
		needed, err := r.NeedsAssessment()
		if err != nil || needed != (used > 100000) {
			t.Fatal(used, needed, err)
		}
		if !needed {
			continue
		}
		grant, err := Decide(r, testAssessment(r))
		if err != nil || grant.Added != 52000 || grant.Allocation.Total != 152000 {
			t.Fatal(grant, err)
		}
	}
}

func TestTokenDecisionsAndUncertainty(t *testing.T) {
	r := testRequest(112000, 100000)
	for _, state := range []string{"complete", "recovery_required"} {
		a := Assessment{Request: r.ID, State: state, Evidence: []string{"evidence"}, Recovery: "context damaged"}
		g, err := Decide(r, a)
		if err != nil || g.Added != 0 || g.Allocation.Total != 100000 {
			t.Fatal(g, err)
		}
	}
	a := testAssessment(r)
	a.State = "repeated_error"
	if _, err := Decide(r, a); err == nil {
		t.Fatal("uncorrected repeated error")
	}
	a.Correction = "Trace the failing write receipt instead of retrying the HTTP request"
	if _, err := Decide(r, a); err != nil {
		t.Fatal(err)
	}
	r.Observation.Used = nil
	if _, err := r.NeedsAssessment(); !errors.Is(err, ErrUnknown) {
		t.Fatal(err)
	}
}

func TestTokenEstimateCalibrationAndCompletedExclusion(t *testing.T) {
	r := testRequest(112000, 100000)
	a := testAssessment(r)
	a.Remaining[0].Samples = []string{"observed"}
	// Recorded provider sample semantics: input includes cache, output includes reasoning.
	r.Observation.Samples = []Sample{{Invocation: "observed", Input: 18000, Output: 8000}}
	g, err := Decide(r, a)
	if err != nil || g.Remaining != 52000 {
		t.Fatal(g, err)
	}
	a.Completed = []string{"validate"}
	if _, err := Decide(r, a); err == nil {
		t.Fatal("completed work counted twice")
	}
	a.Completed = nil
	a.Remaining[0].Samples = []string{"invented"}
	if _, err := Decide(r, a); err == nil {
		t.Fatal("fabricated actual usage")
	}
}

func TestTokenCeilingOverflowAndEventIdentity(t *testing.T) {
	r := testRequest(112000, 100000)
	old := r.ID
	r.Allocation.Position++
	if r.Identity() == old {
		t.Fatal("new overrun at same checkpoint collapsed")
	}
	r.ID = r.Identity()
	ceiling := uint64(140000)
	r.Allocation.Policy.Maximum = &ceiling
	if _, err := Decide(r, testAssessment(r)); !errors.Is(err, ErrCeiling) {
		t.Fatal(err)
	}
	r.Allocation.Policy.Maximum = nil
	a := testAssessment(r)
	a.Margin = math.MaxUint64
	if _, err := Decide(r, a); err == nil {
		t.Fatal("overflow accepted")
	}
}
