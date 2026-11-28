package main

import (
	"maps"
	"strings"
)

// pathBranch represents one conjunctive branch of conditions that must hold
// simultaneously for a matcher to accept a path.
type pathBranch struct {
	pats []routePattern
	segs map[int]string
	lens map[int]bool
}

// pathCover is a disjunction (union) of pathBranch values. A matcher is sound
// only when every branch in its accepted cover is constrained (either has at
// least one direct routePattern or fixes segment 0 of a slash-split path).
type pathCover []pathBranch

func unconstrainedCover() pathCover {
	return pathCover{{}}
}

func patternCover(p routePattern) pathCover {
	return pathCover{{pats: []routePattern{p}}}
}

func (b pathBranch) isCovered() bool {
	return len(b.pats) > 0 || b.segs[0] != ""
}

func (c pathCover) isAllCovered() bool {
	if len(c) == 0 {
		return false
	}
	for _, b := range c {
		if !b.isCovered() {
			return false
		}
	}
	return true
}

func (b pathBranch) clone() pathBranch {
	out := pathBranch{pats: append([]routePattern(nil), b.pats...)}
	if len(b.segs) > 0 {
		out.segs = maps.Clone(b.segs)
	}
	if len(b.lens) > 0 {
		out.lens = maps.Clone(b.lens)
	}
	return out
}

func mergeBranches(a, b pathBranch) (pathBranch, bool) {
	out := a.clone()
	for _, p := range b.pats {
		if !containsPattern(out.pats, p) {
			out.pats = append(out.pats, p)
		}
	}
	for idx, val := range b.segs {
		if prev, ok := out.segs[idx]; ok && prev != val {
			return pathBranch{}, false
		}
		if out.segs == nil {
			out.segs = make(map[int]string)
		}
		out.segs[idx] = val
	}
	if len(b.lens) > 0 {
		if len(out.lens) == 0 {
			out.lens = maps.Clone(b.lens)
		} else {
			inter := make(map[int]bool)
			for l := range out.lens {
				if b.lens[l] {
					inter[l] = true
				}
			}
			if len(inter) == 0 {
				return pathBranch{}, false
			}
			out.lens = inter
		}
	}
	return out, true
}

func coverAnd(a, b pathCover) pathCover {
	if len(a) == 0 || len(b) == 0 {
		return nil
	}
	var out pathCover
	for _, ba := range a {
		for _, bb := range b {
			if merged, ok := mergeBranches(ba, bb); ok {
				out = append(out, merged)
			}
		}
	}
	return out
}

func coverOr(a, b pathCover) pathCover {
	return append(append(pathCover(nil), a...), b...)
}

func containsPattern(list []routePattern, target routePattern) bool {
	for _, p := range list {
		if p == target {
			return true
		}
	}
	return false
}

func coverToPatterns(cover pathCover) []routePattern {
	var out []routePattern
	seen := make(map[routePattern]bool)
	add := func(p routePattern) {
		if p.path != "" && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, b := range cover {
		for _, p := range b.pats {
			add(p)
		}
		if b.segs[0] != "" {
			for _, p := range branchSegPatterns(b) {
				add(p)
			}
		}
	}
	return out
}

func branchSegPatterns(b pathBranch) []routePattern {
	maxIdx := 0
	for b.segs[maxIdx+1] != "" {
		maxIdx++
	}
	var segs []string
	for i := 0; i <= maxIdx; i++ {
		segs = append(segs, b.segs[i])
	}
	base := "/" + strings.Join(segs, "/")
	wantExact := b.lens[maxIdx+1]
	wantPrefix := false
	for l := range b.lens {
		if l > maxIdx+1 {
			wantPrefix = true
		}
	}
	if !wantExact && !wantPrefix {
		wantPrefix = true
	}
	var out []routePattern
	if wantExact {
		out = append(out, routePattern{path: base})
	}
	if wantPrefix {
		out = append(out, routePattern{path: base + "/", prefix: true})
	}
	return out
}
