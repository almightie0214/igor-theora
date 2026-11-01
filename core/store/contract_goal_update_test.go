package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestGoalUpdate(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"GoalUpdateChangesSpecs", checkGoalUpdateChangesSpecs},
		{"RelatedGoals", checkRelatedUpdate},
		{"GoalUpdateAddsPrerequisiteToOpenTask", checkGoalUpdateAddsPrerequisiteToOpenTask},
		{"GoalUpdateDropsPrerequisite", checkGoalUpdateDropsPrerequisite},
		{"GoalUpdateDropFailures", checkGoalUpdateDropFailures},
		{"GoalUpdateAddsTask", checkGoalUpdateAddsTask},
		{"GoalUpdateAddsGoalReview", checkGoalUpdateAddsGoalReview},
		{"TaskBriefAndAllowedUpdates", checkTaskBriefAndAllowedUpdates},
		{"TaskChecks", checkTaskChecks},
		{"SwitchOnMerge", checkSwitchOnMergeUpdate},
		{"GoalUpdateKeepsBriefWhenMissing", checkGoalUpdateKeepsBriefWhenMissing},
		{"GoalUpdateRollsBackWriteFailure", checkGoalUpdateRollsBackWriteFailure},
		{"GoalUpdateRecordsChangedBefore", checkGoalUpdateRecordsChangedBefore},
		{"GoalPatchKeepsOmittedFields", checkGoalPatchKeepsOmittedFields},
		{"GoalPatchKeepsStoredBrief", checkGoalPatchKeepsStoredBrief},
		{"GoalPatchRefusals", checkGoalPatchRefusals},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkSwitchOnMergeUpdate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "switch.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	ctx := context.Background()
	seedUpdateGoal(t, s)
	ref := graph.TaskRef{GoalID: "g", ID: "a"}
	run := actionRun(t, s, ref, "implement", "")
	for _, row := range []struct {
		name, fields string
		want         bool
		count        int
	}{
		{"set", `,"switch_on_merge":true`, true, 1},
		{"omit", `,"spec":"edited"`, true, 1},
		{"clear", `,"switch_on_merge":false`, false, 1},
		{"unchanged", `,"switch_on_merge":false`, false, 0},
	} {
		t.Run(row.name, func(t *testing.T) {
			count, err := s.UpdateGoal(ctx, []byte(`{"id":"g","update":[{"id":"a"`+row.fields+`}]}`), "human")
			if err != nil || count != row.count {
				t.Fatalf("update: %d %v; want %d", count, err, row.count)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			s, err = Open(path)
			if err != nil {
				t.Fatal(err)
			}
			assertTaskSwitch(t, s, ref, row.want)
		})
	}
	events, err := s.Events(ctx, run)
	if err != nil || len(events) != 3 {
		t.Fatalf("update notes: %+v %v", events, err)
	}
	var note struct {
		Action struct{ Before, Changed map[string]map[string]any } `json:"operator_action"`
	}
	if err := json.Unmarshal([]byte(events[2].Payload), &note); err != nil {
		t.Fatal(err)
	}
	if note.Action.Before["task"]["switch_on_merge"] != true || note.Action.Changed["task"]["switch_on_merge"] != false {
		t.Fatalf("switch note: %s", events[2].Payload)
	}
	count, err := s.UpdateGoal(ctx, []byte(`{"id":"g","add":[{"id":"c","title":"C","spec":"new","touches":["core/"],"switch_on_merge":true}]}`), "human")
	if err != nil || count != 2 {
		t.Fatalf("addition: %d %v", count, err)
	}
	assertTaskSwitch(t, s, graph.TaskRef{GoalID: "g", ID: "c"}, true)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "done"})
	before := goalUpdateSnapshot(t, s)
	if count, err := s.UpdateGoal(ctx, []byte(`{"id":"g","update":[{"id":"a","switch_on_merge":true}]}`), "human"); err == nil || count != 0 || before != goalUpdateSnapshot(t, s) {
		t.Fatalf("done switch changed: %d %v", count, err)
	}
}

