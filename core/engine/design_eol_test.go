package engine

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func designGoalJSON(t *testing.T, design string) []byte {
	data, err := json.Marshal(map[string]any{"id": "g2", "title": "Design", "spec": "Implement design", "design": design,
		"tasks": []any{map[string]any{"id": "t2", "title": "Task", "spec": "Implement task", "touches": []string{"t2.txt"}}}})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestE2ECRLFDesignRegistrationAndUpdateLand(t *testing.T) {
	t.Parallel()
	for _, update := range []bool{false, true} {
		name := "registration"
		if update {
			name = "update"
		}
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, nil, nil)
			f.gitCmd("config", "core.autocrlf", "true")
			goal, tasks, edges, err := graph.ParseGoalSpec(designGoalJSON(t, "Design A\r\n"))
			if err != nil {
				t.Fatal(err)
			}
			goal.Issue = 9
			if err := f.db.AddGoal(f.ctx, goal, tasks, edges); err != nil {
				t.Fatal(err)
			}
			ref := graph.TaskRef{GoalID: "g2", ID: "t2"}
			f.until(func() bool {
				task, err := f.db.Task(f.ctx, ref)
				return err == nil && task.Status == graph.Done && len(f.e.active) == 0
			})
			head := f.gitCmd("rev-parse", "goal/g2")
			design := "Design A\r\n"
			if update {
				design = "Design B\r\n"
				if _, err := f.db.UpdateGoal(f.ctx, designGoalJSON(t, design), "human"); err != nil {
					t.Fatal(err)
				}
				f.tick()
				next := f.gitCmd("rev-parse", "goal/g2")
				if next == head || f.gitCmd("rev-parse", next+"^") != head {
					t.Fatal("update did not create a design commit")
				}
				head = next
			}
			f.tick()
			if f.gitCmd("rev-parse", "goal/g2") != head {
				t.Fatal("unchanged CRLF card created another commit")
			}
			data, err := f.git.FileAt(f.ctx, head, "docs/design/g2.md")
			if err != nil || string(data) != strings.ReplaceAll(design, "\r\n", "\n") {
				t.Fatal("design blob is not LF", string(data), err)
			}
			checkCRLFLanding(t, f, head, design)
		})
	}
}

func checkCRLFLanding(t *testing.T, f *fixture, head, design string) {
	enableRelease(f)
	var runs []store.Run
	f.until(func() bool {
		all, err := f.db.Runs(f.ctx, graph.TaskRef{GoalID: "g2", ID: "t2"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		runs = runsAt(all, "land")
		return len(runs) > 0 && runs[0].Status != "running"
	})
	f.waitJobs()
	card, err := f.db.Goal(f.ctx, "g2")
	if err != nil || len(runs) != 1 || runs[0].Status != "succeeded" || card.LandedCommit != head || card.Design != design {
		t.Fatal("CRLF card did not land on its first run with its original snapshot", card, runs, err)
	}
	if f.gitCmd("rev-parse", "main:docs/design/g2.md") != f.gitCmd("--git-dir="+f.fixtureRemote, "rev-parse", "main:docs/design/g2.md") {
		t.Fatal("remote main has a different design blob")
	}
}

func TestE2EDesignEOLUpdateDuringAcceptedPush(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.gitCmd("config", "core.autocrlf", "true")
	updateDesign(t, f, "Design A\r\n")
	prepareRelease(f)
	head := f.gitCmd("rev-parse", "goal/g1")
	h := enableRelease(f)
	f.e.deps.Hosting = closedDesignHosting{testHosting: h, head: head}
	f.e.deps.Git = &changedDesignPushGit{Git: f.git, change: func() { updateDesign(t, f, "Design A\n") }}
	first := waitRelease(f, 1)
	if first.Status != "interrupted" || releaseValue(t, first).MergedCommit != "" {
		t.Fatal("landing ignored a changed original Store snapshot", first)
	}
	second := waitRelease(f, 2)
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil || second.Status != "succeeded" || goal.LandedCommit != head || goal.Design != "Design A\n" || f.provider.count("/reviewer") != 2 {
		t.Fatal("line ending update did not revalidate and land the same Git head", goal, second, err)
	}
}
