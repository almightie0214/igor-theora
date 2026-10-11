package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestE2ELandSkipsGoalReviewAfterSyncOnly(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		moveRemoteMain(f, "t1.txt")
		return passReview(), nil
	})
	f.provider.set("sync-1/implementer", syncScript(t, f, "implemented\nexternal main change\n"))
	enableRelease(f)
	first := landOnce(f)
	value := releaseValue(t, first)
	if value.Needs != "sync" || value.ReviewedHead == "" {
		t.Fatal("lost earlier review pass: ", first.Result)
	}
	f.until(func() bool { goal, err := f.db.Goal(f.ctx, "g1"); return err == nil && goal.LandedCommit != "" })
	if f.provider.count("/reviewer") != 1 {
		t.Fatalf("Goal review repeated after sync only: %d", f.provider.count("/reviewer"))
	}
	f.waitJobs()
	rows := runsAt(f.runs("sync-1"), "land")
	if len(rows) != 1 || releaseValue(t, rows[0]).Gate != "pass" {
		t.Fatalf("synced head was not gated: %+v", rows)
	}
}

// Main stays at the fixture base and every land gate fails before a main push.
// Keep local task integration real, but make this limit test's network boundary
// deterministic rather than spending its deadline on repeated Git subprocesses.
type landLimitGit struct{ Git }

func (g landLimitGit) Upstream(ctx context.Context, branch string) (string, bool, error) {
	if branch != "main" {
		return "", false, fmt.Errorf("unexpected upstream branch %s", branch)
	}
	return "fixture", true, ctx.Err()
}
func (g landLimitGit) Fetch(ctx context.Context, remote, branch string) (gitops.CommandResult, error) {
	if remote != "fixture" || branch != "main" {
		return gitops.CommandResult{}, fmt.Errorf("unexpected fetch %s/%s", remote, branch)
	}
	return gitops.CommandResult{Argv: []string{"git", "fetch", "fixture", "main"}}, ctx.Err()
}
func (g landLimitGit) Push(ctx context.Context, remote, branch string) error {
	if remote != "fixture" || branch != "goal/g1" {
		return fmt.Errorf("unexpected push %s/%s", remote, branch)
	}
	return ctx.Err()
}

func TestE2ELandFixLimit(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	f.e.deps.Gate = oneLandFailure{}
	f.e.deps.Git = landLimitGit{Git: f.git}
	for i := 1; i <= 3; i++ {
		id := fmt.Sprintf("fix-%d", i)
		f.provider.set(id+"/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
			return writeSubmit("t1.txt", packetValue(req.Items[0].Text, "ID: ")+"\n"), nil
		})
	}
	enableRelease(f)
	f.until(func() bool {
		rows, err := f.db.Runs(f.ctx, graph.TaskRef{GoalID: "g1", ID: "fix-3"}, nil)
		if err != nil {
			return false
		}
		lands := runsAt(rows, "land")
		return len(lands) > 0 && lands[0].Status != "running"
	})
	lands := runsAt(f.runs("fix-3"), "land")
	value := releaseValue(t, lands[0])
	if !value.FixLimit || value.AddedTask != "" {
		t.Fatal(lands[0].Result)
	}
	tasks, err := f.db.Tasks(f.ctx, "g1")
	if err != nil || len(tasks) != 4 {
		t.Fatalf("fourth fix added: %+v %v", tasks, err)
	}
	checkLandLimitInbox(t, f)
	for i := 0; i < 3; i++ {
		f.tick()
	}
	f.waitJobs()
	if got := len(runsAt(f.runs("fix-3"), "land")); got != 1 {
		t.Fatalf("unchanged fix limit retried: %d", got)
	}
}

func checkLandLimitInbox(t *testing.T, f *fixture) {
	messages, err := f.db.OperatorMessages(f.ctx, graph.TaskRef{GoalID: "g1", ID: "fix-3"})
	if err != nil || len(messages) != 1 || !strings.Contains(messages[0].Payload, "fix_limit") {
		t.Fatalf("Maestro inbox: %+v %v", messages, err)
	}
	land := runsAt(f.runs("fix-3"), "land")[0]
	handed, err := f.db.MaestroHandedOver(f.ctx, land)
	if err != nil || !handed {
		t.Fatalf("limit not handed to a person: %v %v", handed, err)
	}
	notices, err := f.db.MaestroNotices(f.ctx, "g1")
	if err != nil || len(notices) != 1 || (!notices[0].Limit && notices[0].Action != "escalate") {
		t.Fatalf("Maestro inbox notice: %+v %v", notices, err)
	}
	packet, err := f.e.maestroPacket(f.ctx, f.task("fix-3"), f.runs("fix-3"))
	if err != nil {
		t.Fatal(err)
	}
	requireText(t, packet, "fix_limit", "Human decision required")
}

