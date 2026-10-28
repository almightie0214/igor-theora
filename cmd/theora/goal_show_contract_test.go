package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseGoalShowPrintsCard(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	ctx := contractContext(t)
	for _, body := range []string{
		`{"id":"other","title":"선행","spec":"other spec","tasks":[{"id":"x","title":"선행 작업","spec":"x spec","touches":["x.txt"]}]}`,
		`{"id":"g","title":"저장한 Goal","summary":"결과 요약","spec":"Goal 본문","design":"# 설계\n내용","tasks":[{"id":"z","title":"첫 작업","spec":"첫 본문","deps":["other/x"],"touches":["z.txt"],"allowed":["z.txt"],"brief":{"how":"기존 경계 사용","why":"필요한 이유","what":"바꿀 동작"}},{"id":"a","title":"둘째 작업","spec":"둘째 본문","deps":["z","other/x"],"touches":["a.txt"]}]}`,
		`{"id":"downstream","title":"후행","spec":"downstream spec","tasks":[{"id":"a","title":"후행 작업","spec":"a spec","deps":["g/z"],"touches":["d.txt"]}]}`,
	} {
		goal, tasks, edges, err := graph.ParseGoalSpec([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AddGoal(ctx, goal, tasks, edges); err != nil {
			t.Fatal(err)
		}
	}
	before := projectDBImage(t, dir)
	goal, err := s.Goal(ctx, "g")
	if err != nil {
		t.Fatal(err)
	}
	var output string
	for _, arg := range []string{"g", goalNumbers(dir).Label(goal.Seq)} {
		code, out, stderr := invoke(t, t.TempDir(), "goal", "show", arg, "--project", dir)
		if code != 0 || stderr != "" {
			t.Fatalf("show %s: %d %q %s", arg, code, out, stderr)
		}
		if output != "" && output != out {
			t.Fatal("slug and number produced different cards", output, out)
		}
		output = out
	}
	checkShownGoal(t, s, goal, output)
	for _, args := range [][]string{
		{"goal", "show", "missing"}, {"goal", "show", "theora-designer"},
		{"goal", "show"}, {"goal", "show", "g", "extra"}, {"goal", "show", "g", "--raw"},
	} {
		code, out, stderr := invoke(t, dir, args...)
		if code != 2 || out != "" || stderr == "" {
			t.Fatalf("%v: %d %q %s", args, code, out, stderr)
		}
	}
	if after := projectDBImage(t, dir); before != after {
		t.Fatal("goal show changed database rows or schema", before, after)
	}
	t.Run("defect_of", func(t *testing.T) { caseGoalShowDefectOf(t, dir, s) })
	t.Run("TaskChecks", func(t *testing.T) { caseGoalShowTaskChecks(t, dir, s) })
	t.Run("SwitchOnMerge", func(t *testing.T) { caseGoalShowTaskSwitch(t, dir, s) })
}

func checkShownGoal(t *testing.T, s *store.Store, stored graph.Goal, output string) {
	goal, tasks, _, err := graph.ParseGoalSpec([]byte(output))
	if err != nil {
		t.Fatal("output is not a Goal card", err, output)
	}
	if !reflect.DeepEqual([]string{goal.ID, goal.Title, goal.Summary, goal.DefectOf, goal.Spec, goal.Design}, []string{stored.ID, stored.Title, stored.Summary, stored.DefectOf, stored.Spec, stored.Design}) {
		t.Fatal("Goal fields changed", goal, stored)
	}
	var wire struct {
		DefectOf *string                      `json:"defect_of"`
		Tasks    []map[string]json.RawMessage `json:"tasks"`
	}
	if err := json.Unmarshal([]byte(output), &wire); err != nil {
		t.Fatal(err)
	}
	if (wire.DefectOf != nil) != (stored.DefectOf != "") {
		t.Fatal("optional defect_of presence changed", output)
	}
	if wire.DefectOf != nil {
		at := strings.Index(output, `"defect_of":`)
		if at < strings.Index(output, `"summary":`) || at > strings.Index(output, `"spec":`) {
			t.Fatal("defect_of must follow summary", output)
		}
	}
	rows, err := s.Tasks(contractContext(t), stored.ID)
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(rows, func(a, b graph.Task) int { return a.Seq - b.Seq })
	if len(tasks) != len(rows) || len(tasks) != 3 {
		t.Fatal("stored Tasks missing", tasks, rows)
	}
	wantDeps := map[string][]string{"z": {"other/x"}, "a": {"other/x", "z"}, "goal-review": {"a", "z"}}
	for i, task := range tasks {
		checkShownTask(t, task, rows[i], wire.Tasks[i], wantDeps[task.ID])
	}
	var indented bytes.Buffer
	if err := json.Indent(&indented, []byte(output), "", "  "); err != nil || indented.String() != output || !strings.HasSuffix(output, "\n") {
		t.Fatal("expected two-space indentation and final newline", err, output)
	}
}

func caseGoalShowDefectOf(t *testing.T, dir string, s *store.Store) {
	db := compareDB(t, dir)
	compareSQL(t, db, "UPDATE tasks SET status='done' WHERE goal_id='other' AND id='x'")
	ctx := contractContext(t)
	for _, value := range []string{"other/x", ""} {
		patch, err := json.Marshal(map[string]any{"id": "g", "goal": map[string]string{"defect_of": value}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.UpdateGoal(ctx, patch, "human"); err != nil {
			t.Fatal(err)
		}
		before := projectDBImage(t, dir)
		code, out, stderr := invoke(t, dir, "goal", "show", "g")
		if code != 0 || stderr != "" {
			t.Fatal("show defect_of", code, out, stderr)
		}
		goal, err := s.Goal(ctx, "g")
		if err != nil || goal.DefectOf != value {
			t.Fatal("stored defect_of", goal, err)
		}
		checkShownGoal(t, s, goal, out)
		if after := projectDBImage(t, dir); before != after {
			t.Fatal("goal show changed database", before, after)
		}
	}
}

func caseGoalShowTaskChecks(t *testing.T, dir string, s *store.Store) {
	for _, checks := range []string{`[["go","test","./core/graph","-run","TestTaskChecks"],["node","line one\nline two", "한글 <값>"]]`, `[["go","` + strings.Repeat("<", 4094) + `"]]`, `[]`} {
		patch := `{"id":"g","update":[{"id":"z","checks":` + checks + `}]}`
		if _, err := s.UpdateGoal(contractContext(t), []byte(patch), "human"); err != nil {
			t.Fatal(err)
		}
		before := projectDBImage(t, dir)
		code, out, stderr := invoke(t, dir, "goal", "show", "g")
		if code != 0 || stderr != "" {
			t.Fatal("show checks", code, out, stderr)
		}
		goal, err := s.Goal(contractContext(t), "g")
		if err != nil {
			t.Fatal(err)
		}
		checkShownGoal(t, s, goal, out)
		if checks != `[]` {
			at := strings.Index(out, `"checks":`)
			if at < strings.Index(out, `"allowed":`) || at > strings.Index(out, `"brief":`) {
				t.Fatal("checks must follow allowed and precede brief", out)
			}
		}
		if after := projectDBImage(t, dir); before != after {
			t.Fatal("goal show checks changed database", before, after)
		}
	}
}

func checkShownTask(t *testing.T, task, row graph.Task, wire map[string]json.RawMessage, wantDeps []string) {
	if !reflect.DeepEqual([]any{task.ID, task.Title, task.Spec, task.Touches, task.Allowed, task.Checks, task.SwitchOnMerge}, []any{row.ID, row.Title, row.Spec, row.Touches, row.Allowed, row.Checks, row.SwitchOnMerge}) {
		t.Fatal("Task fields or seq order changed", task, row)
	}
	var deps []string
	if err := json.Unmarshal(wire["deps"], &deps); err != nil || !reflect.DeepEqual(deps, wantDeps) {
		t.Fatal("wrong dependencies", task.ID, deps, err)
	}
	if raw := wire["switch_on_merge"]; (raw != nil) != row.SwitchOnMerge || raw != nil && string(raw) != "true" {
		t.Fatal("optional switch_on_merge changed", wire, row)
	}
	var gotBrief, wantBrief any
	if row.Brief != "" {
		if err := json.Unmarshal([]byte(row.Brief), &wantBrief); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(wire["brief"], &gotBrief); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(gotBrief, wantBrief) || (wire["brief"] != nil) != (row.Brief != "") || (wire["allowed"] != nil) != (len(row.Allowed) > 0) || (wire["checks"] != nil) != (len(row.Checks) > 0) {
		t.Fatal("optional Task fields changed", wire, row)
	}
}

func caseGoalShowTaskSwitch(t *testing.T, dir string, s *store.Store) {
	for _, value := range []bool{true, false} {
		patch, err := json.Marshal(map[string]any{"id": "g", "update": []any{map[string]any{"id": "z", "switch_on_merge": value}}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.UpdateGoal(contractContext(t), patch, "human"); err != nil {
			t.Fatal(err)
		}
		before := projectDBImage(t, dir)
		code, out, stderr := invoke(t, dir, "goal", "show", "g")
		if code != 0 || stderr != "" {
			t.Fatal("show switch_on_merge", code, out, stderr)
		}
		goal, err := s.Goal(contractContext(t), "g")
		if err != nil {
			t.Fatal(err)
		}
		checkShownGoal(t, s, goal, out)
		_, tasks, _, err := graph.ParseGoalSpec([]byte(out))
		if err != nil || tasks[0].ID != "z" || tasks[0].SwitchOnMerge != value {
			t.Fatal("switch_on_merge did not round trip", tasks, err)
		}
		if after := projectDBImage(t, dir); before != after {
			t.Fatal("goal show switch_on_merge changed database", before, after)
		}
	}
}

func caseGoalShowReadOnly(t *testing.T) {
	testHome(t)
	t.Run("missing database", func(t *testing.T) {
		dir := t.TempDir()
		configProject(t, dir)
		code, out, stderr := invoke(t, dir, "goal", "show", "g")
		if code != 1 || out != "" || stderr == "" {
			t.Fatalf("missing DB: %d %q %s", code, out, stderr)
		}
		if _, err := os.Stat(filepath.Join(dir, ".theora", "data")); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("missing data directory was created", err)
		}
	})
	t.Run("unsupported schema", func(t *testing.T) {
		dir := t.TempDir()
		configProject(t, dir)
		path := filepath.Join(dir, ".theora", "data", "core.sqlite3")
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err := db.Exec("CREATE TABLE goals(id TEXT)"); err != nil {
			t.Fatal(err)
		}
		before := projectDBRows(t, db, "SELECT name FROM sqlite_master ORDER BY name")
		code, out, stderr := invoke(t, dir, "goal", "show", "g")
		if code != 1 || out != "" || !strings.Contains(stderr, store.ErrReadSchemaUnsupported.Error()) {
			t.Fatalf("unsupported schema: %d %q %s", code, out, stderr)
		}
		if after := projectDBRows(t, db, "SELECT name FROM sqlite_master ORDER BY name"); !reflect.DeepEqual(before, after) {
			t.Fatal("schema changed", before, after)
		}
	})
}
