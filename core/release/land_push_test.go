package release

import (
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestValidatedLandingRequiresExactGoalHead(t *testing.T) {
	t.Parallel()
	pass := "pass"
	r := Run{Task: graph.Task{GoalID: "g"}, Candidate: "head", Result: &Result{PR: 7}}
	valid := Result{Goal: "g", PR: 7, Head: "head", Gate: "pass", Verdict: &pass}
	if !validatedFor(&valid, &r, r.Candidate) || validatedFor(nil, &r, r.Candidate) {
		t.Fatal("validated head identity")
	}
	for _, change := range []func(*Result){
		func(v *Result) { v.Head = "other" },
		func(v *Result) { v.Goal = "other" },
		func(v *Result) { v.PR = 8 },
		func(v *Result) { v.Gate = "fail" },
		func(v *Result) { v.Verdict = nil },
		func(v *Result) { v.Needs = "fix" },
		func(v *Result) { verdict := "changes_requested"; v.Verdict = &verdict },
		func(v *Result) { v.Findings = []agent.Finding{{Severity: "blocking"}} },
	} {
		value := valid
		change(&value)
		if validatedFor(&value, &r, r.Candidate) {
			t.Fatal("accepted unrelated or unvalidated landing", value)
		}
	}
}
