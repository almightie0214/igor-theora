package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func selectionAttempt(f *fixture) *attemptState {
	task := f.task("t1")
	task.Attempt = 1
	a := f.e.newAttempt(task, nil)
	a.base = f.head()
	return a
}

func selectNote(t *testing.T, f *fixture, a *attemptState) *relevantNote {
	var id int64
	if err := f.e.stage(f.ctx, a, "prepare", func() error {
		id = a.runID
		return f.e.selectRelevant(f.ctx, a)
	}); err != nil {
		t.Fatal(err)
	}
	events, err := f.db.Events(f.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	note := relevantFromEvents(events)
	if note == nil {
		t.Fatal("selection note missing")
	}
	return note
}

func TestRelevantRecordKeepsOriginalBase(t *testing.T) {
	t.Parallel()
	f, j := relevantFixture(t)
	a := selectionAttempt(f)
	base := a.base
	old := &relevantNote{Paths: []string{"src/f01.go"}, Selection: "explicit"}
	if err := f.e.stage(f.ctx, a, "prepare", func() error {
		a.result = map[string]string{"base_commit": base}
		f.e.relevantNote(f.ctx, a, "relevant_files", old)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	a.base = f.commit(map[string]string{"src/f01.go": "package src\nfunc NewDeclaration() {}\n"})
	seedJudgeRun(t, f, a, "prepare", 1, "interrupted", `{"base_commit":"unrelated"}`)
	note := selectNote(t, f, a)
	if note.BaseCommit != base || j.calls != 0 || !reflect.DeepEqual(note.Paths, old.Paths) {
		t.Fatalf("old selection was replaced: %+v calls=%d", note, j.calls)
	}
	if strings.Contains(a.packet.RelevantFiles, "NewDeclaration") {
		t.Fatal("snapshot declarations came from a later base")
	}
	stored, selectedBase, err := f.e.relevantRecord(f.ctx, a)
	if err != nil || selectedBase != base || !reflect.DeepEqual(stored, note) {
		t.Fatalf("copied old note lost its original base: %+v %s %v", stored, selectedBase, err)
	}
}

func TestRelevantCurrentTargets(t *testing.T) {
	t.Parallel()
	f, j := relevantFixture(t)
	a := selectionAttempt(f)
	a.packet.GoalSpec = "Another Task changes src/f04.go"
	a.task.Spec = "Change src/f00.go and f01.go"
	a.task.Touches = []string{"src/", "src/f03.go", "src/new.go", "src/a_test.go"}
	a.task.Allowed = []string{"src/", "src/f05.go"}
	seedJudgeRun(t, f, a, "review", 1, "succeeded", `{"verdict":"changes_requested","findings":[{"file":"src/f11.go"},{"file":"src/f10.go"},{"file":"src/f11.go"},{"file":"notes.md"},{"file":"src/new.go"}]}`)
	note := selectNote(t, f, a)
	want := []string{"src/f11.go", "src/f10.go", "src/f03.go", "src/f00.go", "src/f01.go"}
	if !reflect.DeepEqual(note.Paths, want) || j.calls != 0 || note.Selection != "explicit" || !reflect.DeepEqual(note.Direct, want[:3]) {
		t.Fatalf("current targets: %+v calls=%d", note, j.calls)
	}
	if !reflect.DeepEqual(sectionPaths(a.packet.RelevantFiles), want) {
		t.Fatal("packet paths differ")
	}
	t.Run("goal_fix", func(t *testing.T) {
		f, a, j := newJudgeInput(t, "goal-review")
		f.write(".theora/lessons/digest.md", "<!-- theora-lessons through=0 -->\n")
		a.task.Touches = []string{"src/f00.go"}
		seedJudgeRun(t, f, a, "goal_review", 0, "succeeded", `{"needs":"fix","findings":[{"file":"src/f20.go"}]}`)
		_, note := prepareJudge(t, f, a)
		if !reflect.DeepEqual(note.Paths, []string{"src/f20.go"}) || len(j.calls) != 0 {
			t.Fatalf("aggregate spec/scope seeded Goal fix: %+v calls=%d", note, len(j.calls))
		}
	})
}

func TestRelevantCurrentTargetsRankedAndFallback(t *testing.T) {
	t.Parallel()
	for _, failed := range []bool{false, true} {
		t.Run(fmt.Sprint(failed), func(t *testing.T) {
			t.Parallel()
			f, a, _ := newJudgeInput(t, "t1")
			f.write(".theora/lessons/digest.md", "<!-- theora-lessons through=0 -->\n")
			a.task.Touches = []string{"src/f00.go"}
			a.task.Spec = strings.TrimPrefix(a.task.Spec, "Check current behavior in src/f00.go ")
			j := &testJudge{run: func(_ context.Context, qs []codex.JudgeQuestion) (map[string]float64, error) {
				if failed {
					return nil, errors.New("judge failed")
				}
				answers := map[string]float64{}
				for _, q := range qs {
					answers[q.ID] = .9
				}
				answers["src/f00.go"] = .09
				return answers, nil
			}}
			f.deps.Judge = j
			f.e = New(f.deps)
			seedJudgeRun(t, f, a, "review", 1, "succeeded", `{"verdict":"changes_requested","findings":[{"file":"src/f20.go"}]}`)
			_, note := prepareJudge(t, f, a)
			want := []string{"src/f20.go"}
			if failed {
				want = append(want, "src/f00.go")
			}
			for i := 1; len(want) < 20; i++ {
				want = append(want, fmt.Sprintf("src/f%02d.go", i))
			}
			if !reflect.DeepEqual(note.Paths, want) || j.calls != 1 {
				t.Fatalf("finding/rank/fallback order: %+v", note)
			}
		})
	}
	t.Run("finding_limit", func(t *testing.T) {
		f, a, j := newJudgeInput(t, "goal-review")
		f.write(".theora/lessons/digest.md", "<!-- theora-lessons through=0 -->\n")
		var findings, paths []string
		for i := 20; i >= 0; i-- {
			name := fmt.Sprintf("src/f%02d.go", i)
			findings = append(findings, `{"file":"`+name+`"}`)
			paths = append(paths, name)
		}
		seedJudgeRun(t, f, a, "goal_review", 0, "succeeded", `{"needs":"fix","findings":[`+strings.Join(findings, ",")+`]}`)
		_, note := prepareJudge(t, f, a)
		if !reflect.DeepEqual(note.Paths, paths[:20]) || note.Truncated != 1 || len(j.calls) != 1 {
			t.Fatalf("finding limit/order: %+v", note)
		}
	})
}

func TestRelevantDocumentSelection(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name             string
		touches, allowed []string
		finding          string
		skip             bool
	}{
		{"existing", []string{"notes.md"}, []string{"notes.md"}, "", true},
		{"new", []string{"src/new.adoc"}, []string{"src/new.adoc"}, "", true},
		{"extensions", []string{"new.md", "new.txt"}, []string{"new.rst", "new.adoc"}, "", true},
		{"mixed", []string{"notes.md", "src/f00.go"}, []string{"src/"}, "", false},
		{"tests_only", []string{"src/a_test.go"}, []string{"src/a_test.go"}, "", false},
		{"broad", []string{"src/"}, []string{"src/"}, "", false},
		{"root", []string{"."}, []string{"."}, "", false},
		{"unknown", []string{"unknown/new.md"}, []string{"unknown/new.md"}, "", false},
		{"directory", []string{"folder.md"}, []string{"folder.md"}, "", false},
		{"empty", nil, []string{"notes.md"}, "", false},
		{"code_finding", []string{"notes.md"}, []string{"notes.md"}, "src/f00.go", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f, j := relevantFixture(t)
			f.commit(map[string]string{"folder.md/child.txt": "directory, not a document file"})
			f.moveMain("HEAD")
			a := selectionAttempt(f)
			a.task.Touches, a.task.Allowed = tc.touches, tc.allowed
			if tc.finding != "" {
				seedJudgeRun(t, f, a, "review", 1, "succeeded", `{"verdict":"changes_requested","findings":[{"file":"`+tc.finding+`"}]}`)
			}
			note := selectNote(t, f, a)
			if (note.Selection == "documents_only") != tc.skip {
				t.Fatalf("document decision: %+v", note)
			}
			if tc.skip {
				rows, err := f.db.JudgeUsageBy(f.ctx, "")
				if j.calls != 0 || note.Input != nil || a.packet.RelevantFiles != "" || err != nil || len(rows) != 0 {
					t.Fatalf("document skip called judge: %+v rows=%v err=%v", note, rows, err)
				}
			} else if j.calls != 1 && note.Named == 0 {
				t.Fatalf("uncertain work skipped discovery: %+v calls=%d", note, j.calls)
			}
		})
	}
}

func TestRelevantRawThreshold(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"boundary", "empty", "cap", "missing", "invalid", "error", "off"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f, j := relevantFixture(t)
			j.run = func(_ context.Context, qs []codex.JudgeQuestion) (map[string]float64, error) {
				answers := map[string]float64{}
				for i, q := range qs {
					answers[q.ID] = .09
					if mode == "boundary" {
						answers[q.ID] = []float64{.09, .49, .5, .51}[min(i, 3)]
					} else if mode == "cap" {
						answers[q.ID] = .51
					}
				}
				if mode == "missing" {
					delete(answers, qs[0].ID)
				}
				if mode == "invalid" {
					answers[qs[0].ID] = 1.1
				}
				if mode == "error" {
					return nil, errors.New("judge unavailable")
				}
				return answers, nil
			}
			if mode == "off" {
				f.deps.Judge = nil
				f.e = New(f.deps)
			}
			a := selectionAttempt(f)
			a.task.Spec = "Change behavior in src/"
			note := selectNote(t, f, a)
			want, reason := 0, "below_threshold"
			if mode == "boundary" {
				want, reason = 9, "discovered"
			}
			if mode == "cap" {
				want, reason = 10, "discovered"
			}
			if mode == "off" {
				reason = "judge_off"
			}
			if mode == "missing" || mode == "invalid" || mode == "error" {
				reason = "judge_error"
			}
			if len(note.Paths) != want || note.Selection != reason || (a.packet.RelevantFiles == "") != (want == 0) {
				t.Fatalf("threshold: %+v", note)
			}
			checkRawSelection(t, note, mode)
		})
	}
}

