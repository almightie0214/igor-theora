package store

import "testing"

func TestMergedReviewRun(t *testing.T) {
	for _, tc := range []struct {
		name      string
		runs      []Run
		want      int64
		wantError bool
	}{
		{"independent review", []Run{{Stage: "review"}, {Stage: "merge", Result: `{"new":"landed"}`}}, 1, false},
		{"prepare boundary", []Run{{Stage: "review"}, {Stage: "prepare"}, {Stage: "merge", Result: `{"new":"landed"}`}}, 0, false},
		{"attempt boundary", []Run{{Stage: "review"}, {Stage: "gate", Attempt: 2}, {Stage: "merge", Result: `{"new":"landed"}`}}, 0, false},
		{"child is not independent", []Run{{Stage: "review", ParentRun: 1}, {Stage: "merge", Result: `{"new":"landed"}`}}, 0, false},
		{"no matching merge", []Run{{Stage: "review"}, {Stage: "merge", Result: `{"new":"other"}`}}, 0, false},
		{"invalid merge JSON", []Run{{Stage: "merge", Result: `{"new":`}}, 0, true},
		{"invalid merge commit type", []Run{{Stage: "merge", Result: `{"new":{}}`}}, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for i := range tc.runs {
				tc.runs[i].ID = int64(i + 1)
				tc.runs[i].Status = "succeeded"
				if tc.runs[i].Attempt == 0 {
					tc.runs[i].Attempt = 1
				}
			}
			got, err := MergedReviewRun(tc.runs, "landed")
			if (err != nil) != tc.wantError || got != tc.want {
				t.Fatalf("review = %d, %v; want %d, error=%v", got, err, tc.want, tc.wantError)
			}
		})
	}
}
