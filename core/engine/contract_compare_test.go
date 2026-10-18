package engine

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/codex"

	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func caseCompareAttemptPinsBaseAndModel(t *testing.T) {
	t.Parallel()
	f := newCompareFixture(t, "t1")
	base := f.base
	main := f.commit(map[string]string{"main-only.txt": "original answer\n", "theora.gate.json": gateFile(gateArgs("fail"))})
	f.moveMain(main)
	f.provider.set("t1/arm-a", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		run := runsAt(f.runs("t1"), "implement")[0]
		if req.Model != "arm-a" || run.BaseCommit != base || f.treeHead(run.Worktree) != base {
			t.Error("opening implement lost pin", req.Model, run)
		}
		if _, err := os.Stat(filepath.Join(run.Worktree, "main-only.txt")); !os.IsNotExist(err) {
			t.Error("main answer reached arm", err)
		}
		requireText(t, requestText(req), "base_commit: "+base)
		if err := os.MkdirAll(f.e.attemptOutputs(f.task("t1"), 1), 0755); err != nil {
			t.Error(err)
		}
		return writeSubmit("t1.txt", "arm answer\n"), nil
	})
	f.done()
	if got := modelsForRun(t, f, runsAt(f.runs("t1"), "review")[0].ID); !reflect.DeepEqual(got, []string{"reviewer"}) {
		t.Fatal("reviewer model", got)
	}
	if f.provider.count("t1/implementer") != 0 {
		t.Fatal("used configured implementer")
	}
	checkCompareDone(t, f, "t1", base, main)
}

func caseCompareMetadataRejected(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"{", "null", "{}", `{"pair":1,"base":"bad","role":{"Provider":"codex","Model":"arm-a"}}`} {
		t.Run(text, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}, Compare: text}}, nil)
			f.e.deps.Limits.MaxAttempts = 1
			f.until(func() bool { return f.task("t1").Status == graph.Blocked })
			runs := taskAttemptRuns(f.runs("t1"))
			if f.task("t1").BlockedReason != string(graph.InternalError) || len(runs) != 1 || runs[0].Stage != "prepare" || runs[0].Failure != graph.InternalError || !strings.Contains(runs[0].Result, "compare") {
				t.Fatal("invalid compare not recorded", runs)
			}
			if f.provider.count("t1/implementer") != 0 || f.provider.count("t1/reviewer") != 0 {
				t.Fatal("invalid compare reached provider")
			}
		})
	}
}

func newCompareFixture(t *testing.T, ids ...string) *fixture {
	f := newFixture(t, nil, nil)
	f.goalID = "theora-compare-x"
	var tasks []graph.Task
	for i, id := range ids {
		meta := compareMeta{Source: "source/t1", Pair: i/2 + 1, Base: f.base, Arm: id,
			Role: Role{Provider: "codex", Model: "arm-a", ContextTokens: 166667}}
		data, err := json.Marshal(meta)
		if err != nil {
			t.Fatal(err)
		}
		tasks = append(tasks, graph.Task{GoalID: f.goalID, ID: id, Status: graph.Pending, Title: id, Spec: "Implement " + id, Touches: []string{"t1.txt"}, Compare: string(data)})
	}
	if err := f.db.AddGoal(f.ctx, graph.Goal{ID: f.goalID, Title: "Compare", Spec: "Offline arms"}, tasks, nil); err != nil {
		t.Fatal(err)
	}
	return f
}

func checkCompareDone(t *testing.T, f *fixture, id, base, main string) {
	task := f.task(id)
	runs := f.runs(id)
	reviews := runsAt(runs, "review")
	if task.Status != graph.Done || len(reviews) == 0 || task.MergedCommit != reviews[len(reviews)-1].CandidateCommit || task.MergedCommit == "" {
		t.Fatalf("compare completion: task=%+v runs=%+v", task, runs)
	}
	if len(runsAt(runs, "merge")) != 0 || len(f.calls("PushCommit")) != 0 || f.publishedHead() != main {
		t.Fatal("compare published to main", runs, f.publishedHead())
	}
	for _, run := range runs {
		if run.Stage != "prepare" && run.BaseCommit != base {
			t.Errorf("base moved: %+v", run)
		}
		events, err := f.db.Events(f.ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		if readCaptureSync(events) != nil {
			t.Fatal("compare capture synced main", events)
		}
	}
	path, _ := f.e.taskTree(task, task.Attempt)
	for _, name := range []string{path, path + ".owner", f.e.attemptOutputs(task, task.Attempt)} {
		if _, err := os.Lstat(name); !os.IsNotExist(err) {
			t.Errorf("not collected: %s: %v", name, err)
		}
	}
}
