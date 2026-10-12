package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestE2ELessonGoalNamesDistinctFromDigest(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"digest", "digest-42"} {
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			checkLessonGoalName(t, id)
		})
	}
}

func checkLessonGoalName(t *testing.T, id string) {
	f := newFixture(t, oneTask(), nil)
	digest := "<!-- theora-lessons through=42 -->\n# Lessons\nCurrent digest marker\n"
	backup := "<!-- theora-lessons through=0 -->\n# Lessons\nPrevious digest marker\n"
	f.write(".theora/lessons/digest.md", digest)
	f.write(".theora/lessons/digest-42.md", backup)
	// Exercise registration through the public Goal grammar, not just a slug
	// inserted directly into a Task row.
	data := fmt.Sprintf(`{"id":%q,"title":"Pair source","spec":"Correct findings","tasks":[{"id":"source","title":"Source","spec":"Implement source","touches":["."]}]}`, id)
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	goal.Issue = 9
	if err := f.db.AddGoal(f.ctx, goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	findings := []agent.Finding{}
	dispositions := []agent.Disposition{}
	for i, file := range []string{"owned/first.go", "owned/second.go", "owned/third.go", "other/file.go"} {
		findings = append(findings, agent.Finding{Severity: "blocking", File: file, Line: 1, Summary: strings.Repeat("가", 300), Reason: strings.Repeat("나", 1200)})
		dispositions = append(dispositions, agent.Disposition{Finding: i + 1, Action: "fixed", Reason: strings.Repeat("다", 1200)})
	}
	f.provider.set("source/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("source.txt", "first\n"), nil
		}
		return pairSubmit("source.txt", "fixed\n", dispositions), nil
	})
	f.provider.set("source/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return pairReview(findings), nil
		}
		return passPacketReview(req), nil
	})
	f.until(func() bool { return goalTask(t, f, id, "source").Status == graph.Done })
	runs, err := f.db.Runs(f.ctx, graph.TaskRef{GoalID: id, ID: "source"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	review := runsAt(runs, "review")[0]
	ids := []string{}
	for i := range findings {
		ids = append(ids, fmt.Sprintf("L%d.%d", review.ID, i))
	}
	if lessonFile(t, f, "log") != strings.Join(ids, "\n")+"\n" {
		t.Fatal("log did not record every pair once")
	}
	text := lessonFile(t, f, id+".pairs.md")
	requireText(t, text, "- task: "+id+"/source attempt 1", "- fixed_in: run ")
	for _, pairID := range ids {
		requireText(t, text, "## "+pairID+"\n")
	}
	if strings.Count(text, "## L") != 4 {
		t.Fatal("wrong pair count")
	}
	// Before the fix, the append changed digest.md or digest-42.md itself.
	if lessonFile(t, f, "digest.md") != digest || lessonFile(t, f, "digest-42.md") != backup {
		t.Fatal("pair append changed a digest file")
	}
	// A log entry alone must not make another Markdown file a pair source.
	f.write(".theora/lessons/notes.md", "## L999.0\n- file: owned/ignored.go:1\n- finding: Not a pair file\n\n")
	f.write(".theora/lessons/log", lessonFile(t, f, "log")+"L999.0\n")
	checkLessonNameConsumers(t, f, ids)
	if lessonFile(t, f, "digest.md") != digest || lessonFile(t, f, "digest-42.md") != backup {
		t.Fatal("pair selection changed a digest file")
	}
}

func checkLessonNameConsumers(t *testing.T, f *fixture, ids []string) {
	for _, input := range []struct{ id, touch string }{{"matched", "owned/"}, {"unrelated", "else/"}} {
		task := graph.Task{ID: input.id, GoalID: input.id, Title: input.id, Spec: "Consume lessons", Status: graph.ReadyStatus, Touches: []string{input.touch}}
		if err := f.db.AddGoal(f.ctx, graph.Goal{ID: input.id, Title: input.id, Spec: "Consume lessons", Issue: 9}, []graph.Task{task}, nil); err != nil {
			t.Fatal(err)
		}
	}
	f.provider.set("matched/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Instructions, "Current digest marker", "# Lessons from the same files", "## "+ids[2]+"\n", "## "+ids[1]+"\n")
		_, text, _ := strings.Cut(req.Instructions, "# Lessons from the same files\n\n")
		if utf8.RuneCountInString(text) > 8000 || strings.Contains(req.Instructions, ids[0]) || strings.Contains(req.Instructions, ids[3]) {
			t.Error("pair budget or touches filter not applied")
		}
		if strings.Count(text, "## L") != 2 || strings.Index(text, ids[2]) > strings.Index(text, ids[1]) {
			t.Error("wrong selection or recording order")
		}
		return writeSubmit("matched.txt", "done\n"), nil
	})
	f.provider.set("unrelated/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Instructions, "Current digest marker")
		if strings.Contains(req.Instructions, "# Lessons from the same files") {
			t.Error("unrelated Task received source pairs")
		}
		return writeSubmit("unrelated.txt", "done\n"), nil
	})
	f.until(func() bool {
		for _, id := range []string{"matched", "unrelated"} {
			task, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: id, ID: id})
			if err != nil || task.Status != graph.Done {
				return false
			}
		}
		return true
	})
	if f.provider.count("matched/implementer") != 1 || f.provider.count("unrelated/implementer") != 1 {
		t.Fatal("consumers did not run")
	}
	runs, err := f.db.Runs(f.ctx, graph.TaskRef{GoalID: "matched", ID: "matched"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	prepare := runsAt(runs, "prepare")[0]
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
		if note.Given.Digest != "42" || strings.Join(note.Given.Pairs, ",") != ids[2]+","+ids[1] {
			t.Fatalf("wrong prepare note: %+v", note.Given)
		}
	}
	if !found {
		t.Fatal("prepare note absent")
	}
}
