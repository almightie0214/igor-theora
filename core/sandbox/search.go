package sandbox

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/lang"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Paths are chosen by the caller after its own directory and permission checks.
type SearchLine struct {
	Path   string
	Number int
	Text   string
	Match  bool
	More   int `json:",omitempty"` // hits of the same file after this one that PerFile leaves out
}
type SearchResult struct {
	Lines     []SearchLine
	Skipped   int
	Truncated bool
	// PerFile is for a person's eyes: it keeps the first hits of each file, a long line cut to what is around its hit.
	PerFile int `json:"-"`
	size    int
}

// String writes the lines for a model.
func (out *SearchResult) String() string {
	var b strings.Builder
	for _, line := range out.Lines {
		sep := "-"
		if line.Match {
			sep = ":"
		}
		fmt.Fprintf(&b, "%s:%d%s%s\n", line.Path, line.Number, sep, line.Text)
	}
	if out.Truncated {
		fmt.Fprintln(&b, lang.Say("[output limit reached; narrow the query]"))
	}
	if out.Skipped > 0 {
		fmt.Fprintln(&b, lang.Say("[%d binary, oversized or long-line files skipped]", out.Skipped))
	}
	return b.String()
}

// Scan one allowed file. Discard its provisional hits on binary input.
func (out *SearchResult) Scan(ctx context.Context, path, display string, re *regexp.Regexp, around int) error {
	if !utf8.ValidString(display) || strings.ContainsAny(display, "\r\n") {
		out.Skipped++
		return nil
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return err
	}
	scanner := bufio.NewScanner(file)
	scanner.Buffer(nil, 4<<20)
	start, size := len(out.Lines), out.size
	w := searchWindow{out: out, around: around}
	for n := 1; scanner.Scan(); n++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		raw := scanner.Bytes()
		if !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
			out.Lines, out.size = out.Lines[:start], size
			out.Skipped++
			return nil
		}
		if !w.next(display, n, raw, re.FindIndex(raw)) {
			return fs.SkipAll
		}
	}
	if errors.Is(scanner.Err(), bufio.ErrTooLong) {
		out.Lines, out.size = out.Lines[:start], size
		out.Skipped++
		return nil
	}
	return scanner.Err()
}

// excerpt cuts a line too long to read to the part around its first hit.
func excerpt(line []byte, hit int) []byte {
	const most, before = 240, 60
	if len(line) <= most {
		return line
	}
	from := max(0, hit-before)
	to := min(len(line), from+most)
	for from > 0 && !utf8.RuneStart(line[from]) {
		from--
	}
	for to < len(line) && !utf8.RuneStart(line[to]) {
		to--
	}
	return line[from:to]
}

type searchWindow struct {
	out             *SearchResult
	around, through int
	found           int
	before          []SearchLine
}

// next takes one line of the file, with where its first hit is. False ends the search.
func (w *searchWindow) next(path string, n int, text []byte, hit []int) bool {
	if hit == nil && w.around == 0 {
		return true
	}
	if w.out.PerFile > 0 && hit != nil {
		if w.found++; w.found > w.out.PerFile {
			w.out.Lines[len(w.out.Lines)-1].More++
			return true
		}
		text = excerpt(text, hit[0])
	}
	return w.add(SearchLine{Path: path, Number: n, Text: string(text), Match: hit != nil})
}

// Hold only the preceding context that has not yet been emitted. Intersecting
// windows over adjacent hits never duplicate lines or cross a file boundary.
func (w *searchWindow) add(line SearchLine) bool {
	if line.Match {
		w.through = line.Number + w.around
		n, size := len(w.out.Lines), w.out.size
		for _, previous := range w.before {
			if !w.out.emit(previous) {
				w.out.Lines, w.out.size = w.out.Lines[:n], size
				break
			}
		}
		if !w.out.emit(line) {
			w.out.Lines, w.out.size = w.out.Lines[:n], size
			return w.out.emit(line)
		}
		w.before = nil
		return true
	}
	if line.Number <= w.through {
		return w.out.emit(line)
	}
	if len(line.Text) > sourceLimit {
		w.before = nil
		return true
	}
	if len(w.before) == w.around {
		w.before = w.before[1:]
	}
	w.before = append(w.before, line)
	return true
}

func (out *SearchResult) emit(line SearchLine) bool {
	weight := len(line.Path) + len(line.Text) + 24
	if len(out.Lines) >= 200 || out.PerFile == 0 && out.size+weight > sourceLimit {
		out.Truncated = true
		return false
	}
	out.Lines = append(out.Lines, line)
	out.size += weight
	return true
}