func checkGoalUpdateChangesSpecs(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	ref := seedUpdateGoal(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	// prepare reads these values once; a database update must not mutate this attempt's snapshot, but the next packet's read must change.
	currentTask, err := s.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	currentGoals, err := s.Goals(ctx)
	if err != nil {
		t.Fatal(err)
	}
	data := `{"id":"g","goal":{"title":"new goal","spec":"new goal spec","summary":"new summary"},"update":[{"id":"a","title":"new first","spec":"new first spec"}]}`
	count, err := s.UpdateGoal(ctx, []byte(data), "human")
	if err != nil || count != 2 {
		t.Fatalf("update: count=%d err=%v", count, err)
	}
	nextTask, err := s.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	nextGoals, err := s.Goals(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("packet source snapshots", func(t *testing.T) {
		if currentTask.Spec != "first spec" || currentGoals[0].Spec != "goal spec" || nextTask.Spec != "new first spec" || nextGoals[0].Spec != "new goal spec" || nextTask.Title != "new first" || nextGoals[0].Title != "new goal" || currentGoals[0].Summary != "original summary" || nextGoals[0].Summary != "new summary" {
			t.Fatalf("packet source values: current=%+v %+v next=%+v %+v", currentTask, currentGoals, nextTask, nextGoals)
		}
		wantTask := currentTask
		wantTask.Title, wantTask.Spec = "new first", "new first spec"
		if !reflect.DeepEqual(wantTask, nextTask) {
			t.Fatalf("lifecycle or touches changed: before=%+v after=%+v", currentTask, nextTask)
		}
	})
	before := goalUpdateSnapshot(t, s)
	count, err = s.UpdateGoal(ctx, []byte(data), "human")
	if err != nil || count != 0 || before != goalUpdateSnapshot(t, s) {
		t.Fatalf("no-op update: count=%d err=%v", count, err)
	}
}

func checkGoalUpdateAddsPrerequisiteToOpenTask(t *testing.T) {
	for _, blocked := range []bool{false, true} {
		t.Run(fmt.Sprint(blocked), func(t *testing.T) {
			s := newStore(t)
			ctx := context.Background()
			a := seedUpdateGoal(t, s)
			b := graph.TaskRef{GoalID: "g", ID: "b"}
			if blocked {
				if _, err := s.CloseGoal(ctx, "g", "needs prior work", "human"); err != nil {
					t.Fatal(err)
				}
				if err := s.Reopen(ctx, a, "human"); err != nil {
					t.Fatal(err)
				}
			}
			before, err := s.Task(ctx, b)
			if err != nil {
				t.Fatal(err)
			}
			run := actionRun(t, s, b, "implement", "")
			data := `{"id":"g","update":[{"id":"b","add_deps":["p"]}],"add":[{"id":"p","title":"prior work","spec":"prior spec","touches":["core/store/"]}]}`
			count, err := s.UpdateGoal(ctx, []byte(data), "human")
			if err != nil || count != 3 {
				t.Fatalf("add prerequisite: count=%d err=%v", count, err)
			}
			after, err := s.Task(ctx, b)
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatalf("update changed lifecycle/reason: before=%+v after=%+v err=%v", before, after, err)
			}
			checkPrerequisiteAction(t, s, run, []string{"a"}, []string{"a", "p"})
			t.Run("unchanged", func(t *testing.T) {
				snapshot := goalUpdateSnapshot(t, s)
				if count, err := s.UpdateGoal(ctx, []byte(`{"id":"g","update":[{"id":"b","add_deps":["p"]}]}`), "human"); err != nil || count != 0 || snapshot != goalUpdateSnapshot(t, s) {
					t.Fatalf("prerequisite no-op: count=%d err=%v", count, err)
				}
			})
			moveTask(t, s, a, graph.Event{Kind: graph.AttemptStarted})
			moveTask(t, s, a, graph.Event{Kind: graph.AttemptMerged, Commit: "a-commit"})
			if blocked {
				if err := s.Reopen(ctx, b, "human"); err != nil {
					t.Fatal(err)
				}
				pending, err := s.Task(ctx, b)
				if err != nil || pending.Status != graph.Pending || pending.BlockedReason != "" {
					t.Fatalf("retry must wait: %+v %v", pending, err)
				}
			}
			checkPrerequisiteReady(t, s, b, false)
			p := graph.TaskRef{GoalID: "g", ID: "p"}
			moveTask(t, s, p, graph.Event{Kind: graph.AttemptStarted})
			moveTask(t, s, p, graph.Event{Kind: graph.AttemptMerged, Commit: "p-commit"})
			checkPrerequisiteReady(t, s, b, true)
		})
	}
}

func checkGoalUpdateAddsTask(t *testing.T) {
	for _, includeEdge := range []bool{false, true} {
		t.Run(fmt.Sprint(includeEdge), func(t *testing.T) {
			s := newStore(t)
			ctx := context.Background()
			base := strings.ReplaceAll(updateOriginal, `"spec":"first spec"`, `"spec":"first spec","allowed":["core/","cmd/theora/"]`)
			base = strings.ReplaceAll(base, `"spec":"second spec"`, `"spec":"second spec","allowed":["core/"]`)
			seedTaskAddition(t, s, base)
			review, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "goal-review"})
			if err != nil {
				t.Fatal(err)
			}
			// Omitted allowed on old Tasks keeps stored values; the review's stale file scope is ignored on this addition.
			data := `{"id":"g","add":[` + updateAdded + `]}`
			if includeEdge {
				data = `{"id":"g","add":[` + updateAdded + `],"update":[{"id":"goal-review","touches":["core/store/"]}]}`
			}
			count, err := s.UpdateGoal(ctx, []byte(data), "human")
			if err != nil || count != 2 {
				t.Fatalf("addition: count=%d err=%v", count, err)
			}
			checkAddedTask(t, s, review.Seq+1)
			checkAddedReviewEdges(t, s, "a", "b", "c")
			checkAdditionReady(t, s)
		})
	}
}

