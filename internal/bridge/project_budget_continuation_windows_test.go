//go:build theora_fixture && windows

package bridge

import (
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestProjectTokenReviewCorrectionPreservesAccount(t *testing.T) {
	f := productPipelineFixture(t)
	f.findings.Store(1)
	bundle := registerBudgetTask(t, f)
	waitProductCompletion(t, f, bundle, 2)
	authors, reviewers := projectTokenManifests(t, f, bundle)
	if len(authors) != 2 || len(reviewers) != 2 {
		t.Fatal("missing automatic correction and independent review", len(authors), len(reviewers))
	}
	if authors[0].Admission.Lane != authors[1].Admission.Lane || authors[0].Admission.CrewDigest != authors[1].Admission.CrewDigest {
		t.Fatal("ordinary review correction changed its employee/session")
	}
	first := projectRunBudget(t, f, authors[0])
	second := projectRunBudget(t, f, authors[1])
	if first.Identity != second.Identity || first.TokenAssessment != "" || second.TokenAssessment != "" {
		t.Fatal("correction lost account or inherited a terminal assessment")
	}
	if len(first.InvocationMeters) == len(second.InvocationMeters) {
		t.Fatal("correction discarded cumulative consumption")
	}
	var allocations int
	if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM flow_token_allocations WHERE account=?`, first.Identity).Scan(&allocations); err != nil || allocations != 1 {
		t.Fatal("correction refilled the existing allowance", allocations, err)
	}
}

func projectRunBudget(t *testing.T, f *sessionFixture, m studio.RunManifest) studio.BudgetSummary {
	t.Helper()
	var raw []byte
	if err := f.server.runtime.database.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, m.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var result studio.LoopResult
	if json.Unmarshal(raw, &result) != nil || result.Budget == nil {
		t.Fatal("missing settled accounting")
	}
	return *result.Budget
}
