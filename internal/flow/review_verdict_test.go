package flow

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestReviewRejectsChangedBindingAndFindings(t *testing.T) {
	cases := []struct {
		name   string
		change func(*ReviewVerdict)
	}{
		{"candidate", func(v *ReviewVerdict) { v.Binding.Candidate.Digest[0]++ }},
		{"candidate path", func(v *ReviewVerdict) { v.Binding.Candidate.Object = "other" }},
		{"head", func(v *ReviewVerdict) { v.Binding.Head = strings.Repeat("d", 40) }},
		{"commit", func(v *ReviewVerdict) { v.Binding.Commit = strings.Repeat("d", 40) }},
		{"tree", func(v *ReviewVerdict) { v.Binding.Tree = strings.Repeat("d", 40) }},
		{"gate", func(v *ReviewVerdict) { v.Binding.Gate.Digest[0]++ }},
		{"missing findings", func(v *ReviewVerdict) { v.Findings = nil }},
		{"empty findings", func(v *ReviewVerdict) { v.Findings = []ReviewFinding{} }},
		{"duplicate finding", func(v *ReviewVerdict) { v.Findings = append(v.Findings, v.Findings[0]) }},
		{"severity", func(v *ReviewVerdict) { v.Findings[0].Severity = "unknown" }},
		{"path", func(v *ReviewVerdict) { v.Findings[0].Path = "../secret" }},
		{"line", func(v *ReviewVerdict) { v.Findings[0].StartLine = 0 }},
		{"detail", func(v *ReviewVerdict) { v.Findings[0].Detail = " " }},
		{"outcome", func(v *ReviewVerdict) { v.Verdict = DevelopmentReviewPassed }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, c := startDevelopmentSettlement(t, developmentSettlementBundle())
			var v ReviewVerdict
			if err := json.Unmarshal(c.Outputs[0].Payload, &v); err != nil {
				t.Fatal(err)
			}
			tc.change(&v)
			c.Outputs[0].Payload, _ = json.Marshal(v)
			assertReviewRejected(t, r, c)
		})
	}
}

func assertReviewRejected(t *testing.T, r Root, c SettleCommand) {
	t.Helper()
	c.Outputs[0].Digest = sha256.Sum256(c.Outputs[0].Payload)
	a := developmentApplication(t, r, c)
	before := developmentCounts(t, r)
	if _, err := r.SettleDevelopment(context.Background(), c, a); !errors.Is(err, ErrInvalidResult) {
		t.Fatalf("accepted invalid review: %v", err)
	}
	assertDevelopmentObservationDelta(t, r, c, before)
}

func TestReviewPassCannotHideFindings(t *testing.T) {
	r, c := startDevelopmentSettlement(t, developmentSettlementBundle())
	var verdict ReviewVerdict
	if err := json.Unmarshal(c.Outputs[0].Payload, &verdict); err != nil {
		t.Fatal(err)
	}
	c.Outcome = "pass"
	verdict.Verdict = DevelopmentReviewPassed
	c.Outputs[0].Payload, _ = json.Marshal(verdict)
	assertReviewRejected(t, r, c)
}

func TestReviewGateViolationCannotPass(t *testing.T) {
	for _, gate := range []string{"hard_violation", "operational_failure", "unknown"} {
		t.Run(gate, func(t *testing.T) {
			r, c := startReviewSettlement(t, developmentSettlementBundle(), gate)
			c.Outcome = "pass"
			setReviewFixtureVerdict(&c)
			bindPassingReviewFixture(t, r, &c)
			assertReviewRejected(t, r, c)
		})
	}
	r, c := startReviewSettlement(t, developmentSettlementBundle(), "hard_violation")
	if _, err := r.SettleDevelopment(context.Background(), c, developmentApplication(t, r, c)); err != nil {
		t.Fatal(err)
	}
}

