package agent

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidateReviewRequiresPrior(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		count int
		prior []PriorFinding
		valid bool
	}{
		{"none", 0, []PriorFinding{}, true},
		{"missing array", 0, nil, false},
		{"missing", 2, nil, false},
		{"partial", 2, []PriorFinding{{1, true, "checked"}}, false},
		{"duplicate", 2, []PriorFinding{{1, true, "checked"}, {1, true, "checked"}}, false},
		{"out of range", 2, []PriorFinding{{1, true, "checked"}, {3, true, "checked"}}, false},
		{"zero", 1, []PriorFinding{{0, true, "checked"}}, false},
		{"negative", 1, []PriorFinding{{-1, true, "checked"}}, false},
		{"blank reason", 1, []PriorFinding{{1, true, " \n"}}, false},
		{"unexpected", 0, []PriorFinding{{1, true, "checked"}}, false},
		{"complete unordered", 2, []PriorFinding{{2, true, "checked"}, {1, true, "checked"}}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := Review{Verdict: "pass", Findings: []Finding{}, Summary: "checked", Prior: tt.prior}
			if err := validateReview(r, tt.count); (err == nil) != tt.valid {
				t.Fatalf("valid=%v error=%v", tt.valid, err)
			}
		})
	}
}

func TestValidateReviewReraisesUnresolved(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		resolved bool
		numbers  []int
		valid    bool
	}{
		{"once", false, []int{1}, true},
		{"absent", false, []int{}, false},
		{"zero unrelated", false, []int{0}, false},
		{"twice", false, []int{1, 1}, false},
		{"resolved", true, []int{0}, true},
		{"resolved raised", true, []int{1}, false},
		{"outside", false, []int{2}, false},
		{"negative", false, []int{-1}, false},
		{"new and raised", false, []int{0, 1}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := Review{Verdict: "changes_requested", Summary: "checked", Findings: []Finding{}, Prior: []PriorFinding{{1, tt.resolved, "checked"}}}
			for _, n := range tt.numbers {
				r.Findings = append(r.Findings, Finding{Severity: "blocking", File: "x.go", Summary: "issue", Reason: "evidence", Reraises: n})
			}
			if err := validateReview(r, 1); (err == nil) != tt.valid {
				t.Fatalf("valid=%v error=%v", tt.valid, err)
			}
		})
	}
	r := Review{Verdict: "changes_requested", Summary: "checked", Prior: []PriorFinding{{2, false, "still open"}, {1, true, "fixed"}}, Findings: []Finding{{Severity: "blocking", File: "x.go", Summary: "issue", Reason: "evidence", Reraises: 2}}}
	if err := validateReview(r, 2); err != nil {
		t.Fatal(err)
	}
	r.Findings[0].Reraises = 1
	if err := validateReview(r, 2); err == nil {
		t.Fatal("accepted reraising the resolved number instead of the unresolved one")
	}
}

func TestReviewPriorBooleanRequired(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{`{"finding":1,"reason":"evidence"}`, `{"finding":1,"resolved":null,"reason":"evidence"}`, `{"finding":1,"resolved":"false","reason":"evidence"}`} {
		var p PriorFinding
		if err := json.Unmarshal([]byte(raw), &p); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	var p PriorFinding
	if err := json.Unmarshal([]byte(`{"finding":1,"resolved":false,"reason":"evidence"}`), &p); err != nil || p.Resolved {
		t.Fatalf("false: %+v %v", p, err)
	}
}

func TestReviewPriorSchemaAndJSON(t *testing.T) {
	t.Parallel()
	text := string(reviewSchema().Parameters)
	for _, want := range []string{`"prior"`, `"resolved"`, `"reraises"`} {
		if !strings.Contains(text, want) {
			t.Errorf("schema missing %s", want)
		}
	}
	data, err := json.Marshal(Finding{File: "x.go"})
	if err != nil || strings.Contains(string(data), "reraises") {
		t.Fatalf("zero reraises: %s %v", data, err)
	}
}
