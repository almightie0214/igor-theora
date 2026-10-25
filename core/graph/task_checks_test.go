package graph

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestTaskChecks(t *testing.T) {
	for _, tc := range []struct {
		name, raw, at string
		invalid       bool
	}{
		{"omitted", "", "", false},
		{"empty deletes", `[]`, "", false},
		{"ordered argv", `[ ["go", "test", "./core/graph", "-run", "TestTaskChecks"], ["node", "a b", "<table>"] ]`, "", false},
		{"eight", `[` + strings.TrimSuffix(strings.Repeat(`["go"],`, 8), ",") + `]`, "", false},
		{"nine", `[` + strings.TrimSuffix(strings.Repeat(`["go"],`, 9), ",") + `]`, "", true},
		{"4096 UTF-8 bytes", `[["` + strings.Repeat("가", 1365) + `a"]]`, "", false},
		{"4097 UTF-8 bytes", `[["` + strings.Repeat("가", 1365) + `ab"]]`, "", true},
		{"4096 bytes across commands", `[["` + strings.Repeat("a", 2048) + `"], ["` + strings.Repeat("b", 2047) + `", "c"]]`, "", false},
		{"4097 bytes across commands", `[["` + strings.Repeat("a", 2048) + `"], ["` + strings.Repeat("b", 2048) + `", "c"]]`, "", true},
		{"raw whitespace excluded", `[` + strings.Repeat(" ", 4096) + `]`, "", false},
		{"escaped bytes excluded", `[["` + strings.Repeat(`\u003c`, 4096) + `"]]`, "", false},
		{"null", `null`, "", true},
		{"object", `{}`, "", true},
		{"flat argv", `["go"]`, "", true},
		{"number argument", `[["go", 1]]`, "", true},
		{"empty argv", `[[]]`, "[0]", true},
		{"null argv", `[null]`, "[0]", true},
		{"empty command", `[[""]]`, "[0][0]", true},
		{"empty argument", `[["go", ""]]`, "[0][1]", true},
		{"null argument", `[["go", null]]`, "[0][1]", true},
		{"affected command", `[["{affected}"]]`, "[0][0]", true},
		{"affected embedded argument", `[["go", "prefix{affected}suffix"]]`, "[0][1]", true},
		{"affected escaped argument", `[["go", "\u007baffected\u007d"]]`, "[0][1]", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, kind := range []string{"spec", "add", "update"} {
				t.Run(kind, func(t *testing.T) {
					checks, raw, err := parseChecksInput(kind, tc.raw)
					if tc.invalid {
						var invalid *SpecError
						path := "$." + kind + "[0].checks" + tc.at
						if kind == "spec" {
							path = "$.tasks[0].checks" + tc.at
						}
						if !errors.As(err, &invalid) || invalid.Path != path {
							t.Fatalf("error = %v, want rejection at %s", err, path)
						}
						return
					}
					if err != nil {
						t.Fatal(err)
					}
					var want [][]string
					if tc.raw != "" {
						if err := json.Unmarshal([]byte(tc.raw), &want); err != nil {
							t.Fatal(err)
						}
					}
					if !reflect.DeepEqual(checks, want) || raw != tc.raw {
						t.Fatalf("checks = %q, raw = %q; want %q, %q", checks, raw, want, tc.raw)
					}
				})
			}
		})
	}
}

func parseChecksInput(kind, raw string) ([][]string, string, error) {
	entry := `{"id":"a","title":"Task","spec":"Task","touches":["core/"]`
	if raw != "" {
		entry += `,"checks":` + raw
	}
	entry += `}`
	if kind == "spec" {
		_, tasks, _, err := ParseGoalSpec([]byte(`{"id":"g","title":"Goal","spec":"Goal","tasks":[` + entry + `]}`))
		if err != nil {
			return nil, "", err
		}
		return tasks[0].Checks, tasks[0].ChecksRaw, nil
	}
	patch, err := ParseGoalPatch([]byte(`{"id":"g","` + kind + `":[` + entry + `]}`))
	if err != nil {
		return nil, "", err
	}
	entries := patch.Add
	if kind == "update" {
		entries = patch.Update
	}
	var checks [][]string
	if raw != "" {
		err = json.Unmarshal(entries[0]["checks"], &checks)
	}
	return checks, string(entries[0]["checks"]), err
}
