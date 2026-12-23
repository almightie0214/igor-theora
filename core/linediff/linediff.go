// Package linediff compares two texts line by line.
package linediff

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"strings"
)

const (
	diffContext = 3
	patchLimit  = 256 << 10
	noNewline   = "\\ No newline at end of file\n"
)

type lineOp struct {
	kind byte   // ' ', '-' or '+'
	text string // the line with its newline; the last line of a file may have none
}

func diffLines(data []byte) []string {
	var lines []string
	for s := string(data); s != ""; {
		n := strings.IndexByte(s, '\n') + 1
		if n == 0 {
			n = len(s)
		}
		lines, s = append(lines, s[:n]), s[n:]
	}
	return lines
}

// Binary reports whether data looks like something other than text, as Git decides it.
func Binary(data []byte) bool { return bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0 }

// Change is what one text needs to become another.
type Change struct {
	Added     int    `json:"added"`
	Deleted   int    `json:"deleted"`
	Patch     string `json:"patch,omitempty"` // unified hunks, a line that starts with @@ ahead of each
	Truncated bool   `json:"truncated,omitzero"`
}

// Join adds the change of another text after this one.
func (c *Change) Join(next Change) {
	c.Added, c.Deleted = c.Added+next.Added, c.Deleted+next.Deleted
	c.Patch, c.Truncated = c.Patch+next.Patch, c.Truncated || next.Truncated
}

// Diff counts the lines two texts add and delete, and with patch set writes the
// unified hunks. A missing final newline is a change of its own, as in Git. It stops
// early, with ctx's error, when the request is gone.
func Diff(ctx context.Context, before, after []byte, patch bool) (Change, error) {
	ops := (&differ{ctx}).editScript(diffLines(before), diffLines(after))
	if err := ctx.Err(); err != nil {
		return Change{}, err
	}
	var c Change
	for _, op := range ops {
		switch op.kind {
		case '+':
			c.Added++
		case '-':
			c.Deleted++
		}
	}
	if patch {
		c.Patch, c.Truncated = hunks(ops)
	}
	return c, nil
}

// Parse counts a unified patch that something else wrote.
func Parse(patch string) Change {
	c := Change{Patch: patch}
	hunk := false
	for line := range strings.SplitSeq(patch, "\n") {
		switch {
		case strings.HasPrefix(line, "@@"):
			hunk = true
		case hunk && strings.HasPrefix(line, "+"):
			c.Added++
		case hunk && strings.HasPrefix(line, "-"):
			c.Deleted++
		}
	}
	return c
}

// differ searches edit scripts for one request.
type differ struct{ ctx context.Context }

// editScript is an edit script, shortest unless the search gets too costly (see
// middleSnake). Lines that appear on one side only can never match, so they are set
// aside before the search and put back as edits afterwards; a rewritten file then
// costs no search at all.
func (dd *differ) editScript(a, b []string) []lineOp {
	inA, inB := make(map[string]bool, len(a)), make(map[string]bool, len(b))
	for _, s := range a {
		inA[s] = true
	}
	for _, s := range b {
		inB[s] = true
	}
	var ka, kb []int // the indexes of lines kept for the search
	for i, s := range a {
		if inB[s] {
			ka = append(ka, i)
		}
	}
	for i, s := range b {
		if inA[s] {
			kb = append(kb, i)
		}
	}
	sa, sb := make([]string, len(ka)), make([]string, len(kb))
	for n, i := range ka {
		sa[n] = a[i]
	}
	for n, i := range kb {
		sb[n] = b[i]
	}
	ops := make([]lineOp, 0, len(a)+len(b))
	pa, pb := 0, 0
	flush := func(toA, toB int) {
		for ; pa < toA; pa++ {
			ops = append(ops, lineOp{'-', a[pa]})
		}
		for ; pb < toB; pb++ {
			ops = append(ops, lineOp{'+', b[pb]})
		}
	}
	ia, ib := 0, 0
	for _, op := range dd.diffRange(sa, sb, nil) {
		switch op.kind {
		case ' ':
			flush(ka[ia], kb[ib])
			ops = append(ops, lineOp{' ', a[pa]})
			pa, pb, ia, ib = pa+1, pb+1, ia+1, ib+1
		case '-':
			flush(ka[ia], pb)
			ops = append(ops, lineOp{'-', a[pa]})
			pa, ia = pa+1, ia+1
		case '+':
			flush(pa, kb[ib])
			ops = append(ops, lineOp{'+', b[pb]})
			pb, ib = pb+1, ib+1
		}
	}
	flush(len(a), len(b))
	return ops
}