func checkGoalUpdateAddsGoalReview(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s := newStore(t)
	addGoalText(t, s, `{"id":"g","title":"G","spec":"s","tasks":[{"id":"a","title":"A","spec":"t","touches":["core/"]}]}`)
	if _, err := s.Task(context.Background(), graph.TaskRef{GoalID: "g", ID: "goal-review"}); err == nil {
		t.Fatal("a single-Task Goal must not carry a goal-review Task")
	}
	// extendGoalReview creates the first goal-review, so this is where its title is fixed.
	if count, err := s.UpdateGoal(context.Background(), []byte(`{"id":"g","add":[{"id":"b","title":"B","spec":"t","touches":["core/"]}]}`), "human"); err != nil || count != 2 {
		t.Fatalf("addition: %d %v", count, err)
	}
	review, err := s.Task(context.Background(), graph.TaskRef{GoalID: "g", ID: "goal-review"})
	if err != nil || review.Title != "Goal 최종 검토" {
		t.Fatalf("new goal-review title = %q, %v", review.Title, err)
	}
}

func checkTaskBriefAndAllowedUpdates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	ctx := context.Background()
	first := `{"why":"왜","what":"무엇","how":"어떻게"}`
	next := `{"why":"다른 이유","what":"무엇","how":"어떻게"}`
	input := func(fields string) []byte {
		return []byte(`{"id":"g","title":"G","spec":"goal","tasks":[{"id":"a","title":"A","spec":"task","touches":["core/"]` + fields + `}]}`)
	}
	goal, tasks, edges, err := graph.ParseGoalSpec(input(`,"brief":` + first + `,"allowed":["core/"]`))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(ctx, goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	assertTaskBriefPaths(t, s, first, []string{"core/"})
	cases := []struct {
		name, fields, brief, rule string
		allowed                   []string
		count                     int
	}{
		{"omit both", "", first, "", []string{"core/"}, 0},
		{"brief only", `,"brief":` + next, next, "", []string{"core/"}, 1},
		{"allowed only", `,"allowed":["core/","docs/"]`, next, "", []string{"core/", "docs/"}, 1},
		{"invalid allowed", `,"brief":` + first + `,"allowed":["docs/"]`, next, "touches_outside_allowed", []string{"core/", "docs/"}, 0},
		{"invalid brief", `,"brief":{"why":"why","what":"what"},"allowed":[]`, next, "brief", []string{"core/", "docs/"}, 0},
		{"clear brief", `,"brief":null`, "", "", []string{"core/", "docs/"}, 1},
		{"clear allowed", `,"allowed":[]`, "", "", nil, 1},
		{"set both", `,"brief":` + first + `,"allowed":["core/"]`, first, "", []string{"core/"}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			count, err := s.UpdateGoal(ctx, []byte(`{"id":"g","update":[{"id":"a"`+tc.fields+`}]}`), "human")
			if tc.rule != "" {
				var se *graph.SpecError
				if !errors.As(err, &se) || se.Rule != tc.rule {
					t.Fatalf("error = %v; want %s", err, tc.rule)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if count != tc.count {
				t.Fatalf("count = %d; want %d", count, tc.count)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			s, err = Open(path)
			if err != nil {
				t.Fatal(err)
			}
			assertTaskBriefPaths(t, s, tc.brief, tc.allowed)
		})
	}
	data := `{"id":"g","update":[{"id":"a","spec":"new spec","touches":["core/"]}]}`
	if count, err := s.UpdateGoal(ctx, []byte(data), "human"); err != nil || count != 1 {
		t.Fatalf("spec edit: count=%d err=%v", count, err)
	}
	assertTaskBriefPaths(t, s, first, []string{"core/"})
	ref := graph.TaskRef{GoalID: "g", ID: "a"}
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "commit"})
	if _, err := s.UpdateGoal(ctx, []byte(strings.Replace(data, `"touches":["core/"]`, `"touches":["core/"],"brief":null,"allowed":[]`, 1)), "human"); err == nil {
		t.Fatal("done task edit accepted")
	}
	assertTaskBriefPaths(t, s, first, []string{"core/"})
}

func checkGoalUpdateKeepsBriefWhenMissing(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "db.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	first := `{"why":"왜","what":"무엇","how":"어떻게"}`
	next := `{"why":"다른 이유","what":"무엇","how":"어떻게"}`
	addBriefGoal(t, s, first)
	cases := []struct {
		brief, want string
		count       int
	}{
		{"", first, 0}, {next, next, 1}, {next, next, 0}, {"null", "", 1}, {"", "", 0}, {first, first, 1},
	}
	for _, tc := range cases {
		count, err := s.UpdateGoal(context.Background(), briefPatchJSON(tc.brief), "human")
		if err != nil || count != tc.count {
			t.Fatalf("update %s: count=%d, %v", tc.brief, count, err)
		}
		assertTaskBrief(t, s, tc.want)
	}
	data := []byte(`{"id":"g","update":[{"id":"a","title":"changed","spec":"new spec"}]}`)
	if count, err := s.UpdateGoal(context.Background(), data, "human"); err != nil || count != 1 {
		t.Fatalf("title update: %d %v", count, err)
	}
	assertTaskBrief(t, s, first)
	if _, err := s.UpdateGoal(context.Background(), briefPatchJSON(`{"why":"why","what":"what"}`), "human"); err == nil {
		t.Fatal("invalid brief accepted")
	}
	assertTaskBrief(t, s, first)
}

