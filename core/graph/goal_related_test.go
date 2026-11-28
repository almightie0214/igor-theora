package graph

import (
	"errors"
	"reflect"
	"testing"
)

func checkGoalRelatedGoals(t *testing.T) {
	for _, tc := range []struct {
		raw, rule, at string
		want          []string
	}{
		{"", "", "", nil},
		{`[]`, "", "", []string{}},
		{`["G-2", "G-42"]`, "", "", []string{"G-2", "G-42"}},
		{`null`, "json_type", "", nil},
		{`"G-2"`, "json_type", "", nil},
		{`[1]`, "json_type", "", nil},
		{`[null]`, "related_goals", "[0]", nil},
		{`["other"]`, "related_goals", "[0]", nil},
		{`["G-0"]`, "related_goals", "[0]", nil},
		{`["G-01"]`, "related_goals", "[0]", nil},
		{`["G-2/T-1"]`, "related_goals", "[0]", nil},
		{`["G-1"]`, "related_goals", "[0]", nil},
		{`["G-2", "G-2"]`, "related_goals", "[1]", nil},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			field := ""
			if tc.raw != "" {
				field = `,"related_goals":` + tc.raw
			}
			base := specJSON(t, func(_, _ map[string]any) {})
			goal, tasks, edges, err := ParseGoalSpec([]byte(string(base[:len(base)-1]) + field + `}`))
			patch, patchErr := ParseGoalPatch([]byte(`{"id":"G-1","goal":{"title":"G"` + field + `}}`))
			if tc.rule != "" {
				assertRelatedSpecError(t, err, tc.rule, "$.related_goals"+tc.at)
				assertRelatedSpecError(t, patchErr, tc.rule, "$.goal.related_goals"+tc.at)
				return
			}
			_, original, originalEdges, _ := ParseGoalSpec(base)
			if err != nil || patchErr != nil || !reflect.DeepEqual(goal.RelatedGoals, tc.want) || !reflect.DeepEqual(tasks, original) || !reflect.DeepEqual(edges, originalEdges) {
				t.Fatalf("goal=%+v tasks=%+v edges=%+v errors=%v/%v", goal, tasks, edges, err, patchErr)
			}
			if got, set := patch.Goal["related_goals"]; set != (tc.raw != "") || set && string(got) != tc.raw {
				t.Fatalf("patch loses field presence/value: %+v", patch)
			}
		})
	}
}

func assertRelatedSpecError(t *testing.T, err error, rule, path string) {
	var invalid *SpecError
	if !errors.As(err, &invalid) || invalid.Rule != rule || invalid.Path != path {
		t.Fatalf("error = %v; want %s at %s", err, rule, path)
	}
}
