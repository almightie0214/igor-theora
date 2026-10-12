package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
)

func lessonFile(t *testing.T, f *fixture, name string) string {
	data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "lessons", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func pairReview(findings []agent.Finding, prior ...agent.PriorFinding) codex.Response {
	if prior == nil {
		prior = []agent.PriorFinding{}
	}
	return response(toolCall("submit_review", map[string]any{"verdict": "changes_requested", "findings": findings, "summary": "Fix findings", "prior": prior}))
}

func pairSubmit(path, text string, dispositions []agent.Disposition) codex.Response {
	return response(toolCall("write_file", map[string]any{"path": path, "content": text}), toolCall("submit", map[string]any{"summary": "Fix task", "tests_run": []string{}, "dispositions": dispositions}))
}

func TestE2EFixedFindingBecomesLessonOnMerge(t *testing.T) {
	// Sequential: Attempts share findings history; lessons are checked only after the successful merge.
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	findings := []agent.Finding{
		{Severity: "blocking", File: "t1.txt", Line: 7, Summary: "Accepted correction", Reason: "Actual failing behavior"},
		{Severity: "blocking", File: "t1.txt", Line: 8, Summary: strings.Repeat("가", 301), Reason: strings.Repeat("나", 1201)},
		{Severity: "blocking", File: "other.txt", Line: 9, Summary: "Rejected correction", Reason: "Outside the task"},
	}
	dispositions := []agent.Disposition{{Finding: 1, Action: "fixed", Reason: "Changed behavior and added a test"}, {Finding: 2, Action: "fixed", Reason: strings.Repeat("다", 1201)}, {Finding: 3, Action: "rejected", Reason: "Not a task requirement"}}
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n%2 == 0 {
			return writeSubmit("t1.txt", fmt.Sprintf("attempt %d\n", n)), nil
		}
		return pairSubmit("t1.txt", fmt.Sprintf("fixed %d\n", n), dispositions), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 3 {
			return passReview(1, 2, 3), nil
		}
		if _, err := os.Stat(filepath.Join(f.dir, ".theora", "lessons", "log")); !os.IsNotExist(err) {
			t.Errorf("pairs recorded before successful merge: %v", err)
		}
		if n == 1 {
			raised := append([]agent.Finding(nil), findings...)
			prior := []agent.PriorFinding{}
			for i := range raised {
				raised[i].Reraises = i + 1
				prior = append(prior, agent.PriorFinding{Finding: i + 1, Reason: "Still needs correction"})
			}
			return pairReview(raised, prior...), nil
		}
		return pairReview(findings), nil
	})
	f.done()
	if f.task("t1").Attempt != 2 {
		t.Fatal("fixture did not fail the first attempt")
	}
	reviews := runsAt(f.runs("t1"), "review")
	implements := runsAt(f.runs("t1"), "implement")
	id := fmt.Sprintf("L%d.0", reviews[2].ID)
	wantLog := id + "\n" + fmt.Sprintf("L%d.1\n", reviews[2].ID)
	if got := lessonFile(t, f, "log"); got != wantLog {
		t.Fatalf("log = %q", got)
	}
	text := lessonFile(t, f, "g1.pairs.md")
	requireText(t, text, "## "+id, "- task: g1/t1 attempt 2", "- file: t1.txt:7", "- finding: Accepted correction", "- why: Actual failing behavior", "- fix: Changed behavior and added a test", fmt.Sprintf("- fixed_in: run %d", implements[3].ID))
	if strings.Contains(text, "Rejected correction") || strings.Contains(text, fmt.Sprintf("L%d.", reviews[0].ID)) || strings.Count(text, "## L") != 2 {
		t.Fatal(text)
	}
	requireText(t, text, "- finding: "+strings.Repeat("가", 300)+"\n", "- why: "+strings.Repeat("나", 1200)+"\n", "- fix: "+strings.Repeat("다", 1200)+"\n")
	// An interrupted merge may re-enter the already-applied branch path.
	a := &attemptState{task: f.task("t1")}
	f.e.recordLessons(f.ctx, a)
	if lessonFile(t, f, "log") != wantLog || lessonFile(t, f, "g1.pairs.md") != text {
		t.Fatal("duplicate lesson")
	}
}

func TestE2ELandFixFindingBecomesLesson(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	findings := []agent.Finding{{Severity: "blocking", File: "t1.txt", Line: 3, Summary: "Landing failure", Reason: "Goal behavior needs correction"}, {Severity: "blocking", File: "extra.txt", Summary: "Bad landing finding", Reason: "Not required"}}
	f.provider.set("/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return pairReview(findings), nil
		}
		return passReview(1, 2), nil
	})
	f.provider.set("fix-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, requestText(req), "# Findings", "Landing failure", "Bad landing finding")
		return pairSubmit("t1.txt", "landing fixed\n", []agent.Disposition{{Finding: 1, Action: "fixed", Reason: "Corrected goal behavior"}, {Finding: 2, Action: "rejected", Reason: "Not required"}}), nil
	})
	enableRelease(f)
	land := landOnce(f)
	if releaseValue(t, land).AddedTask != "fix-1" {
		t.Fatal(land.Result)
	}
	f.done()
	id := fmt.Sprintf("L%d.0", land.ID)
	if lessonFile(t, f, "log") != id+"\n" {
		t.Fatal("land lesson missing from log")
	}
	text := lessonFile(t, f, "g1.pairs.md")
	implement := runsAt(f.runs("fix-1"), "implement")[0]
	requireText(t, text, "## "+id, "- task: g1/fix-1 attempt 1", "- file: t1.txt:3", "- finding: Landing failure", "- why: Goal behavior needs correction", "- fix: Corrected goal behavior", fmt.Sprintf("- fixed_in: run %d", implement.ID))
	if strings.Contains(text, "Bad landing finding") || strings.Count(text, "## L") != 1 {
		t.Fatal(text)
	}
}

