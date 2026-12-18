package sandbox

import (
	"bufio"
	"bytes"
	"context"
	"errors"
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
}
type SearchResult struct {
	Lines     []SearchLine
	Skipped   int
	Truncated bool
	size      int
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
		match := re.Match(raw)
		if !match && around == 0 {
			continue
		}
		if !w.add(SearchLine{Path: display, Number: n, Text: scanner.Text(), Match: match}) {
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

type searchWindow struct {
	out             *SearchResult
	around, through int
	before          []SearchLine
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
	if len(out.Lines) >= 200 || out.size+weight > sourceLimit {
		out.Truncated = true
		return false
	}
	out.Lines = append(out.Lines, line)
	out.size += weight
	return true
}
