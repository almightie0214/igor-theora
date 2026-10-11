package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

const lessonsAtPrepare = "<!-- theora-lessons through=10.0 -->\n# Lessons\n\nChecklist from past reviews.\n\n## first_type (1)\n- When: prepare base marker\n- Don't: a\n- Fix: b\n\n## second_type (1)\n- When: tail line\n- Don't: c\n- Fix: d\n"

func lessonsBody(text string) string {
	_, body, _ := strings.Cut(text, "\n")
	return strings.TrimSpace(body)
}

func commitLessons(f *fixture, text, message string) string {
	f.write(lessonsFile, text)
	f.gitCmd("add", lessonsFile)
	f.gitCmd("commit", "-qm", message)
	return f.gitCmd("rev-parse", "HEAD")
}

// newLessonsMerge seeds a local digest at prepare and changes it during review.
// The committed file and merged base also change, but neither can replace the
// prepare selection in the merged tree gate round or after reset.
func newLessonsMerge(t *testing.T) (*fixture, *mergedCheck) {
	f, g := newMergedFix(t)
	f.write(".theora/lessons/digest.md", strings.Replace(lessonsAtPrepare, "10.0", "10", 1))
	f.base = commitLessons(f, lessonsAtPrepare, "Add lessons")
	f.gitCmd("push", "fixture", "main")
	f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			head := strings.Replace(lessonsAtPrepare, "prepare base marker", "integration head marker", 1)
			head = strings.Replace(head, "through=10.0", "through=11.0", 1)
			f.write(".theora/lessons/digest.md", strings.Replace(head, "11.0", "11", 1))
			commitLessons(f, head, "Advance lessons before merge")
			f.gitCmd("update-ref", "refs/heads/goal/g1", "HEAD")
		}
		return passReview(), nil
	})
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			worktree := strings.Replace(lessonsAtPrepare, "tail line", "worktree marker", 1)
			return response(toolCall("write_file", map[string]any{"path": "changed/file.go", "content": "candidate\n"}),
				toolCall("write_file", map[string]any{"path": lessonsFile, "content": worktree}),
				toolCall("submit", map[string]any{"summary": "Implement task", "tests_run": []string{"fixture gate"}})), nil
		}
		return submitMergedFix(), nil
	})
	return f, g
}

func TestLessonsReadFromBaseCommit(t *testing.T) {
	t.Parallel()
	want := lessonsBody(lessonsAtPrepare)
	t.Run("merged tree round", func(t *testing.T) {
		t.Parallel()
		f, g := newLessonsMerge(t)
		f.done()
		assertMergedFixDone(t, f, g)
		_, next := mergedFixRecord(t, f)
		if !strings.Contains(f.gitCmd("show", next.Base+":"+lessonsFile), "integration head marker") {
			t.Fatal("fixture did not change lessons on the new base")
		}
		implementer := 0
		for _, req := range f.provider.requests {
			if req.Model != "implementer" {
				if strings.Contains(req.Instructions, "# Lessons") {
					t.Errorf("%s received lessons", req.Model)
				}
				continue
			}
			implementer++
			if !strings.HasSuffix(req.Instructions, "\n\n"+want) || strings.Contains(req.Instructions, "theora-lessons") {
				t.Errorf("implementer request %d instructions tail: %q", implementer, req.Instructions[len(req.Instructions)-200:])
			}
		}
		if implementer != 2 {
			t.Fatalf("implementer requests = %d", implementer)
		}
	})
	t.Run("restart after merged tree gate", func(t *testing.T) {
		t.Parallel()
		f, _ := newLessonsMerge(t)
		seedMergedBoundary(t, f)
		f.e = New(f.deps)
		if err := f.e.Reset(f.ctx); err != nil {
			t.Fatal(err)
		}
		prior := f.e.continued[taskKey{"g1", "t1"}]
		_, next := mergedFixRecord(t, f)
		if prior == nil || prior.base != next.Base || prior.lessons != want {
			t.Fatalf("restart lost prepare lessons: %v", prior != nil && prior.lessons == want)
		}
	})
	t.Run("invalid or missing files", checkLessonsFiles)
}

// checkLessonsFiles reads local digest files in a temporary project.
func checkLessonsFiles(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	a := &attemptState{task: f.task("t1")}
	header := "<!-- theora-lessons through=12 -->\n"
	cases := []struct{ name, text, reason string }{
		{"missing", "", "digest read failed"},
		{"first line", "<!-- theora-lessons through=10.0 -->\n# Lessons\n", "first line"},
		{"no header", "# Lessons\n", "first line"},
		{"too long", header + strings.Repeat("가", lessonsMaxRunes-len(header)+1), "12000"},
		{"limit", header + strings.Repeat("가", lessonsMaxRunes-len(header)), ""},
	}
	for _, tc := range cases {
		commit := f.base
		if tc.name != "missing" {
			f.write(".theora/lessons/digest.md", tc.text)
		}
		before := len(f.log.String())
		got := f.e.readLessons(f.ctx, a, commit)
		logged := f.log.String()[before:]
		if tc.reason == "" {
			if logged != "" || (tc.name == "missing" && got != "") || (tc.name == "limit" && got != lessonsBody(tc.text)) {
				t.Errorf("%s: lessons %d runes, log %q", tc.name, len([]rune(got)), logged)
			}
			continue
		}
		if got != "" || !strings.Contains(logged, `"level":"WARN"`) || !strings.Contains(logged, `"task":"g1/t1"`) || !strings.Contains(logged, tc.reason) {
			t.Errorf("%s: lessons %q, log %q", tc.name, got, logged)
		}
	}
}
