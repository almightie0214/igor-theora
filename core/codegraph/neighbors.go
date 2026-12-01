package codegraph

import (
	"cmp"
	"slices"
)

// FileNeighbor is a file at its shortest distance from the seed files.
type FileNeighbor struct {
	File  string
	Hops  int
	Edges int // Resolved/declared edges linking to the preceding seed frontier.
}

// NeighborFiles expands in both directions, counting file hops rather than declaration hops.
func NeighborFiles(g *Graph, seedFiles []string, maxHops int) []FileNeighbor {
	if g == nil || len(seedFiles) == 0 || maxHops <= 0 {
		return nil
	}
	links := neighborLinks(g)
	seen := map[string]bool{}
	var frontier []string
	for _, seed := range seedFiles {
		file := cleanSlashPath(seed)
		if file != "" && !seen[file] {
			frontier = append(frontier, file)
			seen[file] = true
		}
	}
	var neighbors []FileNeighbor
	for hop := 1; hop <= maxHops && len(frontier) > 0; hop++ {
		next := map[string]int{}
		for _, file := range frontier {
			for target, edges := range links[file] {
				if !seen[target] {
					next[target] += edges
				}
			}
		}
		frontier = nil
		for file, edges := range next {
			seen[file] = true
			frontier = append(frontier, file)
			neighbors = append(neighbors, FileNeighbor{File: file, Hops: hop, Edges: edges})
		}
	}
	slices.SortFunc(neighbors, func(a, b FileNeighbor) int {
		return cmp.Or(cmp.Compare(a.Hops, b.Hops), cmp.Compare(b.Edges, a.Edges), cmp.Compare(a.File, b.File))
	})
	return neighbors
}

func neighborLinks(g *Graph) map[string]map[string]int {
	links := map[string]map[string]int{}
	// Forward contains every edge once; adding both directions avoids counting Reverse twice.
	for _, edges := range g.Forward {
		for _, edge := range edges {
			if edge.Kind != EdgeResolved && edge.Kind != EdgeDynamicDeclared {
				continue
			}
			from, to := cleanSlashPath(g.Decls[edge.From].File), cleanSlashPath(g.Decls[edge.To].File)
			if from == "" || to == "" || from == to {
				continue
			}
			if links[from] == nil {
				links[from] = map[string]int{}
			}
			if links[to] == nil {
				links[to] = map[string]int{}
			}
			links[from][to]++
			links[to][from]++
		}
	}
	return links
}
