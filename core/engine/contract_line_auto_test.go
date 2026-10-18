package engine

import (
	"encoding/json"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func caseLineBudgetAutoGrantCandidate(t *testing.T) {
	t.Parallel()
	f, g := autoLineFixture(t, 86, 0)
	f.done()
	notes := engineLineNotes(t, f)
	if len(notes) != 1 {
		t.Fatal(notes)
	}
	assertEngineLineNote(t, notes[0], "gate", map[string]int{"core_lines": 86})
	if notes[0].Run.Status != "succeeded" || readLineStop(notes[0].Run) != nil || g.count() != 1 || g.caps[0].CoreLines != 186 || lineMain(t, f).CoreLines != 186 {
		t.Fatal("candidate grant did not reach gate and main", notes, g.caps, lineMain(t, f))
	}
	if f.provider.count("t1/maestro") != 0 || f.provider.count("t1/implementer") != 1 || f.task("t1").Attempt != 1 || f.task("t1").Status != graph.Done {
		t.Fatal("line growth consumed an attempt or invoked Maestro", f.runs("t1"))
	}
	if f.commitSubject(f.publishedHead()) != "Budget g1/t1" || !strings.Contains(f.commitMessage(f.publishedHead()), "Budget-Grant: core_lines 100→186") {
		t.Fatal("missing budget commit", f.commitMessage(f.publishedHead()))
	}
}

func caseLineBudgetTablesStillBlock(t *testing.T) {
	t.Parallel()
	f, g := autoLineFixture(t, 5, 1)
	waitLineBlocked(t, f)
	if g.count() != 0 {
		t.Fatal("gate ran before table approval")
	}
	run := runsAt(f.runs("t1"), "gate")[0]
	stop := readLineStop(run)
	if stop == nil || !reflect.DeepEqual(stop.Over, map[string]int{"sqlite_tables": 1}) || strings.Contains(f.task("t1").BlockedReason, "core_lines") {
		t.Fatal("line overage leaked into structural stop", stop)
	}
	notes := engineLineNotes(t, f)
	if len(notes) != 1 || notes[0].Run.ID != run.ID {
		t.Fatal(notes)
	}
	assertEngineLineNote(t, notes[0], "gate", map[string]int{"core_lines": 5})
	approveLines(t, f, "t1", "human")
	f.done()
	if lineMain(t, f).CoreLines != 105 || lineMain(t, f).SQLiteTables != 6 || g.caps[0].CoreLines != 105 || g.caps[0].SQLiteTables != 6 || len(engineLineNotes(t, f)) != 1 {
		t.Fatal("mixed grants not applied exactly once", g.caps, lineMain(t, f))
	}
}

func autoLineFixture(t *testing.T, extra, tables int) (*fixture, *lineGate) {
	f, g := newLineFixture(t, oneTask())
	measure := f.e.deps.MeasureLines
	f.e.deps.MeasureLines = func(root string) (LineBudget, error) {
		b, err := measure(root)
		b.SQLiteTables = 5
		if _, err := os.Stat(filepath.Join(root, "t1.txt")); err == nil {
			b.CoreLines, b.SQLiteTables = 100+extra, 5+tables
		}
		return b, err
	}
	return f, g
}

func engineLineNotes(t *testing.T, f *fixture) []engineLineNote {
	var notes []engineLineNote
	for _, run := range f.runs("t1") {
		events, err := f.db.Events(f.ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			var value struct {
				Grant *engineLineNote `json:"line_grant"`
			}
			if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &value) == nil && value.Grant != nil && value.Grant.By == "engine" {
				value.Grant.Run = run
				notes = append(notes, *value.Grant)
			}
		}
	}
	return notes
}

func assertEngineLineNote(t *testing.T, note engineLineNote, stage string, over map[string]int) {
	if note.By != "engine" || note.Reason != "auto" || note.Run.Stage != stage || !reflect.DeepEqual(note.Over, over) {
		t.Fatalf("grant %+v, want %s %v", note, stage, over)
	}
}

type engineLineNote struct {
	By, Reason string
	Over       map[string]int
	Run        store.Run
}
