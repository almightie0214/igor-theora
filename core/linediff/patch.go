package linediff

import (
	"fmt"
	"strings"
)

// PatchLimit caps the patch of one file on a screen, in bytes.
const PatchLimit = 256 << 10

const noNewline = "\\ No newline at end of file\n"

// Parse counts a unified patch that something else wrote.
func Parse(patch string) Change {
	c := Count(Read(patch))
	c.Patch = patch
	return c
}

// Read gives the lines of the hunks of a patch.
func Read(patch string) []Line {
	var lines []Line
	hunk := false
	for line := range strings.Lines(patch) {
		switch {
		case strings.HasPrefix(line, "@@"):
			hunk = true
		case strings.HasPrefix(line, "diff --git "):
			hunk = false // of the next file
		case !hunk:
		case line[0] == ' ' || line[0] == '-' || line[0] == '+':
			lines = append(lines, Line{line[0], line[1:]})
		case line[0] == '\\' && len(lines) > 0:
			last := &lines[len(lines)-1]
			last.Text = strings.TrimSuffix(last.Text, "\n")
		}
	}
	return lines
}

// Hunks tells from which line to which each hunk goes, with so many of those that stay around each change.
func Hunks(lines []Line, around int) (hunks [][2]int) {
	for i := 0; i < len(lines); {
		if lines[i].Kind == ' ' {
			i++
			continue
		}
		start, end := max(0, i-around), i
		for j := i; j < len(lines); j++ {
			if lines[j].Kind != ' ' {
				end = j + 1
			} else if j-end >= 2*around {
				break
			}
		}
		end = min(len(lines), end+around)
		hunks = append(hunks, [2]int{start, end})
		i = end
	}
	return hunks
}

// Write gives the lines as unified hunks with so many of those that stay around each change.
// It stops ahead of the line that would pass the limit, in bytes; 0 is none.
func Write(lines []Line, around, limit int) (patch string, truncated bool) {
	var out strings.Builder
	oldNo, newNo := make([]int, len(lines)+1), make([]int, len(lines)+1)
	for i, l := range lines {
		oldNo[i+1], newNo[i+1] = oldNo[i], newNo[i]
		if l.Kind != '+' {
			oldNo[i+1]++
		}
		if l.Kind != '-' {
			newNo[i+1]++
		}
	}
	for _, hunk := range Hunks(lines, around) {
		start, end := hunk[0], hunk[1]
		oldCount, newCount := oldNo[end]-oldNo[start], newNo[end]-newNo[start]
		oldStart, newStart := oldNo[start]+1, newNo[start]+1
		if oldCount == 0 {
			oldStart--
		}
		if newCount == 0 {
			newStart--
		}
		fmt.Fprintf(&out, "@@ -%d,%d +%d,%d @@\n", oldStart, oldCount, newStart, newCount)
		for _, l := range lines[start:end] {
			line := string(l.Kind) + l.Text
			if !strings.HasSuffix(line, "\n") {
				line += "\n" + noNewline
			}
			if limit > 0 && out.Len()+len(line) > limit {
				return out.String(), true
			}
			out.WriteString(line)
		}
	}
	return out.String(), false
}
