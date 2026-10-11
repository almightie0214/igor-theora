package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
)

type syncAttemptGate struct {
	mu     sync.Mutex
	failed bool
}

func (g *syncAttemptGate) Run(_ context.Context, dir string, _ [][]string, _ gate.Options) (gate.Report, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if strings.Contains(dir, "g1--sync-1--") && !g.failed {
		g.failed = true
		return gate.Report{Passed: false}, nil
	}
	return gate.Report{Passed: true}, nil
}

func TestSyncTaskNewAttemptRunsImplementer(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{"review", "gate"} {
		t.Run(stage, func(t *testing.T) {
			t.Parallel()
			runSyncSecondSubmit(t, stage, 1)
		})
	}
}
func TestSyncTaskFixRoundRunsImplementer(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{"review", "gate"} {
		t.Run(stage, func(t *testing.T) {
			t.Parallel()
			runSyncSecondSubmit(t, stage, 2)
		})
	}
}

func runSyncSecondSubmit(t *testing.T, stage string, maxRounds int) {
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	f.e.deps.Limits.MaxAttempts, f.e.deps.Limits.MaxFixRounds = 2, maxRounds
	head := f.task("t1").MergedCommit
	main := moveRemoteMain(f, "t1.txt")
	if stage == "gate" {
		f.e.deps.Gate = &syncAttemptGate{}
	}
	first := "implemented\nexternal main change\n"
	f.provider.set("sync-1/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return syncScript(t, f, first)(ctx, req, 0)
		}
		branch := "g1--sync-1--a2"
		if maxRounds == 1 {
			requireText(t, req.Items[0].Text, "# Previous attempt", "Inherited worktree:")
		} else {
			branch = "g1--sync-1--a1"
			requireText(t, requestText(req), "# Round 2")
		}
		dir := filepath.Join(f.dir, ".theora", "worktrees", branch)
		data, err := os.ReadFile(filepath.Join(dir, "t1.txt"))
		if err != nil || string(data) != first {
			t.Errorf("inherited sync: %q %v", data, err)
		}
		commit, err := f.e.treeHead(f.ctx, dir)
		if err != nil {
			return codex.Response{}, err
		}
		included, err := f.git.IsAncestor(f.ctx, main, commit)
		if err != nil || !included {
			t.Errorf("main not already included: %v %v", included, err)
		}
		dispositions := []any{}
		if maxRounds == 2 && stage == "review" {
			dispositions = append(dispositions, map[string]any{"finding": 1, "action": "fixed", "reason": "Updated sync after review"})
		}
		return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": first + "second submit\n"}), toolCall("submit", map[string]any{"summary": "Sync second submit", "tests_run": []string{}, "dispositions": dispositions})), nil
	})
	f.provider.set("sync-1/reviewer", syncSecondReview(t, head, main, stage))
	enableRelease(f)
	landOnce(f)
	f.done()
	attempt := 2
	if maxRounds == 2 {
		attempt = 1
	}
	checkSyncSecondSubmit(t, f, attempt)
}

func syncSecondReview(t *testing.T, head, main, stage string) script {
	return func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if stage == "review" && n == 0 {
			return rejectReview(), nil
		}
		requireText(t, req.Items[0].Text, "Sync second submit", "Goal head: "+head, "main: "+main, "충돌 파일:\nt1.txt")
		if (stage == "review" && n == 1) || (stage == "gate" && n == 0) {
			return response(syncDiffCall("head", head, "t1.txt"), syncDiffCall("main", main, "t1.txt")), nil
		}
		requireText(t, syncDiffOutput(t, req, "head"), "+second submit")
		requireText(t, syncDiffOutput(t, req, "main"), "+second submit")
		return passPacketReview(req), nil
	}
}

func checkSyncSecondSubmit(t *testing.T, f *fixture, attempt int) {
	if task := f.task("sync-1"); task.Status != graph.Done || task.Attempt != attempt {
		t.Fatalf("sync did not finish second submit: %+v", task)
	}
	runs := runsAt(f.runs("sync-1"), "implement")
	if len(runs) != 2 || runs[1].Attempt != attempt || runs[1].Status != "succeeded" || !strings.Contains(runs[1].Result, "Sync second submit") {
		t.Fatalf("missing second submit: %+v", runs)
	}
	if f.provider.count("sync-1/implementer") != 2 {
		t.Fatal("sync skipped required request")
	}
}
