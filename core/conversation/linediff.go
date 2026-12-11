package conversation

import (
	"bytes"
	"fmt"
	"strings"
)

const (
	diffContext = 3
	patchLimit  = 256 << 10
	// ponytail: Myers stops at this many edits and the rest of the file reads as replaced;
	// a linear-space Myers would keep big rewrites minimal if they come up.
	maxEdits = 1000
)

type lineOp struct {
	kind byte // ' ', '-' or '+'
	text string
}

func diffLines(data []byte) []string {
	s := string(data)
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

func isBinary(data []byte) bool { return bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0 }

// lineDiff compares two versions of a file. A binary file has no line counts or patch.
func lineDiff(before, after []byte) (added, deleted int, patch string, truncated, binary bool) {
	if isBinary(before) || isBinary(after) {
		return 0, 0, "", false, true
	}
	ops := editScript(diffLines(before), diffLines(after))
	for _, op := range ops {
		switch op.kind {
		case '+':
			added++
		case '-':
			deleted++
		}
	}
	patch, truncated = hunks(ops)
	return added, deleted, patch, truncated, false
}

func editScript(a, b []string) []lineOp {
	head := 0
	for head < len(a) && head < len(b) && a[head] == b[head] {
		head++
	}
	tail := 0
	for tail < len(a)-head && tail < len(b)-head && a[len(a)-1-tail] == b[len(b)-1-tail] {
		tail++
	}
	var ops []lineOp
	for _, s := range a[:head] {
		ops = append(ops, lineOp{' ', s})
	}
	ops = append(ops, myers(a[head:len(a)-tail], b[head:len(b)-tail])...)
	for _, s := range a[len(a)-tail:] {
		ops = append(ops, lineOp{' ', s})
	}
	return ops
}

// myers is the O((N+M)D) shortest edit script, keeping each step's frontier to walk back.
func myers(a, b []string) []lineOp {
	n, m := len(a), len(b)
	limit := min(n+m, maxEdits)
	off := limit + 1
	v := make([]int, 2*limit+3)
	var trace [][]int
	for d := 0; d <= limit; d++ {
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || k != d && v[off+k-1] < v[off+k+1] {
				x = v[off+k+1]
			} else {
				x = v[off+k-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x, y = x+1, y+1
			}
			v[off+k] = x
			if x >= n && y >= m {
				trace = append(trace, append([]int(nil), v[off-d:off+d+1]...))
				return backtrack(a, b, trace)
			}
		}
		trace = append(trace, append([]int(nil), v[off-d:off+d+1]...))
	}
	ops := make([]lineOp, 0, n+m)
	for _, s := range a {
		ops = append(ops, lineOp{'-', s})
	}
	for _, s := range b {
		ops = append(ops, lineOp{'+', s})
	}
	return ops
}

func backtrack(a, b []string, trace [][]int) []lineOp {
	x, y := len(a), len(b)
	var rev []lineOp
	for d := len(trace) - 1; d > 0; d-- {
		prev := trace[d-1]
		at := func(k int) int { return prev[k+d-1] }
		k := x - y
		var pk int
		if k == -d || k != d && at(k-1) < at(k+1) {
			pk = k + 1
		} else {
			pk = k - 1
		}
		px := at(pk)
		py := px - pk
		for x > px && y > py {
			x, y = x-1, y-1
			rev = append(rev, lineOp{' ', a[x]})
		}
		if pk == k+1 {
			y--
			rev = append(rev, lineOp{'+', b[y]})
		} else {
			x--
			rev = append(rev, lineOp{'-', a[x]})
		}
	}
	for x > 0 {
		x--
		rev = append(rev, lineOp{' ', a[x]})
	}
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev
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
			line := string(op.kind) + op.text + "\n"
			if out.Len()+len(line) > patchLimit {
				return out.String(), true
			}
			out.WriteString(line)
		}
		i = end
	}
	return out.String(), false
}
