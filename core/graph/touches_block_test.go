package graph

import "testing"

func TestTouchesBlock(t *testing.T) {
	for _, tc := range []struct {
		name         string
		a, b, shared []string
		want         bool
	}{
		{name: "empty", a: nil, b: []string{"docs/a"}, shared: []string{"docs/"}, want: true},
		{name: "both empty", want: true},
		{name: "prefix", a: []string{"core/"}, b: []string{`CORE\store\runs.go`}, want: true},
		{name: "normalized", a: []string{"./core/store/"}, b: []string{"core/x/../store/runs.go"}, want: true},
		{name: "distinct", a: []string{"core/store/"}, b: []string{"core/graph/"}},
		{name: "shared only", a: []string{"docs/a.md"}, b: []string{"docs/a.md"}, shared: []string{"docs/"}},
		{name: "filtered empty", a: []string{"docs/a.md"}, b: []string{"core/store/"}, shared: []string{"DOCS/"}},
		{name: "still exclusive", a: []string{"docs/a.md", "core/"}, b: []string{"docs/a.md", "core/store/"}, shared: []string{"docs/"}, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := TouchesBlock(tc.a, tc.b, tc.shared); got != tc.want {
				t.Errorf("got %v want %v", got, tc.want)
			}
			if got := TouchesBlock(tc.b, tc.a, tc.shared); got != tc.want {
				t.Errorf("reverse got %v want %v", got, tc.want)
			}
		})
	}
}
