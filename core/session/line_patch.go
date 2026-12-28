package session

import (
	"encoding/json"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

type lineChange struct {
	First int    `json:"start_line"`
	Last  int    `json:"end_line"`
	New   string `json:"new"`
}

func (s *conversation) resolveEdits(path string, a arguments) ([]sandbox.Edit, error) {
	old, hasOld := a.text["old"]
	replacement, hasNew := a.text["new"]
	if a.readID != 0 || len(a.patch) > 0 {
		if a.readID == 0 || len(a.patch) == 0 || hasOld || hasNew || len(a.edits) > 0 {
			return nil, lang.Errorf("supply read_id and patch together, without old, new or edits")
		}
		return s.log.lineEdits(path, a.readID, a.patch)
	}
	if hasOld && hasNew && len(a.edits) == 0 {
		a.edits = []sandbox.Replacement{{Old: old, New: replacement}}
	} else if hasOld || hasNew || len(a.edits) == 0 {
		return nil, lang.Errorf("provide either old and new or edits")
	}
	result := make([]sandbox.Edit, len(a.edits))
	for i, pair := range a.edits {
		result[i].Replacement = pair
	}
	return result, nil
}

// Only a successful read of this path can provide the expected text.
// File contents are never copied from model-supplied line numbers alone.
func (t *transcript) lineEdits(path string, id int, changes []lineChange) ([]sandbox.Edit, error) {
	row, err := t.get(id)
	if err != nil {
		return nil, err
	}
	w := row.Work
	if row.Source != "tool_output" || w == nil || (w.Action != "read" && w.Action != "search") {
		return nil, lang.Errorf("read_id must refer to a numbered read or search")
	}
	var item codex.Item
	if err = json.Unmarshal(row.Item, &item); err != nil {
		return nil, err
	}
	visible, err := w.visibleLines(path, item.Output)
	if err != nil {
		return nil, err
	}
	return w.replacements(id, visible, changes)
}

func (w *WorkFact) replacements(id int, visible map[int]string, changes []lineChange) ([]sandbox.Edit, error) {
	result := make([]sandbox.Edit, 0, len(changes))
	prev := 0
	for _, v := range changes {
		if v.First <= prev || v.Last < v.First {
			return nil, lang.Errorf("patch ranges must be ordered and disjoint")
		}
		var lines []string
		for n := v.First; n <= v.Last; n++ {
			line, ok := visible[n]
			if !ok {
				if w.Action == "read" {
					return nil, lang.Errorf("read_id=%d covers lines %d-%d, not %d-%d; no changes made", id, w.FirstLine, w.LastLine, v.First, v.Last)
				}
				return nil, lang.Errorf("read_id=%d does not show line %d for this file; no changes made", id, n)
			}
			lines = append(lines, line)
		}
		result = append(result, sandbox.Edit{Line: v.First, Replacement: sandbox.Replacement{Old: strings.Join(lines, "\n"), New: v.New}})
		prev = v.Last
	}
	return result, nil
}
