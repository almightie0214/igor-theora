package agent

import (
	"encoding/json"
	"testing"
)

func TestValidateSubmitAdjacent(t *testing.T) {
	cases := []struct {
		name    string
		entries []Adjacent
		bad     bool
	}{
		{"omitted", nil, false},
		{"empty", []Adjacent{}, false},
		{"rules", []Adjacent{{"x_test.go", "1", "fixture"}, {"x.go", "2a", "cause"}, {"y.go", "2b", "field"}}, false},
		{"rule", []Adjacent{{"x.go", "2", "cause"}}, true},
		{"reason", []Adjacent{{"x.go", "2a", " \n"}}, true},
		{"file", []Adjacent{{" ", "2b", "field"}}, true},
		{"duplicate", []Adjacent{{"x.go", "2a", "cause"}, {"x.go", "2b", "field"}}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := Submit{Summary: "Change", TestsRun: []string{}, Adjacent: c.entries}
			data, err := json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			var decoded Submit
			if err := decodeArguments(string(data), &decoded); err != nil {
				t.Fatal(err)
			}
			if err := validateSubmit(decoded, ""); (err != nil) != c.bad {
				t.Fatalf("err=%v", err)
			}
		})
	}
	entries := make([]Adjacent, 51)
	for i := range entries {
		entries[i] = Adjacent{File: string(rune('a'+i)) + ".go", Rule: "2a", Reason: "cause"}
	}
	if err := validateSubmit(Submit{Summary: "Change", TestsRun: []string{}, Adjacent: entries[:50]}, ""); err != nil {
		t.Fatal(err)
	}
	if err := validateSubmit(Submit{Summary: "Change", TestsRun: []string{}, Adjacent: entries}, ""); err == nil {
		t.Fatal("accepted >50 entries")
	}
	var schema struct {
		Properties map[string]struct {
			MaxItems int `json:"maxItems"`
			Items    struct {
				Required []string `json:"required"`
			} `json:"items"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(submitSchema().Parameters, &schema); err != nil {
		t.Fatal(err)
	}
	if a := schema.Properties["adjacent"]; a.MaxItems != 50 || len(a.Items.Required) != 3 {
		t.Fatalf("schema=%+v", a)
	}
}
