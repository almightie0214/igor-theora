package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func compareFixture(t *testing.T) (string, *store.Store, config.Config) {
	dir, s := projectStore(t)
	cfg, err := config.Load(filepath.Join(dir, ".theora", "config", "theora.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Limits.MaxParallelTasks = 2
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"source","title":"원 Goal","spec":"원 spec","tasks":[
		{"id":"one","title":"원 title","spec":"원 spec 1\n그대로","touches":["core/","docs/"],"allowed":["core/","docs/"],"brief":{ "why": "왜", "what": "무엇", "how": "어떻게" }},
		{"id":"two","title":"둘","spec":"원 spec 2","touches":["cmd/"],"deps":["one"]},
		{"id":"unmerged","title":"not merged","spec":"spec","touches":["none/"]}
	]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	compareRun(t, s, "one", "implement", 1, 1, strings.Repeat("1", 40), "succeeded")
	compareRun(t, s, "one", "implement", 1, 2, strings.Repeat("8", 40), "succeeded")
	compareRun(t, s, "one", "merge", 1, 2, strings.Repeat("9", 40), "succeeded")
	// Runs after the successful merge must not change the chosen base.
	compareRun(t, s, "one", "implement", 2, 1, strings.Repeat("7", 40), "succeeded")
	id := compareRun(t, s, "two", "implement", 1, 1, strings.Repeat("3", 40), "failed")
	if err := s.AppendEvent(context.Background(), id, "note", `{"action":"retry","by":"human"}`, time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	compareRun(t, s, "two", "implement", 1, 1, strings.Repeat("2", 40), "succeeded")
	compareRun(t, s, "two", "implement", 2, 1, strings.Repeat("7", 40), "succeeded")
	compareRun(t, s, "two", "merge", 1, 1, strings.Repeat("9", 40), "succeeded")
	return dir, s, cfg
}

func compareRun(t *testing.T, s *store.Store, task, stage string, attempt, round int, base, status string) int64 {
	ctx := context.Background()
	at := time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, store.Run{GoalID: "source", TaskID: task, Attempt: attempt, Round: round, Stage: stage, BaseCommit: base, StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	var failure graph.Failure
	if status == "failed" {
		failure = graph.ProviderUnavailable
	}
	if err := s.FinishRun(ctx, id, status, failure, "", store.Usage{}, at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	return id
}

func comparePlanJSON(id, a, b string) []byte {
	return []byte(fmt.Sprintf(`{"id":%q,"arms":{%q:[{"provider":"codex","model":"first","effort":"high","service_tier":"default"},{"provider":"claude","model":"second","effort":"medium"}],%q:[{"provider":"codex","model":"other","effort":"low"}]},"tasks":["source/one","source/two"]}`, id, a, b))
}

func compareCatalog(role config.Role) (map[string]int, error) {
	return map[string]int{"first": 400000, "second": 200000, "other": 300000}, nil
}

func compareRegister(ctx context.Context, s *store.Store, data []byte, cfg config.Config, out io.Writer) (int, error) {
	return addCompare(ctx, s, data, cfg, out, "127.0.0.1:0", compareCatalog, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestCompareAddRegistersInterleavedPairs(t *testing.T) {
	for _, tc := range []struct{ id, a, b string }{{"test", "a", "b"}, {strings.Repeat("x", 24), strings.Repeat("a", 12), strings.Repeat("b", 12)}} {
		t.Run(tc.id, func(t *testing.T) {
			_, s, cfg := compareFixture(t)
			data := comparePlanJSON(tc.id, tc.a, tc.b)
			var out bytes.Buffer
			code, err := compareRegister(context.Background(), s, data, cfg, &out)
			if code != 0 || err != nil {
				t.Fatalf("add: %d %v", code, err)
			}
			checkCompareGoal(t, s, tc.id, tc.a, tc.b, data, out.String())
		})
	}
}

func checkCompareGoal(t *testing.T, s *store.Store, id, a, b string, data []byte, output string) {
	ctx := context.Background()
	goal, err := s.Goal(ctx, "theora-compare-"+id)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual([]any{goal.Title, goal.Spec, goal.Issue, goal.Design}, []any{"비교 " + id, string(data), 0, ""}) {
		t.Fatalf("goal: %+v", goal)
	}
	if output != fmt.Sprintf("G-%d %s: 2쌍 4Task 등록\n", goal.Seq, goal.ID) {
		t.Fatalf("output: %s", output)
	}
	tasks, err := s.Tasks(ctx, goal.ID)
	if err != nil || len(tasks) != 4 {
		t.Fatalf("tasks: %+v %v", tasks, err)
	}
	slices.SortFunc(tasks, func(a, b graph.Task) int { return a.Seq - b.Seq })
	wantIDs := []string{"p1-" + a, "p1-" + b, "p2-" + b, "p2-" + a}
	for i, task := range tasks {
		arm := []string{a, b, b, a}[i]
		sourceID := []string{"one", "one", "two", "two"}[i]
		original, err := s.Task(ctx, graph.TaskRef{GoalID: "source", ID: sourceID})
		if err != nil {
			t.Fatal(err)
		}
		if task.ID != wantIDs[i] || task.Seq != tasks[0].Seq+i {
			t.Fatalf("order: %+v want %s", task, wantIDs[i])
		}
		checkCompareCopy(t, task, original, arm)
		var meta compareTaskMeta
		if err := json.Unmarshal([]byte(task.Compare), &meta); err != nil {
			t.Fatal(err)
		}
		role := engine.Role{Provider: "codex", Model: "other", Effort: "low", ContextTokens: 300000}
		if arm == a {
			role = engine.Role{Provider: "codex", Model: "first", Effort: "high", ServiceTier: "default", ContextTokens: 200000, Fallback: []codex.Target{{Provider: "claude", Model: "second", Effort: "medium"}}}
		}
		want := compareTaskMeta{Source: "source/" + sourceID, Pair: i/2 + 1, Base: strings.Repeat(fmt.Sprint(i/2+1), 40), Arm: arm, Role: role}
		if !reflect.DeepEqual(meta, want) {
			t.Fatalf("meta: %+v want %+v", meta, want)
		}
	}
	edges, err := s.Edges(ctx, goal.ID)
	if err != nil || len(edges) != 0 {
		t.Fatalf("dependencies: %+v %v", edges, err)
	}
}

func checkCompareCopy(t *testing.T, task, original graph.Task, arm string) {
	got := []any{task.Title, task.Spec, task.Brief, task.Touches, task.Allowed}
	want := []any{"[" + arm + "] " + original.Title, original.Spec, original.Brief, original.Touches, original.Allowed}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("copy: %+v original %+v", task, original)
	}
}

func TestCompareAddRejections(t *testing.T) {
	dir, s, cfg := compareFixture(t)
	ctx := context.Background()
	data := comparePlanJSON("duplicate", "a", "b")
	if code, err := compareRegister(ctx, s, data, cfg, io.Discard); code != 0 || err != nil {
		t.Fatalf("seed duplicate: %d %v", code, err)
	}
	if err := s.AddGoal(ctx, graph.Goal{ID: "theora-test", Title: "reserved", Spec: "spec"}, []graph.Task{{GoalID: "theora-test", ID: "work", Title: "work", Spec: "spec", Touches: []string{"core/"}, Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(ctx, graph.Goal{ID: "other", Title: "other", Spec: "spec"}, []graph.Task{{GoalID: "other", ID: "compared", Title: "compared", Spec: "spec", Touches: []string{"core/"}, Status: graph.ReadyStatus, Compare: `{"source":"source/one","arm":"a"}`}}, nil); err != nil {
		t.Fatal(err)
	}
	valid := string(comparePlanJSON("reject", "a", "b"))
	for _, tc := range []struct{ name, plan, reason string }{
		{"duplicate", string(data), "already exists"},
		{"long id", strings.Replace(valid, `"reject"`, fmt.Sprintf("%q", strings.Repeat("x", 25)), 1), "{1,24}"},
		{"long arm", strings.Replace(valid, `"a":`, fmt.Sprintf("%q:", strings.Repeat("a", 13)), 1), "{1,12}"},
		{"one arm", `{"id":"one","arms":{"a":[{"provider":"codex","model":"first","effort":"high"}]},"tasks":["source/one"]}`, "at least 2 arms"},
		{"empty list", strings.Replace(valid, `[{"provider":"codex","model":"other","effort":"low"}]`, `[]`, 1), "must not be empty"},
		{"duplicate model", strings.Replace(valid, `"provider":"claude","model":"second"`, `"provider":"codex","model":"first"`, 1), "duplicate"},
		{"invalid provider", strings.Replace(valid, `"provider":"claude"`, `"provider":"bad"`, 1), "provider must be"},
		{"negative context", strings.Replace(valid, `"model":"other"`, `"context_tokens":-1,"model":"other"`, 1), "must not be negative"},
		{"missing", strings.ReplaceAll(valid, "source/one", "source/missing"), "source/missing"},
		{"unmerged", strings.ReplaceAll(valid, "source/one", "source/unmerged"), "no merged attempt"},
		{"reserved", strings.ReplaceAll(valid, "source/one", "theora-test/work"), "reserved"},
		{"goal review", strings.ReplaceAll(valid, "source/one", "source/goal-review"), "goal-review"},
		{"compare", strings.ReplaceAll(valid, "source/one", "other/compared"), "compare task"},
		{"invalid reference", strings.ReplaceAll(valid, "source/one", "bad"), "expected <goal>/<task>"},
		{"no tasks", strings.Replace(valid, `["source/one","source/two"]`, `[]`, 1), "at least 1 task"},
		{"extra JSON", valid + ` {}`, "exactly one"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, err := compareRegister(ctx, s, []byte(tc.plan), cfg, io.Discard)
			if code != 2 || err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("got %d %v; want 2 %s", code, err, tc.reason)
			}
		})
	}
	cfg.Limits.MaxParallelTasks = 1
	if code, err := compareRegister(ctx, s, []byte(valid), cfg, io.Discard); code != 2 || err == nil || !strings.Contains(err.Error(), "compare needs max_parallel_tasks >= 2") {
		t.Fatalf("parallel limit: %d %v", code, err)
	}
	// Exercise actual CLI dispatch and file loading without contacting a provider.
	path := filepath.Join(dir, "plan.json")
	writeTestFile(t, path, `{"id":"bad","arms":{},"tasks":[]}`)
	code, _, stderr := invoke(t, dir, "compare", "add", "plan.json")
	if code != 2 || !strings.Contains(stderr, "at least 2 arms") {
		t.Fatalf("dispatch: %d %s", code, stderr)
	}
	for _, flag := range []string{"--all", "--json", "--start", "--branch=main", "--since=7d"} {
		code, _, stderr := invoke(t, t.TempDir(), "compare", "add", "plan.json", flag)
		if code != 2 || !strings.Contains(stderr, "not valid for compare add") {
			t.Fatalf("flag %s: %d %s", flag, code, stderr)
		}
	}
	if _, err := s.Goal(ctx, "theora-compare-reject"); !errors.Is(err, store.ErrGoalNotFound) {
		t.Fatalf("partial registration: %v", err)
	}
}

func TestCompareCardTitleAndParser(t *testing.T) {
	_, s, cfg := compareFixture(t)
	original, err := s.Task(context.Background(), graph.TaskRef{GoalID: "source", ID: "one"})
	if err != nil {
		t.Fatal(err)
	}
	original.Title = strings.Repeat("한", 200)
	data := comparePlanJSON(strings.Repeat("x", 24), strings.Repeat("a", 12), strings.Repeat("b", 12))
	plan, _, err := parseComparePlan(data, cfg)
	if err != nil {
		t.Fatal(err)
	}
	goal, tasks, _, err := compareCard(plan, data, []graph.Task{original}, []string{strings.Repeat("1", 40)}, map[string]engine.Role{strings.Repeat("a", 12): {}, strings.Repeat("b", 12): {}})
	if err != nil || len(tasks) != 2 || goal.Title != "비교 "+strings.Repeat("x", 24) {
		t.Fatalf("parser: %+v %+v %v", goal, tasks, err)
	}
	for _, task := range tasks {
		if len([]rune(task.Title)) != 200 || !strings.HasPrefix(task.Title, "["+strings.TrimPrefix(task.ID, "p1-")+"] ") {
			t.Fatalf("title: %q", task.Title)
		}
	}
}

func TestRetroAttemptsCompareColumns(t *testing.T) {
	var out bytes.Buffer
	rows := []store.AttemptRow{{Source: "source/one", Arm: "armalpha", Outcome: "passed"}}
	if err := retroAttemptsOutput(&out, rows, false); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"source", "arm", "source/one", "armalpha", "passed"} {
		if !strings.Contains(out.String(), text) {
			t.Fatalf("missing %s: %s", text, out.String())
		}
	}
}
