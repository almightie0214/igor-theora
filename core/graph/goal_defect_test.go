package graph

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestGoalDefectOf(t *testing.T) {
	for _, tc := range []struct {
		name, fields, want, rule, field string
	}{
		{"omitted", ``, "", "", ""},
		{"empty", `"defect_of":"",`, "", "", ""},
		{"pointer", `"defect_of":"landed/first",`, "landed/first", "", ""},
		{"maximum ids", `"defect_of":"` + strings.Repeat("g", 40) + `/` + strings.Repeat("t", 40) + `",`, strings.Repeat("g", 40) + "/" + strings.Repeat("t", 40), "", ""},
		{"local task", `"defect_of":"first",`, "", "defect_of", "defect_of"},
		{"extra slash", `"defect_of":"landed/first/extra",`, "", "defect_of", "defect_of"},
		{"empty goal", `"defect_of":"/first",`, "", "defect_of", "defect_of"},
		{"empty task", `"defect_of":"landed/",`, "", "defect_of", "defect_of"},
		{"invalid goal", `"defect_of":"Landed/first",`, "", "defect_of", "defect_of"},
		{"invalid task", `"defect_of":"landed/first_task",`, "", "defect_of", "defect_of"},
		{"long id", `"defect_of":"` + strings.Repeat("g", 41) + `/first",`, "", "defect_of", "defect_of"},
		{"null", `"defect_of":null,`, "", "json_type", "defect_of"},
		{"number", `"defect_of":1,`, "", "json_type", "defect_of"},
		{"unknown key", `"defect_ov":"landed/first",`, "", "unknown_key", "defect_ov"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, patch := range []bool{false, true} {
				var got, at string
				var err error
				if patch {
					var parsed GoalPatch
					parsed, err = ParseGoalPatch([]byte(`{"id":"fix","goal":{` + tc.fields + `"title":"Fix"}}`))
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
					goal, _, _, err = ParseGoalSpec([]byte(`{` + tc.fields + `"id":"fix","title":"Fix","spec":"Fix"}`))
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
