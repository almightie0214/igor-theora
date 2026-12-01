package codegraph

import (
	"slices"
	"testing"
)

func TestNeighborFiles(t *testing.T) {
	g := &Graph{Decls: map[DeclID]Decl{
		"entry": {File: `./src\entry.go`}, "local": {File: "src/entry.go"},
		"caller": {File: "src/caller.go"}, "dep": {File: "src/./dep.go"},
		"deep": {File: "src/deep.go"}, "noise": {File: "noise.go"}, "empty": {},
	}, Forward: map[DeclID][]Edge{}, Reverse: map[DeclID][]Edge{}}
	for _, edge := range []Edge{
		{From: "caller", To: "entry", Kind: EdgeResolved},
		{From: "entry", To: "dep", Kind: EdgeResolved},
		{From: "entry", To: "dep", Kind: EdgeDynamicDeclared},
		{From: "dep", To: "deep", Kind: EdgeResolved},
		{From: "deep", To: "caller", Kind: EdgeResolved},
		{From: "entry", To: "local", Kind: EdgeResolved},
		{From: "entry", To: "noise", Kind: EdgeUnresolvedSameName},
		{From: "noise", To: "entry", Kind: EdgeDynamicMinimal},
		{From: "entry", To: "empty", Kind: EdgeResolved},
		{From: "entry", To: "missing", Kind: EdgeResolved},
	} {
		g.Forward[edge.From] = append(g.Forward[edge.From], edge)
		g.Reverse[edge.To] = append(g.Reverse[edge.To], edge)
	}
	for _, tc := range []struct {
		name  string
		seeds []string
		hops  int
		want  []FileNeighbor
	}{
		{"callers_and_callees", []string{"src/entry.go"}, 1, []FileNeighbor{{"src/dep.go", 1, 2}, {"src/caller.go", 1, 1}}},
		{"two_hops", []string{`src\entry.go`}, 2, []FileNeighbor{{"src/dep.go", 1, 2}, {"src/caller.go", 1, 1}, {"src/deep.go", 2, 2}}},
		{"cycle", []string{"src/entry.go"}, 10, []FileNeighbor{{"src/dep.go", 1, 2}, {"src/caller.go", 1, 1}, {"src/deep.go", 2, 2}}},
		{"multiple_seeds_and_tie", []string{"src/entry.go", "src/dep.go", "./src/entry.go", ""}, 1, []FileNeighbor{{"src/caller.go", 1, 1}, {"src/deep.go", 1, 1}}},
		{"no_seeds", nil, 2, nil},
		{"empty_seed", []string{""}, 2, nil},
		{"missing_seed", []string{"absent.go"}, 2, nil},
		{"zero_hops", []string{"src/entry.go"}, 0, nil},
		{"negative_hops", []string{"src/entry.go"}, -1, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for range 10 {
				if got := NeighborFiles(g, tc.seeds, tc.hops); !slices.Equal(got, tc.want) {
					t.Fatalf("neighbors = %+v, want %+v", got, tc.want)
				}
			}
		})
	}
	if got := NeighborFiles(nil, []string{"src/entry.go"}, 1); len(got) != 0 {
		t.Fatalf("nil graph neighbors = %+v", got)
	}
}