// diffRange appends the shortest edit script from a to b. It splits at the middle
// snake of Myers' linear-space refinement, so memory stays O(N+M) for any edit count.
func (dd *differ) diffRange(a, b []string, ops []lineOp) []lineOp {
	head := 0
	for head < len(a) && head < len(b) && a[head] == b[head] {
		ops = append(ops, lineOp{' ', a[head]})
		head++
	}
	a, b = a[head:], b[head:]
	tail := 0
	for tail < len(a) && tail < len(b) && a[len(a)-1-tail] == b[len(b)-1-tail] {
		tail++
	}
	common := a[len(a)-tail:]
	a, b = a[:len(a)-tail], b[:len(b)-tail]
	switch {
	case len(a) == 0 || len(b) == 0 || dd.ctx.Err() != nil:
		// One side is used up, or the request is gone and any valid script will do.
		for _, s := range a {
			ops = append(ops, lineOp{'-', s})
		}
		for _, s := range b {
			ops = append(ops, lineOp{'+', s})
		}
	default:
		x, y, u, v := dd.middleSnake(a, b)
		ops = dd.diffRange(a[:x], b[:y], ops)
		for _, s := range a[x:u] {
			ops = append(ops, lineOp{' ', s})
		}
		ops = dd.diffRange(a[u:], b[v:], ops)
	}
	for _, s := range common {
		ops = append(ops, lineOp{' ', s})
	}
	return ops
}

// middleSnake runs the forward and reverse searches until they overlap and returns
// the snake (x,y)→(u,v) that lies on a shortest edit path. a and b are not empty
// and differ in their first and last lines. Like Git's xdiff, a search that passes
// its cost bound, or whose request is gone, splits at the point either search has
// carried furthest instead: the script stays valid but may not be the shortest.
func (dd *differ) middleSnake(a, b []string) (x, y, u, v int) {
	limit := (len(a) + len(b) + 1) / 2
	cost := max(256, int(math.Sqrt(float64(len(a)+len(b)+3))))
	s := snakeSearch{a: a, b: b, delta: len(a) - len(b), off: limit + 1, fwd: make([]int, 2*limit+3), rev: make([]int, 2*limit+3)}
	for d := 0; d <= limit; d++ {
		if x, y, u, v, ok := s.forward(d); ok {
			return x, y, u, v
		}
		if x, y, u, v, ok := s.reverse(d); ok {
			return x, y, u, v
		}
		// From d = 1 on both searches have left their corners, so the split makes progress.
		if d >= 1 && (d >= cost || d%64 == 0 && dd.ctx.Err() != nil) {
			x, y := s.furthest(d)
			return x, y, x, y
		}
	}
	panic("middleSnake: no overlap") // unreachable: the searches meet by d = ⌈(n+m)/2⌉
}

// furthest gives the point inside the grid that round d of either search has carried
// furthest from its own corner.
func (s *snakeSearch) furthest(d int) (x, y int) {
	n, m := len(s.a), len(s.b)
	best := -1
	for k := -d; k <= d; k += 2 {
		if fx, fy := s.fwd[s.off+k], s.fwd[s.off+k]-k; fx <= n && fy >= 0 && fy <= m && fx+fy > best {
			best, x, y = fx+fy, fx, fy
		}
		if rx, ry := s.rev[s.off+k], s.rev[s.off+k]-k; rx <= n && ry >= 0 && ry <= m && rx+ry > best {
			best, x, y = rx+ry, n-rx, m-ry
		}
	}
	return x, y
}

