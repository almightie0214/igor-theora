package engine

import (
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseReviewLineageBoundary(t *testing.T) {
	t.Parallel()
	runs := []store.Run{
		{ID: 1, Stage: "review", Status: "failed", Failure: graph.ReviewRejected, Result: `{"verdict":"changes_requested","findings":[{"severity":"blocking","summary":"Original problem"}]}`},
		{ID: 2, Stage: "implement", Status: "succeeded", Result: `{"summary":"First submit","tests_run":[],"dispositions":[{"finding":1,"action":"rejected","reason":"Earlier response"}]}`},
		{ID: 3, Stage: "implement", Status: "interrupted", Failure: graph.Interrupted, Result: `{"summary":"Submitted before interruption","tests_run":[],"dispositions":[{"finding":1,"action":"fixed","reason":"Later response","cause":"Corrected original rule"}]}`},
		{ID: 4, Stage: "implement", Status: "interrupted", Failure: graph.Interrupted, Result: `null`},
		{ID: 5, Stage: "capture", Status: "failed", Failure: graph.ConflictUnresolved},
		{ID: 6, Stage: "implement", Status: "succeeded", Result: `{"summary":"Resolve conflict","tests_run":[]}`},
		{ID: 7, Stage: "review", Status: "succeeded", Result: `{"verdict":"pass","findings":[{"severity":"minor","summary":"Follow-up"}]}`},
		{ID: 8, Stage: "review", Status: "interrupted", Failure: graph.Interrupted, Result: `{"verdict":"pass","findings":[]}`},
	}
	for _, tc := range []struct {
		name     string
		before   int64
		wantRun  int64
		finding  string
		response string
	}{
		{name: "latest accepted review", wantRun: 7, finding: "Follow-up"},
		{name: "input to the earlier review", before: 7, wantRun: 1, finding: "Original problem", response: "Later response"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := readReviewLineage(runs, tc.before)
			if err != nil || got.runID != tc.wantRun || len(got.findings) != 1 || got.findings[0].Summary != tc.finding {
				t.Fatalf("review lineage = %+v, %v", got, err)
			}
			if tc.response == "" {
				if len(got.dispositions) != 0 {
					t.Fatalf("older response crossed the PASS: %+v", got.dispositions)
				}
			} else if len(got.dispositions) != 1 || got.dispositions[0].Finding != 1 || got.dispositions[0].Reason != tc.response {
				t.Fatalf("wrong response for original finding 1: %+v", got.dispositions)
			}
		})
	}
}