func checkRawSelection(t *testing.T, note *relevantNote, mode string) {
	if mode == "boundary" || mode == "empty" || mode == "cap" {
		if len(note.Probabilities) != 12 || len(note.Bonuses) != 12 {
			t.Fatalf("dropped candidates lost audit scores: %+v", note)
		}
	}
	if mode == "boundary" {
		for i, p := range []float64{.09, .49, .5, .51} {
			name := fmt.Sprintf("src/f%02d.go", i)
			if note.Probabilities[name] != p || note.Bonuses[name] != .5 {
				t.Fatalf("raw threshold audit: %+v", note)
			}
		}
	}
	for _, name := range note.Paths {
		if note.Probabilities[name] <= .5 || note.Bonuses[name] != .5 {
			t.Fatalf("bonus crossed raw threshold: %+v", note)
		}
	}
}

func TestRelevantSelectionNote(t *testing.T) {
	t.Parallel()
	f, a, j := newJudgeInput(t, "t1")
	f.write(".theora/lessons/digest.md", "<!-- theora-lessons through=0 -->\n")
	a.task.Touches = []string{"src/f00.go"}
	seedJudgeRun(t, f, a, "review", 1, "succeeded", `{"verdict":"changes_requested","findings":[{"file":"src/f20.go"}]}`)
	_, note := prepareJudge(t, f, a)
	if len(j.calls) != 1 || len(note.Probabilities) != 21 || len(note.Bonuses) != 21 || note.Selection != "ranked" || !reflect.DeepEqual(note.Direct, []string{"src/f20.go", "src/f00.go"}) {
		t.Fatalf("incomplete audit: %+v calls=%d", note, len(j.calls))
	}
	checkSelectionQuestions(t, note, j.calls[0].questions)
	if note.Paths[0] != "src/f20.go" || !reflect.DeepEqual(note.Paths, sectionPaths(a.packet.RelevantFiles)) || len(note.Scores) != len(note.Paths) {
		t.Fatalf("packet/note mismatch: %+v", note)
	}
	for _, score := range note.Scores {
		if score != 2.8 {
			t.Fatalf("combined score=%v", score)
		}
	}
}

