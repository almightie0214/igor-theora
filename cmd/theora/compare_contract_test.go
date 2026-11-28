package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func caseCompareAddRegistersInterleavedPairs(t *testing.T) {
	testHome(t)
	_, s, cfg := compareFixture(t)
	for _, tc := range []struct{ id, a, b string }{{"test", "a", "b"}, {strings.Repeat("x", 24), strings.Repeat("a", 12), strings.Repeat("b", 12)}} {
		t.Run(tc.id, func(t *testing.T) {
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

func caseCompareAddRejections(t *testing.T) {
	testHome(t)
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
		{"unknown arm key", strings.Replace(valid, `[{"provider":"codex","model":"other","effort":"low"}]`, `[{"provider":"codex","model":"m","effort":"high","efort":"low"}]`, 1), `compare arm b: decode config: json: unknown field "efort"`},
		{"arm window key", strings.Replace(valid, `"model":"other"`, `"context_tokens":300000,"model":"other"`, 1), `compare arm b: decode config: json: unknown field "context_tokens"`},
		{"missing", strings.ReplaceAll(valid, "source/one", "source/missing"), "source/missing"},
		{"unmerged", strings.ReplaceAll(valid, "source/one", "source/unmerged"), "no merged attempt"},
		{"reserved", strings.ReplaceAll(valid, "source/one", store.DesignGoal+"/"+store.DesignTask), "reserved"},
		{"goal review", strings.ReplaceAll(valid, "source/one", "source/goal-review"), "goal-review"},
		{"compare", strings.ReplaceAll(valid, "source/one", "other/compared"), "compare task"},
		{"invalid reference", strings.ReplaceAll(valid, "source/one", "bad"), "expected <goal>/<task>"},
		{"no tasks", strings.Replace(valid, `["source/one","source/two"]`, `[]`, 1), "at least 1 task"},
		{"extra JSON", valid + ` {}`, "exactly one"},
		{"missing grader", strings.Replace(valid, `"grader":[{"provider":"claude","model":"grader","effort":"high"}],`, "", 1), "compare grader"},
		{"grader fallback overlaps", strings.Replace(valid, `"model":"grader"`, `"model":"second"`, 1), "grader overlaps"},
		{"grader reviewer overlaps", strings.Replace(valid, `"provider":"claude","model":"grader"`, `"provider":"codex","model":"reviewer"`, 1), "grader overlaps"},
		{"missing implementer", strings.Replace(valid, `"implementer":`, `"reviewer":`, 1), "requires a role list"},
		{"unknown arm field", strings.Replace(valid, `"b":{"implementer":`, `"b":{"extra":true,"implementer":`, 1), "unknown field"},
		{"required submit", strings.Replace(valid, `"b":{"implementer":`, `"b":{"without":["submit"],"implementer":`, 1), "without tool"},
		{"unknown tool", strings.Replace(valid, `"b":{"implementer":`, `"b":{"without":["invented"],"implementer":`, 1), "without tool"},
		{"duplicate tool", strings.Replace(valid, `"b":{"implementer":`, `"b":{"without":["delegate","delegate"],"implementer":`, 1), "without tool"},
		{"invalid reviewer", strings.Replace(valid, `"b":{"implementer":`, `"b":{"reviewer":[],"implementer":`, 1), "must not be empty"},
		{"bad contracts", strings.Replace(valid, `"b":{"implementer":`, `"b":{"contracts":"../outside","implementer":`, 1), "project-relative"},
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

	path := filepath.Join(dir, "plan.json")
	writeTestFile(t, path, `{"id":"bad","arms":{},"tasks":[]}`)
	code, _, stderr := invoke(t, dir, "compare", "add", "plan.json")
	if code != 2 || !strings.Contains(stderr, "at least 2 arms") {
		t.Fatalf("dispatch: %d %s", code, stderr)
	}
	for _, flag := range []string{"--all", "--json", "--start", "--name=project", "--since=7d"} {
		code, _, stderr := invoke(t, t.TempDir(), "compare", "add", "plan.json", flag)
		if code != 2 || !strings.Contains(stderr, "not valid for compare add") {
			t.Fatalf("flag %s: %d %s", flag, code, stderr)
		}
	}
	if _, err := s.Goal(ctx, "theora-compare-reject"); !errors.Is(err, store.ErrGoalNotFound) {
		t.Fatalf("partial registration: %v", err)
	}
}

func checkCompareCopy(t *testing.T, task, original graph.Task, arm string) {
	got := []any{task.Title, task.Spec, task.Brief, task.Touches, task.Allowed, task.Checks, task.ChecksRaw, task.Reverts}
	want := []any{"[" + arm + "] " + original.Title, original.Spec, original.Brief, original.Touches, original.Allowed, original.Checks, original.ChecksRaw, original.Reverts}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("copy: %+v original %+v", task, original)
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
			// The role takes its first entry's window; each fallback target keeps its own.
			role = engine.Role{Provider: "codex", Model: "first", Effort: "high", ServiceTier: "default", ContextTokens: 400000, Fallback: []codex.Target{{Provider: "claude", Model: "second", Effort: "medium", ContextTokens: 200000}}}
		}
		want := compareTaskMeta{Source: "source/" + sourceID, Pair: i/2 + 1, Base: strings.Repeat(fmt.Sprint(i/2+1), 40), Arm: arm, Role: role, Reviewer: engine.Role{Provider: "codex", Model: "reviewer", Effort: "high", ContextTokens: 250000}, Grader: engine.Role{Provider: "claude", Model: "grader", Effort: "high", ContextTokens: 200000}}
		if !reflect.DeepEqual(meta, want) {
			t.Fatalf("meta: %+v want %+v", meta, want)
		}
	}
	edges, err := s.Edges(ctx, goal.ID)
	if err != nil || len(edges) != 0 {
		t.Fatalf("dependencies: %+v %v", edges, err)
	}
}

func compareCatalog(role config.Role) (map[string]map[string]int, error) {
	return map[string]map[string]int{"codex": {"first": 400000, "other": 300000, "reviewer": 250000}, "claude": {"second": 200000, "grader": 200000}}, nil
}

func compareFixture(t *testing.T) (string, *store.Store, config.Config) {
	dir, s := projectStore(t)
	settings := settingsFileIn("theora.json")
	cfg, err := config.ParseWith(settings, []byte("{}"), []byte(readFileString(t, settings)))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Limits.MaxParallelTasks = 2
	cfg.Project.Path = dir
	cfg.Roles.Reviewer = config.Role{Provider: "codex", Model: "reviewer", Effort: "high"}
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"source","title":"원 Goal","spec":"원 spec","tasks":[
		{"id":"one","title":"원 title","spec":"원 spec 1\n그대로","touches":["core/","docs/"],"allowed":["core/","docs/"],"brief":{ "why": "왜", "what": "무엇", "how": "어떻게" },"checks":[ ["go", "test", "./core/..."] ]},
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

	compareRun(t, s, "one", "implement", 2, 1, strings.Repeat("7", 40), "succeeded")
	id := compareRun(t, s, "two", "implement", 1, 1, strings.Repeat("3", 40), "failed")
	if err := s.AppendEvent(context.Background(), id, "note", `{"action":"reopen","by":"human"}`, time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	compareRun(t, s, "two", "implement", 1, 1, strings.Repeat("2", 40), "succeeded")
	compareRun(t, s, "two", "implement", 2, 1, strings.Repeat("7", 40), "succeeded")
	compareRun(t, s, "two", "merge", 1, 1, strings.Repeat("9", 40), "succeeded")
	return dir, s, cfg
}

func comparePlanJSON(id, a, b string) []byte {
	return []byte(fmt.Sprintf(`{"id":%q,"grader":[{"provider":"claude","model":"grader","effort":"high"}],"arms":{%q:{"implementer":[{"provider":"codex","model":"first","effort":"high","service_tier":"default"},{"provider":"claude","model":"second","effort":"medium"}]},%q:{"implementer":[{"provider":"codex","model":"other","effort":"low"}]}},"tasks":["source/one","source/two"]}`, id, a, b))
}

func compareRegister(ctx context.Context, s *store.Store, data []byte, cfg config.Config, out io.Writer) (int, error) {
	return addCompare(ctx, s, data, cfg, out, "127.0.0.1:0", compareCatalog, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func caseCompareArmSettings(t *testing.T) {
	dir, s, cfg := compareFixture(t)
	writeTestFile(t, filepath.Join(dir, "trial", "roles", "implementer", "agent.md"), "arm original")
	writeTestFile(t, filepath.Join(dir, "trial", "roles", "implementer", "skills", "engine-tests.md"), "skill original")
	data := strings.Replace(string(comparePlanJSON("settings", "a", "b")), `"b":{"implementer":`, `"b":{"reviewer":[{"provider":"claude","model":"second","effort":"low"}],"without":["delegate","skill","look"],"contracts":"trial","implementer":`, 1)
	if code, err := compareRegister(contractContext(t), s, []byte(data), cfg, io.Discard); code != 0 || err != nil {
		t.Fatalf("register %d %v", code, err)
	}
	task, err := s.Task(contractContext(t), graph.TaskRef{GoalID: "theora-compare-settings", ID: "p1-b"})
	designOK(t, err)
	var meta compareTaskMeta
	designOK(t, json.Unmarshal([]byte(task.Compare), &meta))
	if meta.Reviewer.Provider != "claude" || meta.Reviewer.Model != "second" || meta.Reviewer.ContextTokens != 200000 || !reflect.DeepEqual(meta.Without, []string{"delegate", "skill", "look"}) || len(meta.Contracts) != 64 {
		t.Fatal(meta)
	}
	failed := strings.Replace(data, `"settings"`, `"failed"`, 1) + strings.Repeat(" ", 65536)
	if code, err := compareRegister(contractContext(t), s, []byte(failed), cfg, io.Discard); code != 2 || err == nil {
		t.Fatal("oversize plan should fail after snapshot publication", code, err)
	}
	copyPath := filepath.Join(dir, ".theora", "compare", "contracts", meta.Contracts, "roles", "implementer")
	writeTestFile(t, filepath.Join(dir, "trial", "roles", "implementer", "agent.md"), "changed")
	if got := readFileString(t, filepath.Join(copyPath, "agent.md")); got != "arm original" {
		t.Fatal("source edit changed published contract", got)
	}
	if got := readFileString(t, filepath.Join(copyPath, "skills", "engine-tests.md")); got != "skill original" {
		t.Fatal("skill missing from snapshot", got)
	}
	checkCompareContractPublish(t, dir, meta.Contracts)
	changed, err := compareContracts(dir, "trial")
	if err != nil || changed == meta.Contracts {
		t.Fatal("content does not identify contract", changed, err)
	}
}

func checkCompareContractPublish(t *testing.T, dir, digest string) {
	t.Helper()
	writeTestFile(t, filepath.Join(dir, "same", "roles", "implementer", "agent.md"), "arm original")
	writeTestFile(t, filepath.Join(dir, "same", "roles", "implementer", "skills", "engine-tests.md"), "skill changed")
	results := make(chan string, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := compareContracts(dir, "same")
			if err != nil || got == digest || got == "" {
				t.Errorf("concurrent snapshot %s %v", got, err)
			}
			results <- got
		}()
	}
	awaitGroup(t, &wg)
	first, second := awaitSignal(t, results), awaitSignal(t, results)
	if first != second {
		t.Fatal("concurrent publication disagreed", first, second)
	}
	t.Run("partial digest directory", func(t *testing.T) {
		root := filepath.Join(dir, ".theora", "compare", "contracts", first, "roles", "implementer")
		kept := filepath.Join(root, "agent.md")
		missing := filepath.Join(root, "skills", "engine-tests.md")
		before, err := os.Stat(kept)
		designOK(t, err)
		designOK(t, os.Remove(missing))
		handle, err := os.Open(kept)
		designOK(t, err)
		defer handle.Close()
		got, err := compareContracts(dir, "same")
		if err != nil || got != first {
			t.Fatal("partial publication", got, err)
		}
		if readFileString(t, missing) != "skill changed" || readFileString(t, kept) != "arm original" {
			t.Fatal("partial publication did not preserve and complete files")
		}
		after, err := os.Stat(kept)
		designOK(t, err)
		if !os.SameFile(before, after) {
			t.Fatal("published file was replaced")
		}
	})
}

func caseCompareContractRejections(t *testing.T) {
	for _, name := range []string{"no roles", "missing agent", "linked ancestor", "linked skill"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			root := filepath.Join(dir, "trial", "roles", "implementer")
			writeTestFile(t, filepath.Join(root, "agent.md"), "contract")
			switch name {
			case "no roles":
				designOK(t, os.RemoveAll(filepath.Join(dir, "trial", "roles")))
			case "missing agent":
				designOK(t, os.Remove(filepath.Join(root, "agent.md")))
			case "linked ancestor":
				if err := os.Symlink(filepath.Join(dir, "trial"), filepath.Join(dir, "link")); err != nil {
					t.Skipf("symlink unavailable: %v", err)
				}
			case "linked skill":
				if err := os.Symlink(filepath.Join(root, "agent.md"), filepath.Join(root, "linked.md")); err != nil {
					t.Skipf("symlink unavailable: %v", err)
				}
			}
			relative := "trial"
			if name == "linked ancestor" {
				relative = "link"
			}
			if _, err := compareContracts(dir, relative); err == nil {
				t.Fatal("invalid contract accepted")
			}
		})
	}
}

func caseCompareTaskFields(t *testing.T) {
	copied := strings.Fields("Spec Touches Allowed AllowedSet Brief BriefSet Checks ChecksRaw Reverts")
	assigned := strings.Fields("GoalID ID Title Status PauseReason Attempt BlockedReason MergedCommit Seq Compare Claims ClaimRestart GoalReview")
	typ := reflect.TypeOf(graph.Task{})
	for i := range typ.NumField() {
		name := typ.Field(i).Name
		if slices.Contains(copied, name) == slices.Contains(assigned, name) {
			t.Fatalf("Task.%s must be classified exactly once as copied or newly assigned", name)
		}
	}
	original := graph.Task{GoalID: "source", ID: "one", Title: "title", Spec: "spec", Touches: []string{"core/"}, Allowed: []string{"core/"}, AllowedSet: true, Brief: `{ "why":"why", "what":"what", "how":"how" }`, BriefSet: true, Checks: [][]string{{"go", "test"}}, ChecksRaw: `[ ["go", "test"] ]`, Reverts: "source/older", Claims: []string{"extension/"}, ClaimRestart: true, Seq: 99, Status: graph.Done, PauseReason: graph.AnswerWait, Attempt: 3, BlockedReason: "old", MergedCommit: strings.Repeat("9", 40), Compare: "old"}
	_, tasks, edges, err := compareCard(comparePlan{ID: "fields", Tasks: []string{"source/one"}}, []byte("plan"), []graph.Task{original}, []string{strings.Repeat("1", 40)}, map[string]compareTaskMeta{"a": {}, "b": {}})
	designOK(t, err)
	if len(tasks) != 2 || len(edges) != 0 {
		t.Fatal(tasks, edges)
	}
	for _, task := range tasks {
		for _, name := range copied {
			if !reflect.DeepEqual(reflect.ValueOf(task).FieldByName(name).Interface(), reflect.ValueOf(original).FieldByName(name).Interface()) {
				t.Fatalf("Task.%s not copied exactly: %+v", name, task)
			}
		}
		checkCompareExecutionReset(t, task)
	}
}

func checkCompareExecutionReset(t *testing.T, task graph.Task) {
	t.Helper()
	if len(task.Claims) != 0 || task.ClaimRestart {
		t.Fatal("source path claims copied", task)
	}
	if task.GoalID != "theora-compare-fields" || task.Status != graph.ReadyStatus || task.PauseReason != "" || task.Attempt != 0 || task.BlockedReason != "" || task.MergedCommit != "" || task.Compare == "old" {
		t.Fatal("source execution identity copied", task)
	}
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
	if err := s.FinishRun(ctx, id, status, failure, "", at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	return id
}
