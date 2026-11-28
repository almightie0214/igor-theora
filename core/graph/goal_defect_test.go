package graph

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestGoalDefectOf(t *testing.T) {
	for _, tc := range []struct {
		name, fields, want, rule, field string
	}{
		{"omitted", ``, "", "", ""},
		{"empty", `"defect_of":"",`, "", "", ""},
		{"pointer", `"defect_of":"G-1/T-2",`, "G-1/T-2", "", ""},
		{"large numbers", `"defect_of":"G-123456/T-987654",`, "G-123456/T-987654", "", ""},
		{"slug rejected", `"defect_of":"landed/first",`, "", "defect_of", "defect_of"},
		{"local task", `"defect_of":"T-1",`, "", "defect_of", "defect_of"},
		{"extra slash", `"defect_of":"G-1/T-2/extra",`, "", "defect_of", "defect_of"},
		{"empty goal", `"defect_of":"/T-1",`, "", "defect_of", "defect_of"},
		{"empty task", `"defect_of":"G-1/",`, "", "defect_of", "defect_of"},
		{"zero goal", `"defect_of":"G-0/T-1",`, "", "defect_of", "defect_of"},
		{"leading zero task", `"defect_of":"G-1/T-01",`, "", "defect_of", "defect_of"},
		{"lowercase", `"defect_of":"g-1/t-2",`, "", "defect_of", "defect_of"},
		{"null", `"defect_of":null,`, "", "json_type", "defect_of"},
		{"number", `"defect_of":1,`, "", "json_type", "defect_of"},
		{"unknown key", `"defect_ov":"G-1/T-2",`, "", "unknown_key", "defect_ov"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, patch := range []bool{false, true} {
				var got, at string
				var err error
				if patch {
					var parsed GoalPatch
					parsed, err = ParseGoalPatch([]byte(`{"id":"G-2","goal":{` + tc.fields + `"title":"Fix"}}`))
					at = "$.goal."
					if err == nil {
						raw, exists := parsed.Goal["defect_of"]
						if exists != (tc.fields != "") {
							t.Fatalf("patch field presence=%t: %s", exists, tc.fields)
						}
						if exists {
							err = json.Unmarshal(raw, &got)
						}
					}
				} else {
					var goal Goal
					goal, _, _, err = ParseGoalSpec([]byte(`{` + tc.fields + `"id":"G-2","title":"Fix","spec":"Fix"}`))
					got, at = goal.DefectOf, "$."
				}
				if tc.rule == "" {
					if err != nil || got != tc.want {
						t.Fatalf("patch=%t: got %q, err=%v; want %q", patch, got, err, tc.want)
					}
					continue
				}
				var invalid *SpecError
				if !errors.As(err, &invalid) || invalid.Rule != tc.rule || invalid.Path != at+tc.field {
					t.Fatalf("patch=%t: err=%v; want %s at %s", patch, err, tc.rule, at+tc.field)
				}
			}
		})
	}
}
