package graph

import (
	"errors"
	"strings"
	"testing"
)

func TestGoalSpecDesignLimit(t *testing.T) {
	const limit = 256 * 1024
	cases := []struct {
		name, rule string
		design     any
		omit       bool
		want       string
	}{
		{name: "exact", design: strings.Repeat("a", limit)},
		{name: "newline", design: "a\n" + strings.Repeat("b", limit-2)},
		{name: "two-byte exact", design: strings.Repeat("ä", limit/2)},
		{name: "over", design: strings.Repeat("a", limit+1), rule: "design"},
		{name: "two-byte over", design: strings.Repeat("ä", limit/2+1), rule: "design"},
		{name: "empty", design: ""},
		{name: "omitted", omit: true},
		{name: "number", design: 1, rule: "json_type"},
		{name: "null", design: nil, rule: "json_type"},
		{name: "array", design: []string{"x"}, rule: "json_type"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := specJSON(t, func(g, _ map[string]any) {
				if tc.omit {
					return
				}
				g["design"] = tc.design
			})
			goal, tasks, edges, err := ParseGoalSpec(data)
			if tc.rule == "" {
				want := ""
				if text, ok := tc.design.(string); ok {
					want = text
				}
				if err != nil || goal.Design != want || goal.DesignSet == tc.omit || len(tasks) != 1 {
					t.Fatalf("valid design: set=%v tasks=%d goal=%+v err=%v", goal.DesignSet, len(tasks), goal, err)
				}
				return
			}
			var se *SpecError
			if !errors.As(err, &se) || se.Rule != tc.rule || se.Path != "$.design" || goal != (Goal{}) || tasks != nil || edges != nil {
				t.Fatalf("got %+v %v; want %s at $.design", se, err, tc.rule)
			}
		})
	}
	_, _, _, err := ParseGoalSpec(specJSON(t, func(g, _ map[string]any) { g["issue"] = 1 }))
	var se *SpecError
	if !errors.As(err, &se) || se.Rule != "unknown_key" || se.Path != "$.issue" {
		t.Fatalf("issue is not a JSON field: %v", err)
	}
}
