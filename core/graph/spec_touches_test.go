package graph

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestSuggestTouches(t *testing.T) {
	t.Parallel()
	data := []byte(`{"id":"g","title":"Goal","spec":"z.go core/ core/x.go","tasks":[{"id":"first","title":"First","spec":"other.go","touches":["other.go"]},{"id":"t","title":"Task","spec":"not-core/x.go core/x.go.more /core/x.go core/x.go/child ` + "`core/x.go`" + ` (core/) missing.go"}]}`)
	_, _, _, err := ParseGoalSpec(data)
	got := SuggestTouches(err, data, []string{"core/x.go", "z.go", "other.go"})
	var invalid *SpecError
	if !errors.As(got, &invalid) || invalid.Rule != "touches_required" || invalid.Path != "$.tasks[1].touches" || invalid.Detail != "at least one path is required; 후보: core/x.go, core/, z.go" {
		t.Fatalf("suggestion: %v", got)
	}
	if strings.Contains(got.Error(), "other.go") {
		t.Fatal("used another Task's spec")
	}
	if noPaths := SuggestTouches(err, data, nil); noPaths != err {
		t.Fatalf("empty suggestion changed refusal: %v", noPaths)
	}
	var original *SpecError
	if !errors.As(err, &original) || original.Detail != "at least one path is required" {
		t.Fatal("mutated original error")
	}
	unrelated := &SpecError{"id", "$.id", "invalid id"}
	if SuggestTouches(unrelated, data, []string{"core/x.go"}) != unrelated {
		t.Fatal("annotated other refusal")
	}
}

func TestSuggestTouchesTenInSpecOrder(t *testing.T) {
	t.Parallel()
	files := []string{"a.go", "b.go", "c.go", "d.go", "e.go", "f.go", "g.go", "h.go", "i.go", "j.go", "k.go", "l.go"}
	data := specJSON(t, func(g, task map[string]any) {
		delete(task, "touches")
		task["spec"] = "l.go k.go j.go i.go h.go g.go f.go e.go d.go c.go b.go a.go l.go"
		g["spec"] = "a.go"
	})
	_, _, _, err := ParseGoalSpec(data)
	got := SuggestTouches(err, data, files)
	_, text, ok := strings.Cut(got.Error(), "후보: ")
	want := []string{"l.go", "k.go", "j.go", "i.go", "h.go", "g.go", "f.go", "e.go", "d.go", "c.go"}
	if !ok || !reflect.DeepEqual(strings.Split(text, ", "), want) {
		t.Fatal(got)
	}
}