func checkGoalUpdateRollsBackWriteFailure(t *testing.T) {
	s := newStore(t)
	seedUpdateGoal(t, s)
	if _, err := s.db.Exec(`CREATE TRIGGER fail_task_update BEFORE UPDATE OF spec ON tasks WHEN NEW.id='b' BEGIN SELECT RAISE(ABORT,'write failed'); END`); err != nil {
		t.Fatal(err)
	}
	before := goalUpdateSnapshot(t, s)
	data := `{"id":"g","goal":{"spec":"new goal spec"},"update":[{"id":"a","spec":"new first spec"},{"id":"b","spec":"new second spec"}]}`
	count, err := s.UpdateGoal(context.Background(), []byte(data), "human")
	if err == nil || count != 0 || before != goalUpdateSnapshot(t, s) {
		t.Fatalf("write failure partially applied: count=%d err=%v", count, err)
	}
}

func checkGoalUpdateRecordsChangedBefore(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	design := "# design\nfirst line\nsecond line\n"
	data := strings.Replace(updateOriginal, `"summary":"original summary",`, `"summary":"original summary","design":"# design\nfirst line\nsecond line\n",`, 1)
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(ctx, goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	run := actionRun(t, s, graph.TaskRef{GoalID: "g", ID: "a"}, "implement", "")
	edited := `{"id":"g","goal":{"design":"# design\nchanged line\nsecond line\n"},"update":[{"id":"a","spec":"changed first spec"}]}`
	if count, err := s.UpdateGoal(ctx, []byte(edited), "human"); err != nil || count != 2 {
		t.Fatalf("update: count=%d err=%v", count, err)
	}
	events, err := s.Events(ctx, run)
	if err != nil || len(events) != 1 || events[0].Kind != "note" {
		t.Fatalf("update note: %+v %v", events, err)
	}
	var note struct {
		Action struct {
			By, Action string
			Changed    map[string]map[string]any
			Before     map[string]map[string]any
		} `json:"operator_action"`
	}
	if err := json.Unmarshal([]byte(events[0].Payload), &note); err != nil {
		t.Fatal(err)
	}
	if note.Action.Action != "update_goal" || note.Action.By != "human" {
		t.Fatalf("action: %s", events[0].Payload)
	}
	if note.Action.Changed["goal"]["design"] != strings.Replace(design, "first line", "changed line", 1) || note.Action.Changed["task"]["spec"] != "changed first spec" {
		t.Fatalf("changed must keep the new values: %s", events[0].Payload)
	}
	want := map[string]map[string]any{"goal": {"design": design}, "task": {"spec": "first spec"}}
	if !reflect.DeepEqual(note.Action.Before, want) {
		t.Fatalf("before = %v; want %v", note.Action.Before, want)
	}
}

func checkGoalPatchKeepsOmittedFields(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	brief := `{"why":"why","what":"what","how":"how"}`
	base := strings.Replace(updateOriginal, `"spec":"first spec"`, `"spec":"first spec","brief":`+brief, 1)
	base = strings.Replace(base, `"summary":"original summary"`, `"summary":"original summary","design":"saved design"`, 1)
	seedTaskAddition(t, s, base)
	before, err := s.Tasks(ctx, "g")
	if err != nil {
		t.Fatal(err)
	}
	count, err := s.UpdateGoal(ctx, []byte(`{"id":"g","update":[{"id":"a","allowed":["docs/"],"touches":["docs/new.go"]}]}`), "human")
	if err != nil || count != 1 {
		t.Fatalf("scope patch: %d %v", count, err)
	}
	after, err := s.Tasks(ctx, "g")
	if err != nil {
		t.Fatal(err)
	}
	before[0].Allowed, before[0].Touches = []string{"docs/"}, []string{"docs/new.go"}
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("omitted task fields changed: before=%+v after=%+v", before, after)
	}
	count, err = s.UpdateGoal(ctx, []byte(`{"id":"g","goal":{"summary":"changed"}}`), "human")
	goal, readErr := s.Goal(ctx, "g")
	if err != nil || count != 1 || readErr != nil || goal.Design != "saved design" || goal.Spec != "goal spec" || goal.Title != "goal" || goal.Summary != "changed" {
		t.Fatalf("goal patch: %d %+v %v %v", count, goal, err, readErr)
	}
	checkGoalPatchDoneNoop(t, s)
}

