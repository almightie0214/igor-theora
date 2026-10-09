package graph

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoalTitleLimit(t *testing.T) {
	for _, test := range []struct {
		title, summary string
		want           string
	}{
		{strings.Repeat("가", 40), strings.Repeat("나", 200), ""},
		{strings.Repeat("가", 41), "", "title"},
		{"short", strings.Repeat("나", 201), "summary"},
		{"short", "line\nbreak", "summary"},
		{"short", "line\rbreak", "summary"},
		{"short", "", ""},
	} {
		data := specJSON(t, func(g, _ map[string]any) { g["title"], g["summary"] = test.title, test.summary })
		goal, _, _, err := ParseGoalSpec(data)
		if test.want == "" {
			if err != nil || goal.Title != test.title || goal.Summary != test.summary || !goal.SummarySet {
				t.Fatalf("valid: %+v %v", goal, err)
			}
			continue
		}
		var se *SpecError
		if !errors.As(err, &se) || se.Rule != test.want || se.Path != "$."+test.want {
			t.Fatalf("want %s, got %v", test.want, err)
		}
	}
	goal, _, _, err := ParseGoalSpec(specJSON(t, func(_, _ map[string]any) {}))
	if err != nil || goal.Summary != "" || goal.SummarySet {
		t.Fatalf("omitted: %+v %v", goal, err)
	}
}

func TestSummaryTypes(t *testing.T) {
	for _, value := range []any{nil, 1, []string{"s"}} {
		_, _, _, err := ParseGoalSpec(specJSON(t, func(g, _ map[string]any) { g["summary"] = value }))
		var se *SpecError
		if !errors.As(err, &se) || se.Path != "$.summary" || se.Rule != "json_type" {
			t.Fatalf("invalid summary type: %v", err)
		}
	}
}

func TestGoalFilesHaveShortTitles(t *testing.T) {
	// Walk upward rather than assuming a platform-specific working directory.
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
			break
		}
		next := filepath.Dir(root)
		if next == root {
			t.Fatal("repository root not found")
		}
		root = next
	}
	files, err := filepath.Glob(filepath.Join(root, "docs", "core", "goals", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := ParseGoalSpec(data); err != nil {
			t.Fatalf("%s: %v", filepath.Base(file), err)
		}
	}
}