func checkSelectionQuestions(t *testing.T, note *relevantNote, qs []codex.JudgeQuestion) {
	for _, q := range qs {
		if note.Probabilities[q.ID] != .8 || note.Bonuses[q.ID] != 2 {
			t.Fatalf("raw/bonus missing for %s", q.ID)
		}
		if !strings.Contains(q.Instructions, "current findings") || !strings.Contains(q.False, "another Task") {
			t.Fatalf("weak relation question: %+v", q)
		}
	}
}

func TestRelevantEmptySelectionUsage(t *testing.T) {
	t.Parallel()
	f, j := relevantFixture(t)
	j.run = func(_ context.Context, qs []codex.JudgeQuestion) (map[string]float64, error) {
		answers := map[string]float64{}
		for _, q := range qs {
			answers[q.ID] = .09
		}
		return answers, nil
	}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if strings.Contains(fmt.Sprint(req), "# Relevant files") {
			t.Error("empty section reached implementer")
		}
		return response(
			toolCall("write_file", map[string]any{"path": "src/f00.go", "content": "package changed"}),
			toolCall("edit_file", map[string]any{"path": "src/f01.go", "old": "SECRET", "new": "changed"}),
			toolCall("edit_file", map[string]any{"path": "src/f02.go", "old": "absent", "new": "bad"}),
			toolCall("write_file", map[string]any{"path": "src/a_test.go", "content": "package test"}),
			toolCall("submit", map[string]any{"summary": "Done", "tests_run": []string{}})), nil
	})
	a := prepareRelevant(t, f)
	if a.packet.RelevantFiles != "" {
		t.Fatal("expected empty recommendation")
	}
	if err := f.e.stage(f.ctx, a, "implement", func() error { return f.e.implement(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	if err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	var got *relevantUsed
	for _, run := range f.runs("t1") {
		if run.Stage != "capture" {
			continue
		}
		for _, event := range relevantEvents(t, f, run) {
			var value struct {
				Used *relevantUsed `json:"relevant_files_used"`
			}
			if json.Unmarshal([]byte(event.Payload), &value) == nil && value.Used != nil {
				got = value.Used
			}
		}
	}
	want := &relevantUsed{Read: []string{}, Edited: []string{}, Unused: []string{}, Missed: []string{"src/f00.go", "src/f01.go"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("empty recommendation usage=%+v want=%+v", got, want)
	}
}