func checkGoalPatchKeepsStoredBrief(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	brief := `{ "why": "<table>", "what": "what", "how": "how" }`
	addGoalText(t, s, `{"id":"g","title":"G","summary":"first","spec":"goal","tasks":[
		{"id":"a","title":"A","spec":"task","touches":["core/"],"brief":`+brief+`},
		{"id":"b","title":"B","spec":"task","touches":["core/"],"brief":`+brief+`}]}`)
	ref := graph.TaskRef{GoalID: "g", ID: "a"}
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "done"})
	if count, err := s.UpdateGoal(ctx, []byte(`{"id":"g","goal":{"summary":"second"}}`), "human"); err != nil || count != 1 {
		t.Fatalf("goal edit with stored brief: %d %v", count, err)
	}
	if count, err := s.UpdateGoal(ctx, []byte(`{"id":"g","update":[{"id":"b","spec":"changed"}]}`), "human"); err != nil || count != 1 {
		t.Fatalf("task edit with stored brief: %d %v", count, err)
	}
	snapshot := goalUpdateSnapshot(t, s)
	if count, err := s.UpdateGoal(ctx, []byte(`{"id":"g","update":[{"id":"a","brief":`+brief+`}]}`), "human"); err != nil || count != 0 || snapshot != goalUpdateSnapshot(t, s) {
		t.Fatalf("identical done brief: %d %v", count, err)
	}
	for _, id := range []string{"a", "b"} {
		var stored string
		if err := s.db.QueryRow("SELECT brief FROM tasks WHERE goal_id='g' AND id=?", id).Scan(&stored); err != nil || stored != brief {
			t.Fatalf("stored brief %s = %q, %v", id, stored, err)
		}
	}
}

func checkGoalPatchDoneNoop(t *testing.T, s *Store) {
	ctx := context.Background()
	ref := graph.TaskRef{GoalID: "g", ID: "a"}
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "done"})
	snapshot := goalUpdateSnapshot(t, s)
	count, err := s.UpdateGoal(ctx, []byte(`{"id":"g","update":[{"id":"a","spec":"first spec"}]}`), "human")
	if err != nil || count != 0 || snapshot != goalUpdateSnapshot(t, s) {
		t.Fatalf("done no-op: %d %v", count, err)
	}
}

func checkGoalPatchRefusals(t *testing.T) {
	for _, tc := range []struct{ name, data, rule, path string }{
		{"existing", `{"add":[{"id":"a","title":"a","spec":"s","touches":["core/"]}]}`, "task_exists", "$.add[0].id"},
		{"unregistered", `{"update":[{"id":"absent","spec":"s"}]}`, "task_unregistered", "$.update[0].id"},
		{"duplicate update", `{"update":[{"id":"a"},{"id":"a"}]}`, "task_duplicate", "$.update[1].id"},
		{"duplicate add", `{"add":[{"id":"c","title":"c","spec":"s","touches":["core/"]},{"id":"c","title":"c","spec":"s","touches":["core/"]}]}`, "task_duplicate", "$.add[1].id"},
		{"duplicate across", `{"add":[{"id":"c","title":"c","spec":"s","touches":["core/"]}],"update":[{"id":"c"}]}`, "task_duplicate", "$.update[0].id"},
		{"unknown top", `{"tasks":[]}`, "unknown_key", "$.tasks"},
		{"unknown goal", `{"goal":{"other":"s"}}`, "unknown_key", "$.goal.other"},
		{"unknown update", `{"update":[{"id":"a","deps":[]}]}`, "unknown_key", "$.update[0].deps"},
		{"unknown add", `{"add":[{"id":"c","other":1}]}`, "unknown_key", "$.add[0].other"},
		{"empty touches", `{"update":[{"id":"a","touches":[]}]}`, "touches_required", "$.update[0].touches"},
		{"scope containment", `{"update":[{"id":"a","allowed":["docs/"]}]}`, "touches_outside_allowed", "$.update[0].touches[0]"},
		{"deps format", `{"update":[{"id":"b","add_deps":["g/a"]}]}`, "deps_format", "$.update[0].add_deps[0]"},
		{"drop format", `{"update":[{"id":"b","drop_deps":["g/a"]}]}`, "deps_format", "$.update[0].drop_deps[0]"},
		{"drop type", `{"update":[{"id":"b","drop_deps":"a"}]}`, "json_type", "$.update[0].drop_deps"},
		{"drop null", `{"update":[{"id":"b","drop_deps":null}]}`, "json_type", "$.update[0].drop_deps"},
		{"add drop overlap", `{"update":[{"id":"b","add_deps":["a"],"drop_deps":["a"]}]}`, "deps_format", "$.update[0].drop_deps[0]"},
		{"deps state", `{"add":[{"id":"c","title":"c","spec":"s","touches":["core/"]}],"update":[{"id":"a","add_deps":["c"]}]}`, "deps_changed", "$.update[0].add_deps"},
		{"review deps", `{"update":[{"id":"goal-review","add_deps":["other/t"]}]}`, "deps_changed", "$.update[0].add_deps"},
		{"missing cross", `{"update":[{"id":"b","add_deps":["other/t"]}]}`, "missing_dependency", "$.update[0].add_deps[0]"},
		{"missing local", `{"update":[{"id":"b","add_deps":["absent"]}]}`, "missing_dependency", "$.update[0].add_deps[0]"},
		{"mixed dep position", `{"update":[{"id":"b","add_deps":["a","absent"]}]}`, "missing_dependency", "$.update[0].add_deps[1]"},
		{"mixed cross position", `{"update":[{"id":"b","add_deps":["a","other/t"]}]}`, "missing_dependency", "$.update[0].add_deps[1]"},
		{"added cycle", `{"add":[{"id":"c","title":"c","spec":"s","touches":["core/"],"deps":["d"]},{"id":"d","title":"d","spec":"s","touches":["core/"],"deps":["c"]}]}`, "cycle", "$.add[0].deps"},
		{"stored cycle", `{"add":[{"id":"c","title":"c","spec":"s","touches":["core/"],"deps":["b"]}],"update":[{"id":"b","add_deps":["c"]}]}`, "cycle", "$.update[0].add_deps"},
		{"done", `{"update":[{"id":"a","spec":"different"}]}`, "done_task_changed", "$.update[0]"},
		{"review started", `{"add":[{"id":"c","title":"c","spec":"s","touches":["core/"]}]}`, "review_started", "$.add"},
		{"design fixed", `{"goal":{"design":"different"}}`, "design_fixed", "$.goal.design"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			ref := seedUpdateGoal(t, s)
			if tc.name == "done" {
				moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
				moveTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "done"})
			}
			if tc.name == "review started" || tc.name == "design fixed" {
				if _, err := s.db.Exec(`INSERT INTO runs(goal_id,task_id,attempt,round,stage,status,started_at)
					VALUES('g','goal-review',0,0,'goal_review','running','2026-01-01T00:00:00Z')`); err != nil {
					t.Fatal(err)
				}
			}
			if tc.name == "review deps" {
				addGoalText(t, s, `{"id":"other","title":"O","spec":"s","tasks":[{"id":"t","title":"T","spec":"s","touches":["core/"]}]}`)
			}
			before := goalUpdateSnapshot(t, s)
			data := `{"id":"g",` + strings.TrimPrefix(tc.data, "{")
			count, err := s.UpdateGoal(context.Background(), []byte(data), "human")
			var se *graph.SpecError
			if !errors.As(err, &se) || se.Rule != tc.rule || se.Path != tc.path || count != 0 || before != goalUpdateSnapshot(t, s) {
				t.Fatalf("refusal: %d %v; want %s at %s", count, err, tc.rule, tc.path)
			}
		})
	}
}