func TestReviewUnicodeAliasCannotHideFindingsAtomically(t *testing.T) {
	r, c := startDevelopmentSettlement(t, developmentSettlementBundle())
	var verdict ReviewVerdict
	if err := json.Unmarshal(c.Outputs[0].Payload, &verdict); err != nil {
		t.Fatal(err)
	}
	c.Outcome = "pass"
	verdict.Verdict = DevelopmentReviewPassed
	raw, err := json.Marshal(verdict)
	if err != nil {
		t.Fatal(err)
	}
	// The decoder folds long s to ASCII S, allowing this trailing alias to
	// erase the nonempty Findings unless duplicate detection uses that fold.
	c.Outputs[0].Payload = append(raw[:len(raw)-1], []byte(`,"Finding\u017f":[]}`)...)
	var decoded ReviewVerdict
	if err := json.Unmarshal(c.Outputs[0].Payload, &decoded); err != nil || len(decoded.Findings) != 0 {
		t.Fatalf("fixture does not exercise decoder alias: %+v %v", decoded, err)
	}
	assertReviewRejected(t, r, c)
	var state string
	var unsealed bool
	if err := r.store.db.QueryRow("SELECT state,result_id IS NULL FROM flow_execution_records WHERE id=?", c.RunID).Scan(&state, &unsealed); err != nil || state != "observed" || !unsealed {
		t.Fatalf("rejected result changed Run: %s unsealed=%t %v", state, unsealed, err)
	}
}

func TestReviewJSONRejectsAmbiguity(t *testing.T) {
	changes := []func(string) string{
		func(raw string) string { return raw + `{}` },
		func(raw string) string { return strings.Replace(raw, `"Verdict":`, `"verdict":"pass","Verdict":`, 1) },
		func(raw string) string { return strings.Replace(raw, `"Verdict":`, `"Extra":1,"Verdict":`, 1) },
		func(raw string) string { return strings.Replace(raw, `"Detail":`, `"Detail":"bad","Detail":`, 1) },
		func(string) string { return "null" },
		func(raw string) string { return raw[:len(raw)-1] },
		func(string) string { return string([]byte{0xff}) },
	}
	for _, change := range changes {
		r, c := startDevelopmentSettlement(t, developmentSettlementBundle())
		c.Outputs[0].Payload = []byte(change(string(c.Outputs[0].Payload)))
		assertReviewRejected(t, r, c)
	}
}

func TestReviewSealedVerdictSurvivesReopen(t *testing.T) {
	r, c := startDevelopmentSettlement(t, developmentSettlementBundle())
	c.Outcome = "pass"
	setReviewFixtureVerdict(&c)
	bindPassingReviewFixture(t, r, &c)
	app := developmentApplication(t, r, c)
	first, err := r.SettleDevelopment(context.Background(), c, app)
	if err != nil {
		t.Fatal(err)
	}
	r = reopenDevelopmentDatabase(t, r)
	c.CommandID = "replay-review"
	replay, err := r.SettleDevelopment(context.Background(), c, app)
	if err != nil || !reflect.DeepEqual(first, replay) {
		t.Fatalf("replay: %+v %v", replay, err)
	}
	c.Outcome = "changes_requested"
	setReviewFixtureVerdict(&c)
	bindPassingReviewFixture(t, r, &c)
	if _, err := r.SettleDevelopment(context.Background(), c, app); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("sealed verdict overwritten: %v", err)
	}
	var state string
	if err := r.store.db.QueryRow("SELECT state FROM flow_tasks WHERE id='task-id'").Scan(&state); err != nil || state == "succeeded" || state == "failed" {
		t.Fatalf("task completed: %s %v", state, err)
	}
	var stored SettleCommand
	var data []byte
	if err := r.store.db.QueryRow("SELECT result FROM flow_execution_records WHERE id=?", c.RunID).Scan(&data); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &stored); err != nil || stored.Outcome != "pass" {
		t.Fatalf("changed sealed result: %+v %v", stored, err)
	}
}

func TestReviewRejectsMalformedVerdictAtomically(t *testing.T) {
	r, c := startDevelopmentSettlement(t, developmentSettlementBundle())
	c.Outputs[0].Payload = []byte(`{"verdict":"maybe"}`)
	c.Outputs[0].Digest = sha256.Sum256(c.Outputs[0].Payload)
	a := developmentApplication(t, r, c)
	before := developmentCounts(t, r)
	if _, err := r.SettleDevelopment(context.Background(), c, a); !errors.Is(err, ErrInvalidResult) {
		t.Fatalf("malformed verdict accepted: %v", err)
	}
	assertDevelopmentObservationDelta(t, r, c, before)
}