func TestE2ELessonsGivenByTouches(t *testing.T) {
	t.Parallel()
	tasks := oneTask()
	tasks[0].Touches = []string{`.\Core\engine\`}
	f := newFixture(t, tasks, nil)
	f.write(".theora/lessons/digest.md", "<!-- theora-lessons through=42 -->\n# Lessons\nLocal digest marker\n")
	block := func(id, file string) string {
		return fmt.Sprintf("## %s\n- task: earlier/task attempt 1\n- file: %s:1\n- finding: %s\n- why: %s\n- fix: %s\n- fixed_in: run 1\n\n", id, file, strings.Repeat("가", 300), strings.Repeat("나", 1200), strings.Repeat("다", 1200))
	}
	// Recording order, not run IDs, determines recency. Include another Goal.
	f.write(".theora/lessons/earlier.pairs.md", block("L999.0", "core/engine/t1.go")+block("L8.0", "core/engine/t2.go"))
	f.write(".theora/lessons/another.pairs.md", block("L1.0", "CORE/engine/t3.go")+block("L2.0", "core/agent/t4.go"))
	f.write(".theora/lessons/log", "L999.0\nL8.0\nL1.0\nL2.0\n")
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		requireText(t, req.Instructions, "# Lessons\nLocal digest marker", "# Lessons from the same files", "## L1.0", "## L8.0")
		if strings.Contains(req.Instructions, "L999.0") || strings.Contains(req.Instructions, "L2.0") {
			t.Error("out-of-budget or unrelated pair selected")
		}
		_, text, _ := strings.Cut(req.Instructions, "# Lessons from the same files\n\n")
		if utf8.RuneCountInString(text) > lessonsPairsMaxRunes {
			t.Error("pair budget exceeded")
		}
		if strings.Index(text, "L1.0") > strings.Index(text, "L8.0") {
			t.Error("not in recording order")
		}
		if n == 0 {
			f.write(".theora/lessons/digest.md", "<!-- theora-lessons through=43 -->\n# Lessons\nChanged digest\n")
			f.write(".theora/lessons/log", "L999.0\nL8.0\nL1.0\nL2.0\nL999.0\n")
			return writeSubmit("t1.txt", "first\n"), nil
		}
		return pairSubmit("t1.txt", "fixed\n", []agent.Disposition{{Finding: 1, Action: "fixed", Reason: "Checked"}}), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		return passReview(1), nil
	})
	f.done()
	prepare := runsAt(f.runs("t1"), "prepare")[0]
	events, err := f.db.Events(f.ctx, prepare.ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, event := range events {
		var note lessonsNote
		if event.Kind != "note" || json.Unmarshal([]byte(event.Payload), &note) != nil || note.Given == nil {
			continue
		}
		found = true
		if note.Given.Digest != "42" || strings.Join(note.Given.Pairs, ",") != "L1.0,L8.0" {
			t.Fatalf("given = %+v", note.Given)
		}
		// Reconstruct through the same packet path used at engine reset.
		a := &attemptState{task: f.task("t1"), base: f.base}
		if err := New(f.deps).taskPacket(f.ctx, a); err != nil {
			t.Fatal(err)
		}
		if a.lessons != note.Text {
			t.Fatal("reset changed the prepare selection")
		}
	}
	if !found || f.provider.count("t1/implementer") != 2 {
		t.Fatal("prepare note or second round absent")
	}
}

func TestLessonWriteFailureDoesNotUndoMerge(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	if err := os.MkdirAll(filepath.Join(f.dir, ".theora", "lessons", "g1.pairs.md"), 0700); err != nil {
		t.Fatal(err)
	}
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "first\n"), nil
		}
		return pairSubmit("t1.txt", "fixed\n", []agent.Disposition{{Finding: 1, Action: "fixed", Reason: "Fixed the finding"}}), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		return passReview(1), nil
	})
	f.done()
	if f.task("t1").MergedCommit != f.gitCmd("rev-parse", "fixture/main") {
		t.Fatal("merge lost on lesson write failure")
	}
	requireText(t, f.log.String(), `"level":"WARN"`, `"msg":"lesson recording failed"`, `"task":"g1/t1"`, `"stage":"merge"`)
}

func TestE2ELessonsReadFromLocalDigest(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.base = commitLessons(f, lessonsAtPrepare, "Old committed lessons")
	f.gitCmd("push", "fixture", "main")
	f.write(".theora/lessons/digest.md", "<!-- theora-lessons through=0 -->\n# Lessons\nOnly local lessons\n")
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if !strings.HasSuffix(req.Instructions, "# Lessons\nOnly local lessons") || strings.Contains(req.Instructions, "prepare base marker") || strings.Contains(req.Instructions, "through=") {
			t.Error("did not consume only the local digest body")
		}
		return writeSubmit("t1.txt", "done\n"), nil
	})
	f.done()
}