func checkAdditionReady(t *testing.T, s *Store) {
	if ids := additionReady(t, s); !reflect.DeepEqual(ids, []string{"a"}) {
		t.Fatalf("before dependencies: %v", ids)
	}
	ref := graph.TaskRef{GoalID: "g", ID: "a"}
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "a-commit"})
	if ids := additionReady(t, s); !reflect.DeepEqual(ids, []string{"b"}) {
		t.Fatalf("after first dependency: %v", ids)
	}
	ref.ID = "b"
	moveTask(t, s, ref, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "b-commit"})
	if ids := additionReady(t, s); !reflect.DeepEqual(ids, []string{"c"}) {
		t.Fatalf("new task must precede review: %v", ids)
	}
}

func additionReady(t *testing.T, s *Store) []string {
	tasks, err := s.Tasks(context.Background(), "g")
	if err != nil {
		t.Fatal(err)
	}
	edges, err := s.Edges(context.Background(), "g")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, ref := range graph.Ready(tasks, edges) {
		ids = append(ids, ref.ID)
	}
	return ids
}

func checkAddedReviewEdges(t *testing.T, s *Store, ids ...string) {
	edges, err := s.Edges(context.Background(), "g")
	if err != nil {
		t.Fatal(err)
	}
	var sources []string
	for _, edge := range edges {
		if edge.To == "goal-review" {
			sources = append(sources, edge.From)
		}
	}
	if !samePrefixes(sources, ids) {
		t.Fatalf("review dependencies: got=%v want=%v", sources, ids)
	}
}

func checkAddedTask(t *testing.T, s *Store, seq int) {
	ctx := context.Background()
	added, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "c"})
	if err != nil || added.Status != graph.Pending || added.Attempt != 0 || added.Seq != seq {
		t.Fatalf("new task: %+v %v", added, err)
	}
	review, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "goal-review"})
	if err != nil || !reflect.DeepEqual(review.Touches, []string{"cmd/theora/", "core/store/", "docs/new.go"}) || !reflect.DeepEqual(review.Allowed, []string{"cmd/theora/", "core/", "docs/new.go"}) {
		t.Fatalf("review scope: %+v %v", review, err)
	}
	var runs, notes int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM runs WHERE task_id='c'").Scan(&runs); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow("SELECT COUNT(*) FROM events").Scan(&notes); err != nil || runs != 0 || notes != 0 {
		t.Fatalf("new task action/run: runs=%d notes=%d err=%v", runs, notes, err)
	}
}

const updateAdded = `{"id":"c","title":"added","spec":"added spec","touches":["docs/new.go"],"allowed":["docs/new.go"],"deps":["b"]}`