// snakeSearch holds the furthest x reached on each diagonal: fwd from the start,
// rev from the end (counted backwards).
type snakeSearch struct {
	a, b       []string
	delta, off int
	fwd, rev   []int
}

// forward runs round d of the forward search; with an odd delta it can meet the reverse one.
func (s *snakeSearch) forward(d int) (x, y, u, v int, ok bool) {
	n, m := len(s.a), len(s.b)
	for k := -d; k <= d; k += 2 {
		u := next(s.fwd, s.off, k, d)
		x, y := u, u-k
		v := y
		for u < n && v < m && s.a[u] == s.b[v] {
			u, v = u+1, v+1
		}
		s.fwd[s.off+k] = u
		if r := s.delta - k; s.delta&1 != 0 && r >= -(d-1) && r <= d-1 && u+s.rev[s.off+r] >= n {
			return x, y, u, v, true
		}
	}
	return 0, 0, 0, 0, false
}

// reverse runs round d of the reverse search; with an even delta it can meet the forward one.
func (s *snakeSearch) reverse(d int) (x, y, u, v int, ok bool) {
	n, m := len(s.a), len(s.b)
	for k := -d; k <= d; k += 2 {
		x := next(s.rev, s.off, k, d)
		y := x - k
		sx, sy := x, y
		for x < n && y < m && s.a[n-1-x] == s.b[m-1-y] {
			x, y = x+1, y+1
		}
		s.rev[s.off+k] = x
		if f := s.delta - k; s.delta&1 == 0 && f >= -d && f <= d && x+s.fwd[s.off+f] >= n {
			return n - x, m - y, n - sx, m - sy, true
		}
	}
	return 0, 0, 0, 0, false
}

// next steps onto diagonal k from the better neighbour of the previous round.
func next(v []int, off, k, d int) int {
	if k == -d || k != d && v[off+k-1] < v[off+k+1] {
		return v[off+k+1]
	}
	return v[off+k-1] + 1
}

// hunks writes the edit script as unified diff hunks.
func hunks(ops []lineOp) (string, bool) {
	var out strings.Builder
	oldNo, newNo := make([]int, len(ops)+1), make([]int, len(ops)+1)
	for i, op := range ops {
		oldNo[i+1], newNo[i+1] = oldNo[i], newNo[i]
		if op.kind != '+' {
			oldNo[i+1]++
		}
		if op.kind != '-' {
			newNo[i+1]++
		}
	}
	for i := 0; i < len(ops); {
		if ops[i].kind == ' ' {
			i++
			continue
		}
		start, end := max(0, i-diffContext), i
		for j := i; j < len(ops); j++ {
			if ops[j].kind != ' ' {
				end = j + 1
			} else if j-end >= 2*diffContext {
				break
			}
		}
		end = min(len(ops), end+diffContext)
		oldCount, newCount := oldNo[end]-oldNo[start], newNo[end]-newNo[start]
		oldStart, newStart := oldNo[start]+1, newNo[start]+1
		if oldCount == 0 {
			oldStart--
		}
		if newCount == 0 {
			newStart--
		}
		fmt.Fprintf(&out, "@@ -%d,%d +%d,%d @@\n", oldStart, oldCount, newStart, newCount)
		for _, op := range ops[start:end] {
			line := string(op.kind) + op.text
			if !strings.HasSuffix(line, "\n") {
				line += "\n" + noNewline
			}
			if out.Len()+len(line) > patchLimit {
				return out.String(), true
			}
			out.WriteString(line)
		}
		i = end
	}
	return out.String(), false
}
