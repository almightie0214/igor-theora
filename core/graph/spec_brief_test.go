package graph

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestParseGoalSpecBrief(t *testing.T) {
	for _, key := range []string{"why", "what", "how"} {
		for _, value := range []any{"", strings.Repeat("가", 401), "line\nbreak", "line\rbreak", nil, 1} {
			t.Run(key+" invalid", func(t *testing.T) {
				brief := map[string]any{"why": "왜", "what": "무엇", "how": "어떻게"}
				brief[key] = value
				_, _, _, err := ParseGoalSpec(specJSON(t, func(_, task map[string]any) { task["brief"] = brief }))
				var se *SpecError
				if !errors.As(err, &se) || se.Path != "$.tasks[0].brief."+key {
					t.Fatalf("error = %v", err)
				}
			})
		}
		brief := map[string]any{"why": "왜", "what": "무엇", "how": "어떻게"}
		delete(brief, key)
		_, _, _, err := ParseGoalSpec(specJSON(t, func(_, task map[string]any) { task["brief"] = brief }))
		if err == nil {
			t.Fatalf("missing %s accepted", key)
		}
	}
	for _, value := range []any{[]any{}, "text", 1, map[string]any{"why": "w", "what": "w", "how": "h", "extra": "no"}} {
		_, _, _, err := ParseGoalSpec(specJSON(t, func(_, task map[string]any) { task["brief"] = value }))
		if err == nil {
			t.Fatalf("accepted invalid brief: %v", value)
		}
	}
	raw := `{"id":"g","title":"G","spec":"G","tasks":[{"id":"a","title":"A","spec":"A","touches":["core/"],"brief":{"why":"a","why":"b","what":"c","how":"d"}}]}`
	if _, _, _, err := ParseGoalSpec([]byte(raw)); err == nil {
		t.Fatal("duplicate brief key accepted")
	}
}

func TestParseGoalSpecBriefValues(t *testing.T) {
	for _, value := range []string{"가", strings.Repeat("가", 400), "**굵게** `코드` [링크](https://example.invalid)"} {
		want := map[string]string{"why": value, "what": value, "how": value}
		_, tasks, _, err := ParseGoalSpec(specJSON(t, func(_, task map[string]any) { task["brief"] = want }))
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]string
		if err := json.Unmarshal([]byte(tasks[0].Brief), &got); err != nil {
			t.Fatal(err)
		}
		if !tasks[0].BriefSet || !reflect.DeepEqual(got, want) {
			t.Fatalf("brief = %+v", tasks[0])
		}
	}
	for _, set := range []bool{false, true} {
		_, tasks, _, err := ParseGoalSpec(specJSON(t, func(_, task map[string]any) {
			if set {
				task["brief"] = nil
			}
		}))
		if err != nil || tasks[0].BriefSet != set || tasks[0].Brief != "" {
			t.Fatalf("absent/null: %+v, %v", tasks, err)
		}
	}
}