func briefPatchJSON(brief string) []byte {
	field := ""
	if brief != "" {
		field = `,"brief":` + brief
	}
	return []byte(`{"id":"g","update":[{"id":"a"` + field + `}]}`)
}

func seedTaskAddition(t *testing.T, s *Store, data string) {
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
}

func checkPrerequisiteReady(t *testing.T, s *Store, ref graph.TaskRef, want bool) {
	ctx := context.Background()
	goals, err := s.Goals(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var tasks []graph.Task
	var edges []graph.Edge
	for _, goal := range goals {
		part, err := s.Tasks(ctx, goal.ID)
		if err != nil {
			t.Fatal(err)
		}
		tasks = append(tasks, part...)
		links, err := s.Edges(ctx, goal.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, edge := range links {
			if edge.GoalID == goal.ID {
				edges = append(edges, edge)
			}
		}
	}
	found := false
	for _, ready := range graph.Ready(tasks, edges) {
		if ready.GoalID == ref.GoalID && ready.ID == ref.ID {
			found = true
		}
	}
	if missing, err := dependenciesMissing(ctx, s.db, ref.GoalID, ref.ID); err != nil || !missing != want || found != want {
		t.Fatalf("%s/%s: dependencies missing=%v graph.Ready=%v want=%v err=%v", ref.GoalID, ref.ID, missing, found, want, err)
	}
}

func checkPrerequisiteAction(t *testing.T, s *Store, run int64, before, after []string) {
	events, err := s.Events(context.Background(), run)
	if err != nil || len(events) != 1 || events[0].Kind != "note" {
		t.Fatalf("prerequisite action: %+v %v", events, err)
	}
	var note struct {
		Action struct {
			By, Action string
			Changed    struct{ Task struct{ Deps []string } }
			Before     struct{ Task struct{ Deps []string } }
		} `json:"operator_action"`
	}
	if err := json.Unmarshal([]byte(events[0].Payload), &note); err != nil || note.Action.Action != "update_goal" || note.Action.By != "human" || note.Action.Changed.Task.Deps == nil || !samePrefixes(note.Action.Changed.Task.Deps, after) {
		t.Fatalf("changed.task.deps: %s %v", events[0].Payload, err)
	}
	if note.Action.Before.Task.Deps == nil || !samePrefixes(note.Action.Before.Task.Deps, before) {
		t.Fatalf("before.task.deps: %s; want %v", events[0].Payload, before)
	}
}

func assertTaskBrief(t *testing.T, s *Store, want string) {
	ctx := context.Background()
	task, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "a"})
	if err != nil || task.Brief != want {
		t.Fatalf("task brief = %q, %v; want %q", task.Brief, err, want)
	}
	var stored string
	if err := s.db.QueryRow("SELECT brief FROM tasks WHERE goal_id='g' AND id='a'").Scan(&stored); err != nil || stored != want {
		t.Fatalf("stored = %q, %v", stored, err)
	}
	tasks, err := s.Tasks(ctx, "g")
	if err != nil || len(tasks) != 1 || tasks[0].Brief != want {
		t.Fatalf("tasks = %+v, %v", tasks, err)
	}
	bySeq, err := s.TaskBySeq(ctx, task.Seq)
	if err != nil || bySeq.Brief != want {
		t.Fatalf("by seq = %+v, %v", bySeq, err)
	}
}

func checkTaskChecks(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	first := `[ ["go", "test", "./core/store", "<원문>&"] ]`
	next := `[ ["go", "test", "./core/graph"] ]`
	seedTaskAddition(t, s, strings.Replace(updateOriginal, `"spec":"first spec"`, `"spec":"first spec","checks":`+first, 1))
	ref := graph.TaskRef{GoalID: "g", ID: "a"}
	assertTaskChecks(t, s, ref, first)
	run := actionRun(t, s, ref, "implement", "")
	for _, tc := range []struct {
		name, fields, want string
		count              int
	}{
		{"omit", `,"spec":"edited"`, first, 1},
		{"set", `,"checks":` + next, next, 1},
		{"clear", `,"checks":[]`, "[]", 1},
		{"same empty", `,"checks":[]`, "[]", 0},
		{"set again", `,"checks":` + first, first, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			count, err := s.UpdateGoal(ctx, []byte(`{"id":"g","update":[{"id":"a"`+tc.fields+`}]}`), "human")
			if err != nil || count != tc.count {
				t.Fatalf("update: %d %v; want %d", count, err, tc.count)
			}
			assertTaskChecks(t, s, ref, tc.want)
		})
	}
	checkTaskChecksNote(t, s, run, first, next)
	before := goalUpdateSnapshot(t, s)
	if _, err := s.UpdateGoal(ctx, []byte(`{"id":"g","update":[{"id":"a","spec":"bad","checks":null}]}`), "human"); err == nil || before != goalUpdateSnapshot(t, s) {
		t.Fatalf("invalid checks partially applied: %v", err)
	}
	count, err := s.UpdateGoal(ctx, []byte(`{"id":"g","add":[{"id":"c","title":"C","spec":"new","touches":["core/"],"checks":`+next+`}]}`), "human")
	if err != nil || count != 2 {
		t.Fatalf("addition: %d %v", count, err)
	}
	assertTaskChecks(t, s, graph.TaskRef{GoalID: "g", ID: "c"}, next)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "done"})
	before = goalUpdateSnapshot(t, s)
	for _, raw := range []string{first, `[["go","test","./core/store","<원문>&"]]`} {
		count, err := s.UpdateGoal(ctx, []byte(`{"id":"g","update":[{"id":"a","checks":`+raw+`}]}`), "human")
		if err != nil || count != 0 || before != goalUpdateSnapshot(t, s) {
			t.Fatalf("same done checks: %d %v", count, err)
		}
	}
	if count, err := s.UpdateGoal(ctx, []byte(`{"id":"g","update":[{"id":"a","checks":`+next+`}]}`), "human"); err == nil || count != 0 || before != goalUpdateSnapshot(t, s) {
		t.Fatalf("done checks changed: %d %v", count, err)
	}
	if count, err := s.UpdateGoal(ctx, []byte(`{"id":"g","goal":{"summary":"other edit"}}`), "human"); err != nil || count != 1 {
		t.Fatalf("unrelated done edit: %d %v", count, err)
	}
	assertTaskChecks(t, s, ref, first)
}

