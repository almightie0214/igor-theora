package engine

import (
	"context"
	"fmt"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
)

func caseRetroGoalsReads(t *testing.T) {
	var baseline map[string]int64
	for _, count := range []int{1, 10} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFixture(t, []graph.Task{{ID: "t1"}, {ID: "t2"}, {ID: "live"}}, []graph.Edge{{From: "t1", To: "t2"}}, "goals", "tasks")
				for i := 2; i <= count; i++ {
					id := fmt.Sprintf("g%d", i)
					tasks := []graph.Task{{GoalID: id, ID: "t1", Status: graph.ReadyStatus}, {GoalID: id, ID: "t2", Status: graph.Pending}}
					if err := f.db.AddGoal(f.ctx, graph.Goal{ID: id, Title: id}, tasks, []graph.Edge{{GoalID: id, From: "t1", To: "t2"}}); err != nil {
						t.Fatal(err)
					}
				}
				f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
				f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
				f.transition("t1", graph.Event{Kind: graph.AttemptMerged, Commit: "done"})
				f.transition("live", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
				f.transition("live", graph.Event{Kind: graph.AttemptStarted})
				if _, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "live", Attempt: 1, Stage: "implement", StartedAt: f.clock.Now()}); err != nil {
					t.Fatal(err)
				}
				snapshot := installReadCounters(t, f, "goals", "tasks")
				// Calibrate the device: separate reads must not collapse to one.
				for range count {
					if _, err := f.db.Goals(f.ctx); err != nil {
						t.Fatal(err)
					}
				}
				if got := snapshot()["goals"]; got != int64(count) {
					t.Fatalf("counter = %d, want %d", got, count)
				}
				text, err := f.e.retroGoals(f.ctx)
				if err != nil {
					t.Fatal(err)
				}
				requireText(t, text, "- g1: Fixture")
				if got := strings.Count(text, "- "); got != count {
					t.Fatalf("Goal lines = %d, want %d: %s", got, count, text)
				}
				reads := snapshot()
				if count == 1 {
					baseline = reads
				}
				if !reflect.DeepEqual(reads, baseline) || reads["goals"] != 1 || reads["tasks"] != 1 {
					t.Fatalf("reads = %v, baseline = %v", reads, baseline)
				}
			})
		})
	}
}

func caseRetroWritesCardFiles(t *testing.T) { synctest.Test(t, bubblecaseRetroWritesCardFiles) }

func bubblecaseRetroWritesCardFiles(t *testing.T) {

	f := newRetro(t)
	card := agent.Card{Title: "대기 줄이기", Problem: "대기가 0분이다", Improvement: "대기를 보인다", Effect: "분을 줄인다", Evidence: []agent.Evidence{{Metric: "tasks_done", Value: 0}}, Proposal: "Task 초안과 테스트"}
	f.provider.set("retro/retro", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if req.Model != f.deps.Roles.Retro.Model || !strings.HasSuffix(req.CacheKey, "/retro") || !strings.Contains(req.Instructions, "Inspect operational records and submit grounded cards.") {
			t.Error("retro did not use its model, role and cards contract")
		}
		if len(req.Tools) != 4 || req.Tools[3].Name != "submit_cards" {
			t.Error("retro tools changed", req.Tools)
		}
		requireText(t, requestText(req), "- g1: Fixture")
		return response(toolCall("submit_cards", agent.Cards{Cards: []agent.Card{card}})), nil
	})
	f.tick()
	waitRetro(t, f)
	run := retroRuns(t, f)[0]
	if run.Status != "succeeded" {
		t.Fatalf("run %+v", run)
	}
	heads, err := f.e.readRetroCards()
	if err != nil || len(heads) != 1 || heads[0].Title != card.Title {
		t.Fatalf("heads %+v %v", heads, err)
	}
	path := filepath.Join(f.e.retroDir(), "cards", heads[0].ID+".md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	assertRetroCardText(t, string(data))

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	fresh := New(f.e.deps)
	if err := fresh.resetRetro(f.ctx); err != nil {
		t.Fatal(err)
	}
	recreated, err := os.ReadFile(path)
	if err != nil || string(recreated) != string(data) {
		t.Fatalf("publication %v", err)
	}
	changed := strings.Replace(string(data), "status: open", "status: dropped", 1)
	if err := os.WriteFile(path, []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
	if err := fresh.resetRetro(f.ctx); err != nil {
		t.Fatal(err)
	}
	unchanged, _ := os.ReadFile(path)
	if string(unchanged) != changed {
		t.Fatal("reset overwrote card decision")
	}
	assertRetroInvalidFiles(t, f, fresh)
}

func assertRetroInvalidFiles(t *testing.T, f *fixture, fresh *Engine) {
	f.write(".theora/retro/cards/R999.1.md", strings.Repeat("x", (64<<10)+1))
	f.write(".theora/retro/cards/R999.2.md", "status: open\n---\n# invalid")
	heads, err := fresh.readRetroCards()
	if err != nil || len(heads) != 1 || strings.Count(f.log.String(), "ignore invalid retro card") != 2 {
		t.Fatalf("invalid files %+v %v logs %s", heads, err, f.log.String())
	}
}

func newRetro(t *testing.T) *fixture {
	f := newFixture(t, oneTask(), nil)
	f.deps.Roles.Retro = Role{Provider: "codex", Model: "retro", ContextTokens: 166667}
	f.deps.Retro = config.Retro{Every: "1d", At: "09:00"}
	f.e = New(f.deps)
	f.e.reset = true
	f.transition("t1", graph.Event{Kind: graph.Close, Reason: "retro fixture"})
	f.write(".theora/roles/retro/agent.md", strings.Repeat("Inspect operational records and submit grounded cards. ", 100))
	f.provider.set("retro/retro", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return response(toolCall("submit_cards", map[string]any{"cards": []agent.Card{}})), nil
	})
	return f
}

func retroRuns(t *testing.T, f *fixture) []store.Run {
	runs, err := f.db.Runs(f.ctx, retroRef(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return runs
}

func waitRetro(t *testing.T, f *fixture) {
	f.until(func() bool {
		runs := retroRuns(t, f)
		return len(runs) > 0 && runs[len(runs)-1].Status != "running" && f.e.retro == nil
	})
}

func assertRetroCardText(t *testing.T, data string) {
	for _, text := range []string{"status: open\nissue: 0\nsynced:\nnotified:\ngoal:\nreason:\n---\n# ", "**문제.** ", "**개선.** ", "**효과.** ", "- tasks_done = 0.00 (runs [])", "## 제안\nTask 초안과 테스트"} {
		if !strings.Contains(data, text) {
			t.Fatalf("missing %q: %s", text, data)
		}
	}
}