func TestE2EFixTaskDoesNotBlockOtherGoals(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	f.provider.set("/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		return passReview(), nil
	})
	holding := make(chan struct{})
	entered := make(chan struct{})
	f.provider.set("fix-1/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		select {
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		case <-holding:
		}
		return findingSubmit(), nil
	})
	enableRelease(f)
	landOnce(f)
	f.until(func() bool {
		select {
		case <-entered:
			return true
		default:
			return false
		}
	})
	other := graph.Task{GoalID: "g2", ID: "t2", Title: "Independent Task", Spec: "Write t2.txt", Touches: []string{"t2.txt"}, Status: graph.ReadyStatus}
	if err := f.db.AddGoal(f.ctx, graph.Goal{ID: "g2", Title: "Other Goal", Spec: "Independent", Issue: 9}, []graph.Task{other}, nil); err != nil {
		t.Fatal(err)
	}
	f.until(func() bool { goal, err := f.db.Goal(f.ctx, "g2"); return err == nil && goal.LandedCommit != "" })
	if f.task("fix-1").Status != graph.Running {
		t.Fatal("fix Task was not running while other Goal landed")
	}
	close(holding)
	f.until(func() bool { return f.task("fix-1").Status == graph.Done })
}

func TestSyncReviewIncludesEditsOutsideConflictFiles(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	head := f.task("t1").MergedCommit
	moveRemoteMain(f, "t1.txt")
	first := syncScript(t, f, "implemented\nexternal main change\n")
	f.provider.set("sync-1/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return first(ctx, req, n)
		}
		return response(toolCall("write_file", map[string]any{"path": "outside.txt", "content": "added in fix round\n"}), toolCall("submit", map[string]any{"summary": "Address sync review", "tests_run": []string{}, "dispositions": []map[string]any{{"finding": 1, "action": "fixed", "reason": "added outside file"}}})), nil
	})
	f.provider.set("sync-1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		if n == 1 {
			requireText(t, req.Items[0].Text, "## Changes outside conflict files\noutside.txt", "# Changes outside declared touches")
			if strings.Contains(req.Items[0].Text, "@@") {
				t.Error("fix-round packet contains diff body")
			}
			return response(syncDiffCall("outside", head, "outside.txt")), nil
		}
		requireText(t, syncDiffOutput(t, req, "outside"), "@@", "+added in fix round")
		return passReview(), nil
	})
	enableRelease(f)
	landOnce(f)
	f.until(func() bool { return f.task("sync-1").Status == graph.Done })
	if f.provider.count("sync-1/reviewer") != 3 {
		t.Fatal("sync fix round did not read outside changes with the tool")
	}
}

func TestLandTouchesBoundAndIDs(t *testing.T) {
	t.Parallel()
	var files []string
	for n := 0; n < 80; n++ {
		files = append(files, fmt.Sprintf("core/p%d/file.go", n))
	}
	got := landTouches(files)
	if len(got) > 50 || len(got) == 0 {
		t.Fatalf("touches %v", got)
	}
	for _, file := range files {
		if !graph.TouchesOverlap([]string{file}, got) {
			t.Fatalf("file omitted %s", file)
		}
	}
	files = nil
	for n := 0; n < 80; n++ {
		files = append(files, fmt.Sprintf("file%d.go", n))
	}
	got = landTouches(files)
	if len(got) != 1 || got[0] != "." {
		t.Fatal(got)
	}
	id := landTaskID([]graph.Task{{ID: "fix-2"}, {ID: "sync-1"}}, "fix")
	if id != "fix-1" {
		t.Fatal(id)
	}
}

func TestSyncTaskRejectsMarkersBeforeGate(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	main := moveRemoteMain(f, "t1.txt")
	f.provider.set("sync-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("submit", map[string]any{"summary": "Unresolved", "tests_run": []string{}})), nil
		}
		requireText(t, requestText(req), "# Conflict markers left")
		return writeSubmit("t1.txt", "implemented\nexternal main change\n"), nil
	})
	enableRelease(f)
	landOnce(f)
	f.until(func() bool { return f.task("sync-1").Status == graph.Done })
	captures := runsAt(f.runs("sync-1"), "capture")
	if len(captures) != 2 || captures[0].Failure != graph.ConflictUnresolved {
		t.Fatalf("captures %+v", captures)
	}
	var result struct {
		Continue struct {
			Base string `json:"base"`
		} `json:"continue"`
	}
	if err := json.Unmarshal([]byte(captures[0].Result), &result); err != nil || result.Continue.Base != main {
		t.Fatalf("lost main after unresolved markers: %s %v", captures[0].Result, err)
	}
	gates := runsAt(f.runs("sync-1"), "gate")
	if len(gates) != 1 || filepath.Base(gates[0].Worktree) == "land" {
		t.Fatalf("unresolved tree gated: %+v", gates)
	}
}
