package session

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

func sourceRead() tool {
	return tool{"read", lang.Say("Read text, or view a PNG, JPEG, GIF or WebP image or a PDF. For numbered lines of text use inclusive start_line and/or end_line (1-based, up to 600 lines, 48 KiB). A PDF gives its first 20 pages and how many it has; for others use inclusive start_page and/or end_page (1-based, up to 20 pages)."), []string{"path"}, []string{"start_line", "end_line", "start_page", "end_page"}}
}

func searchSource() tool {
	return tool{"search", lang.Say("Search workspace text using a Go regular expression. Optional path and filename glob. context_lines adds 0-20 lines on each side. Matches path:line:text, context path:line-text. Up to 200 lines, 32 KiB."), []string{"pattern"}, []string{"path", "glob", "context_lines"}}
}

func sourceEdit() tool {
	return tool{"edit", lang.Say("Use old/new or edits [{old,new}] for unique text. For whole lines use read_id from read or search and patch [{start_line,end_line,new}] in ascending, non-overlapping original line order (inclusive). Stay in one file and only edit lines shown. Supply only replacement text; empty deletes lines. Stale targets abort the entire edit."), []string{"path"}, []string{"old", "new", "edits", "read_id", "patch"}}
}

var (
	editSchema  = reportSchema[sandbox.Replacement]()
	patchSchema = reportSchema[lineChange]()
)

func (a *arguments) sourceOption(key string, data json.RawMessage) error {
	if key == "edits" {
		var rows any
		if json.Unmarshal(data, &rows) != nil || editSchema.Validate(rows) != nil || json.Unmarshal(data, &a.edits) != nil || len(a.edits) == 0 {
			return lang.Errorf("edits must be a nonempty array of old/new string pairs")
		}
		return nil
	}
	if key == "patch" {
		var rows any
		if json.Unmarshal(data, &rows) != nil || patchSchema.Validate(rows) != nil || json.Unmarshal(data, &a.patch) != nil || len(a.patch) == 0 {
			return lang.Errorf("patch must contain start_line, end_line and new for each change")
		}
		return nil
	}
	n := map[string]*int{"read_id": &a.readID, "start_line": &a.first, "end_line": &a.last, "start_page": &a.firstPage, "end_page": &a.lastPage}[key]
	if json.Unmarshal(data, n) != nil || *n <= 0 {
		return lang.Errorf("%s must be a positive integer", key)
	}
	return nil
}

func (s *conversation) workerTool(ctx context.Context, e Executor, name string, a arguments) (string, error) {
	path := a.text["path"]
	switch name {
	case "shell":
		return s.shell(ctx, e, a), nil
	case "write":
		return "ok", e.WriteFile(path, []byte(a.text["content"]))
	case "read":
		if a.first == 0 && a.last == 0 {
			return s.read(e, path, a.firstPage, a.lastPage)
		}
		return s.readRange(e, path, a)
	case "edit":
		edits, err := s.resolveEdits(path, a)
		if err != nil {
			return "", err
		}
		return "ok", e.EditMany(path, edits)
	case "search":
		hits, err := e.Search(path, a.text["pattern"], a.text["glob"], a.around)
		if err != nil {
			return "", err
		}
		return s.searchOutput(hits), nil
	}
	return "", lang.Errorf("unknown worker tool %q", name)
}

func (s *conversation) readRange(e Executor, path string, a arguments) (string, error) {
	if a.last > 0 && a.last < a.first {
		return "", lang.Errorf("end_line precedes start_line")
	}
	if strings.EqualFold(filepath.Ext(path), ".pdf") {
		return "", lang.Errorf("PDF는 줄이 아니라 start_page와 end_page로 고른다")
	}
	text, cut, err := e.ReadLines(path, max(1, a.first), a.last)
	if err == nil && text != "" {
		lines := strings.Count(text, "\n")
		first := max(1, a.first)
		if lines > 0 {
			s.work = &WorkFact{Action: "read", Path: path, FirstLine: first, LastLine: first + lines - 1}
		}
	}
	if cut {
		text += lang.Say("[output limit reached; narrow the query]") + "\n"
	}
	return text, err
}
