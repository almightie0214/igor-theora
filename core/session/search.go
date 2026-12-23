package session

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/sandbox"
)

// Store the boundaries separately from the displayed text. A filename or
// matching line cannot create an edit reference by looking like a header.
type searchSpan struct {
	Path        string
	First, Last int
}

func (s *conversation) searchOutput(hits *sandbox.SearchResult) string {
	var b strings.Builder
	var spans []searchSpan
	found := 0
	for _, line := range hits.Lines {
		sep := "-"
		if line.Match {
			sep = ":"
			found++
		}
		fmt.Fprintf(&b, "%s:%d%s%s\n", line.Path, line.Number, sep, line.Text)
		i := len(spans) - 1
		if i >= 0 && spans[i].Path == line.Path && spans[i].Last+1 == line.Number {
			spans[i].Last++
		} else {
			spans = append(spans, searchSpan{line.Path, line.Number, line.Number})
		}
	}
	if hits.Truncated {
		b.WriteString("[output limit reached; narrow the query]\n")
	}
	if hits.Skipped > 0 {
		fmt.Fprintf(&b, "[%d binary, oversized or long-line files skipped]\n", hits.Skipped)
	}
	if len(spans) > 0 && s.Role != "reviewer" {
		s.work = &WorkFact{Action: "search", Search: spans, Found: found, More: hits.Truncated}
	}
	return b.String()
}

func (f *WorkFact) readReference() string {
	if len(f.Search) > 0 {
		return fmt.Sprintf("read_id=%d (shown lines only)\n", f.Item)
	}
	if f.FirstLine > 0 {
		return fmt.Sprintf("read_id=%d (lines %d-%d)\n", f.Item, f.FirstLine, f.LastLine)
	}
	return ""
}

func (w *WorkFact) visibleLines(path, text string) (map[int]string, error) {
	result := make(map[int]string)
	spans := w.Search
	if w.Action == "read" && w.FirstLine > 0 {
		spans = []searchSpan{{w.Path, w.FirstLine, w.LastLine}}
	}
	for _, span := range spans {
		for n := span.First; n <= span.Last; n++ {
			line, rest, ok := strings.Cut(text, "\n")
			if !ok {
				return nil, fmt.Errorf("incomplete source reference")
			}
			text = rest
			if filepath.ToSlash(path) != filepath.ToSlash(span.Path) {
				continue
			}
			prefix := strconv.Itoa(n)
			if w.Action == "search" {
				prefix = span.Path + ":" + prefix
			}
			suffix, ok := strings.CutPrefix(line, prefix)
			if !ok || len(suffix) == 0 || (suffix[0] != ':' && suffix[0] != '-') {
				return nil, fmt.Errorf("invalid source reference")
			}
			result[n] = suffix[1:]
		}
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("read_id does not contain lines for this path")
	}
	return result, nil
}
