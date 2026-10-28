package graph

import (
	"encoding/json"
	"errors"
	"testing"
)

func checkTaskSwitchOnMerge(t *testing.T) {
	for _, tc := range []struct {
		name, raw     string
		want, invalid bool
	}{
		{"omitted", "", false, false},
		{"true", `true`, true, false},
		{"false", `false`, false, false},
		{"null", `null`, false, true},
		{"string", `"true"`, false, true},
		{"number", `1`, false, true},
		{"object", `{}`, false, true},
		{"array", `[]`, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, kind := range []string{"spec", "add", "update"} {
				t.Run(kind, func(t *testing.T) {
					value, err := parseTaskSwitchInput(kind, tc.raw)
					if tc.invalid {
						at := "$." + kind + "[0].switch_on_merge"
						if kind == "spec" {
							at = "$.tasks[0].switch_on_merge"
						}
						var invalid *SpecError
						if !errors.As(err, &invalid) || invalid.Rule != "json_type" || invalid.Path != at {
							t.Fatalf("error = %v, want json_type at %s", err, at)
						}
					} else if err != nil || value != tc.want {
						t.Fatalf("switch_on_merge = %v, %v; want %v", value, err, tc.want)
					}
				})
			}
		})
	}
}

func parseTaskSwitchInput(kind, raw string) (bool, error) {
	entry := `{"id":"a","title":"Task","spec":"Task","touches":["core/"]`
	if raw != "" {
		entry += `,"switch_on_merge":` + raw
	}
	entry += `}`
	if kind == "spec" {
		_, tasks, _, err := ParseGoalSpec([]byte(`{"id":"g","title":"Goal","spec":"Goal","tasks":[` + entry + `]}`))
		if err != nil {
			return false, err
		}
		return tasks[0].SwitchOnMerge, nil
	}
	patch, err := ParseGoalPatch([]byte(`{"id":"g","` + kind + `":[` + entry + `]}`))
	if err != nil {
		return false, err
	}
	entries := patch.Add
	if kind == "update" {
		entries = patch.Update
	}
	var value bool
	if raw != "" {
		err = json.Unmarshal(entries[0]["switch_on_merge"], &value)
	}
	return value, err
}