func assertTaskChecks(t *testing.T, s *Store, ref graph.TaskRef, raw string) {
	ctx := context.Background()
	var want [][]string
	if err := json.Unmarshal([]byte(raw), &want); err != nil {
		t.Fatal(err)
	}
	if len(want) == 0 {
		want = nil
	}
	task, err := s.Task(ctx, ref)
	if err != nil || task.ChecksRaw != raw || !reflect.DeepEqual(task.Checks, want) {
		t.Fatalf("task checks: %+v %v; want %s", task, err, raw)
	}
	var stored string
	if err := s.db.QueryRow("SELECT checks FROM tasks WHERE goal_id=? AND id=?", ref.GoalID, ref.ID).Scan(&stored); err != nil || stored != raw {
		t.Fatalf("stored checks: %q %v; want %s", stored, err, raw)
	}
	bySeq, err := s.TaskBySeq(ctx, task.Seq)
	if err != nil || !reflect.DeepEqual(bySeq, task) {
		t.Fatalf("seq checks: %+v %v", bySeq, err)
	}
	tasks, err := s.Tasks(ctx, ref.GoalID)
	if err != nil || !slices.ContainsFunc(tasks, func(value graph.Task) bool { return reflect.DeepEqual(value, task) }) {
		t.Fatalf("list checks: %+v %v", tasks, err)
	}
	_, tasks, _, err = s.GoalCard(ctx, ref.GoalID)
	if err != nil || !slices.ContainsFunc(tasks, func(value graph.Task) bool { return reflect.DeepEqual(value, task) }) {
		t.Fatalf("card checks: %+v %v", tasks, err)
	}
}

func checkTaskChecksNote(t *testing.T, s *Store, run int64, first, next string) {
	events, err := s.Events(context.Background(), run)
	if err != nil || len(events) != 4 {
		t.Fatalf("checks notes: %+v %v", events, err)
	}
	var note struct {
		Action struct {
			Changed struct{ Task struct{ Checks [][]string } }
			Before  struct{ Task struct{ Checks [][]string } }
		} `json:"operator_action"`
	}
	if err := json.Unmarshal([]byte(events[1].Payload), &note); err != nil {
		t.Fatal(err)
	}
	var oldChecks, newChecks [][]string
	if err := json.Unmarshal([]byte(first), &oldChecks); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(next), &newChecks); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(note.Action.Before.Task.Checks, oldChecks) || !reflect.DeepEqual(note.Action.Changed.Task.Checks, newChecks) {
		t.Fatalf("checks note: %s", events[1].Payload)
	}
}

func briefGoalJSON(brief string) []byte {
	field := ""
	if brief != "" {
		field = `,"brief":` + brief
	}
	return []byte(`{"id":"g","title":"G","spec":"goal","tasks":[{"id":"a","title":"A","spec":"task","touches":["core/"]` + field + `}]}`)
}

func addBriefGoal(t *testing.T, s *Store, brief string) {
	goal, tasks, edges, err := graph.ParseGoalSpec(briefGoalJSON(brief))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
}

func assertTaskBriefPaths(t *testing.T, s *Store, brief string, allowed []string) {
	assertTaskBrief(t, s, brief)
	task, err := s.Task(context.Background(), graph.TaskRef{GoalID: "g", ID: "a"})
	if err != nil || !slices.Equal(task.Allowed, allowed) {
		t.Fatalf("task=%+v err=%v; want allowed %v", task, err, allowed)
	}
	var raw string
	if err := s.db.QueryRow("SELECT allowed FROM tasks WHERE goal_id='g' AND id='a'").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	want := "[]"
	if len(allowed) > 0 {
		want = `["` + strings.Join(allowed, `","`) + `"]`
	}
	if raw != want {
		t.Fatalf("stored allowed=%s; want %s", raw, want)
	}
}
