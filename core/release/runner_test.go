package release

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type testClock struct{}

func (testClock) Now() time.Time { return time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC) }
func (testClock) WithTimeout(ctx context.Context, _ time.Duration) (context.Context, context.CancelFunc) {
	return context.WithCancel(ctx)
}

type testHost struct {
	s                                   *store.Store
	admit                               bool
	report                              gate.Report
	output                              string
	review                              agent.Review
	usage                               store.Usage
	reviewErr                           error
	gateCalls, reviewCalls, finishCalls int
	packet                              string
	finished                            Run
	cause                               error
	removed                             []string
	pushed                              []bool
}

func (h *testHost) CanStart() bool { return h.admit }
func (h *testHost) Gate(_ context.Context, _ *Run) (gate.Report, string, error) {
	h.gateCalls++
	return h.report, h.output, nil
}
func (h *testHost) Review(_ context.Context, _ *Run, packet string) (agent.Review, store.Usage, error) {
	h.reviewCalls++
	h.packet = packet
	return h.review, h.usage, h.reviewErr
}
func (h *testHost) Finish(ctx context.Context, r *Run, cause error) error {
	h.finishCalls++
	h.finished, h.cause = *r, cause
	data, err := json.Marshal(r.Result)
	if err != nil {
		return err
	}
	status, failure := "succeeded", graph.Failure("")
	if cause != nil {
		var runErr *agent.RunError
		if !errors.As(cause, &runErr) {
			return fmt.Errorf("unexpected cause: %w", cause)
		}
		status, failure = "failed", graph.Failure(runErr.Failure)
	}
	return h.s.FinishRun(ctx, r.RunID, status, failure, string(data), r.Usage, testClock{}.Now())
}
func (h *testHost) RemoveTree(_ context.Context, path string) error {
	h.removed = append(h.removed, path)
	return nil
}
func (h *testHost) PushState(failed bool) { h.pushed = append(h.pushed, failed) }

type testGit struct {
	added []string
}

func (*testGit) Head(context.Context) (string, error)                     { return "head", nil }
func (*testGit) Upstream(context.Context, string) (string, bool, error)   { return "origin", true, nil }
func (*testGit) Push(context.Context, string, string) error               { return nil }
func (*testGit) PushCommit(context.Context, string, string, string) error { return nil }
func (*testGit) Fetch(_ context.Context, remote, branch string) (gitops.CommandResult, error) {
	return gitops.CommandResult{Argv: []string{"git", "fetch", "--", remote, branch}, Stdout: "not stored", Stderr: "not stored"}, nil
}
func (*testGit) MergeBase(_ context.Context, a, b string) (string, gitops.CommandResult, error) {
	if a == b {
		return "remote", gitops.CommandResult{}, nil
	}
	return "base", gitops.CommandResult{}, nil
}
func (*testGit) RevList(context.Context, string, string) ([]string, gitops.CommandResult, error) {
	return []string{"head"}, gitops.CommandResult{}, nil
}
func (*testGit) IsAncestor(context.Context, string, string) (bool, error) { return false, nil }
func (g *testGit) AddWorktree(_ context.Context, path, branch, head string) error {
	g.added = append(g.added, path, branch, head)
	return nil
}
func (*testGit) DiffStat(context.Context, string, string) ([]byte, error) {
	return []byte("diff stat\n"), nil
}
func (*testGit) BranchHead(context.Context, string) (string, bool, error) { return "", false, nil }
func (*testGit) AdvanceBranch(context.Context, string, string, string) (gitops.CommandResult, error) {
	return gitops.CommandResult{Argv: []string{"git", "update-ref", "refs/heads/release"}, ExitCode: 0}, nil
}

type testHosting struct {
	calls   []string
	comment string
}

func (h *testHosting) record(name string) []gitops.CommandResult {
	h.calls = append(h.calls, name)
	return []gitops.CommandResult{{Argv: []string{"gh", "pr", name}, Stdout: "stdout " + name, Stderr: "stderr " + name}}
}
func (h *testHosting) OpenPR(context.Context, string, string) (int, string, bool, bool, []gitops.CommandResult, error) {
	return 7, "https://example.test/pull/7", false, true, h.record("list"), nil
}
func (h *testHosting) CreatePR(context.Context, string, string, string, string) (int, string, []gitops.CommandResult, error) {
	return 7, "https://example.test/pull/7", h.record("create"), nil
}
func (h *testHosting) CommentPR(_ context.Context, _ int, path string) ([]gitops.CommandResult, error) {
	data, err := os.ReadFile(path)
	h.comment = string(data)
	return h.record("comment"), err
}
func (h *testHosting) PRHead(context.Context, int) (string, []gitops.CommandResult, error) {
	return "head", h.record("view"), nil
}
func (h *testHosting) ReadyPR(context.Context, int) ([]gitops.CommandResult, error) {
	return h.record("ready"), nil
}
func (h *testHosting) MergePR(context.Context, int, string) (string, []gitops.CommandResult, error) {
	return "merged", h.record("merge"), nil
}

func newRunner(t *testing.T) (*Runner, *testHost, *testHosting) {
	s, err := store.Open(filepath.Join(t.TempDir(), "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	for _, row := range []struct {
		goal string
		ids  []string
	}{{"g1", []string{"a", "b"}}, {"g2", []string{"c"}}} {
		var tasks []graph.Task
		for _, id := range row.ids {
			tasks = append(tasks, graph.Task{GoalID: row.goal, ID: id, Title: id, Spec: "task spec", Status: graph.ReadyStatus})
		}
		if err := s.AddGoal(context.Background(), graph.Goal{ID: row.goal, Title: row.goal, Spec: "goal spec"}, tasks, nil); err != nil {
			t.Fatal(err)
		}
	}
	h := &testHost{s: s, admit: true, report: gate.Report{Passed: true}, output: "ok\n", review: agent.Review{Verdict: "pass"}, usage: store.Usage{Input: 17, Output: 5, CachedInput: 3}}
	hosting := &testHosting{}
	rn := &Runner{Store: s, Git: &testGit{}, Hosting: hosting, Clock: testClock{}, Logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), Host: h, ProjectPath: t.TempDir(), Branch: "main", ReleaseBranch: "release", State: &State{}}
	return rn, h, hosting
}

func finishTask(t *testing.T, rn *Runner, goal, id string, record bool) graph.Task {
	ctx := context.Background()
	ref := graph.TaskRef{GoalID: goal, ID: id}
	for _, event := range []graph.Event{{Kind: graph.AttemptStarted}, {Kind: graph.AttemptMerged, Commit: "head"}} {
		task, err := rn.Store.Task(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		tr, err := graph.Next(task, event)
		if err != nil {
			t.Fatal(err)
		}
		if err := rn.Store.ApplyTransition(ctx, ref, tr, rn.Clock.Now()); err != nil {
			t.Fatal(err)
		}
	}
	task, err := rn.Store.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	if record {
		addRun(t, rn, task, "merge", "")
	}
	return task
}

func addRun(t *testing.T, rn *Runner, task graph.Task, stage string, failure graph.Failure) int64 {
	ctx := context.Background()
	id, err := rn.Store.StartRun(ctx, store.Run{GoalID: task.GoalID, TaskID: task.ID, Attempt: task.Attempt, Round: 1, Stage: stage, StartedAt: rn.Clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	status := "succeeded"
	if failure != "" {
		status = "failed"
	}
	if err := rn.Store.FinishRun(ctx, id, status, failure, "{}", store.Usage{}, rn.Clock.Now()); err != nil {
		t.Fatal(err)
	}
	return id
}

func assertNext(t *testing.T, rn *Runner, busy, want bool) Target {
	target, ok, err := rn.Next(context.Background(), busy)
	if err != nil || ok != want {
		t.Fatalf("Next = %+v, %v, %v; want start %v", target, ok, err, want)
	}
	if !ok && !reflect.DeepEqual(target, Target{}) {
		t.Fatalf("unexpected target: %+v", target)
	}
	return target
}

func TestNextObservesEveryTick(t *testing.T) {
	t.Run("paused_and_retry", func(t *testing.T) {
		rn, host, hosting := newRunner(t)
		rn.Hosting = nil
		assertNext(t, rn, false, false)
		if !reflect.DeepEqual(*rn.State, State{}) {
			t.Fatalf("disabled state: %+v", rn.State)
		}
		rn.Hosting = hosting
		rn.ReleaseBranch = ""
		assertNext(t, rn, false, false)
		if !reflect.DeepEqual(*rn.State, State{}) {
			t.Fatalf("disabled branch state: %+v", rn.State)
		}
		rn.ReleaseBranch = "release"
		finishTask(t, rn, "g1", "a", true)
		finishTask(t, rn, "g1", "b", true)
		assertNext(t, rn, false, false)
		if rn.State.finishedGoals == nil || rn.State.pending {
			t.Fatalf("unfinished state: %+v", rn.State)
		}
		last := finishTask(t, rn, "g2", "c", true)
		host.admit = false
		assertNext(t, rn, false, false)
		if !rn.State.pending || !rn.State.changed {
			t.Fatalf("lost paused trigger: %+v", rn.State)
		}
		host.admit = true
		assertNext(t, rn, true, false)
		if !rn.State.pending {
			t.Fatal("busy lost trigger")
		}
		target := assertNext(t, rn, false, true)
		if !reflect.DeepEqual(target.Task, last) || target.Head != "head" {
			t.Fatalf("target: %+v; latest %+v", target, last)
		}
		assertNext(t, rn, false, false)
		for _, failure := range []graph.Failure{graph.ProviderUnavailable, graph.ProviderRejected} {
			id := addRun(t, rn, last, "release", failure)
			if rn.State.pending {
				t.Fatal("retry test has pending trigger")
			}
			assertNext(t, rn, false, true)
			if rn.State.retried != id {
				t.Fatalf("retried = %d; want %d", rn.State.retried, id)
			}
			assertNext(t, rn, false, false)
		}
	})
	t.Run("zero_state_and_reset", func(t *testing.T) {
		rn, host, _ := newRunner(t)
		finishTask(t, rn, "g1", "a", true)
		finishTask(t, rn, "g1", "b", true)
		finishTask(t, rn, "g2", "c", true)
		assertNext(t, rn, false, false)
		if err := rn.Reset(context.Background()); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(host.removed, []string{rn.Path()}) {
			t.Fatalf("reset removals: %v", host.removed)
		}
		assertNext(t, rn, false, true)
		assertNext(t, rn, false, false)
	})
	t.Run("no_merged_task", func(t *testing.T) {
		rn, _, _ := newRunner(t)
		finishTask(t, rn, "g1", "a", false)
		finishTask(t, rn, "g1", "b", false)
		finishTask(t, rn, "g2", "c", false)
		var log bytes.Buffer
		rn.Logger = slog.New(slog.NewTextHandler(&log, nil))
		if err := rn.Reset(context.Background()); err != nil {
			t.Fatal(err)
		}
		assertNext(t, rn, false, false)
		assertNext(t, rn, false, false)
		if strings.Count(log.String(), "\n") != 1 || !strings.Contains(log.String(), `level=INFO msg="release skipped: no merged Task" stage=release`) {
			t.Fatalf("log: %s", log.String())
		}
	})
}

func releaseTarget(t *testing.T, rn *Runner) Target {
	finishTask(t, rn, "g1", "a", true)
	finishTask(t, rn, "g1", "b", true)
	return Target{Task: finishTask(t, rn, "g2", "c", true), Head: "head"}
}

func TestRunPassesAndMerges(t *testing.T) {
	rn, host, hosting := newRunner(t)
	target := releaseTarget(t, rn)
	var started []int64
	if err := rn.Release(context.Background(), target, func(id int64) { started = append(started, id) }); err != nil {
		t.Fatal(err)
	}
	verdict := "pass"
	want := &Result{PR: 7, URL: "https://example.test/pull/7", Head: "head", Gate: "pass", Verdict: &verdict, MergedCommit: "merged"}
	if host.finishCalls != 1 || host.cause != nil || !reflect.DeepEqual(host.finished.Result, want) || host.finished.Usage != host.usage {
		t.Fatalf("finish: %+v, %v", host.finished, host.cause)
	}
	if !reflect.DeepEqual(started, []int64{host.finished.RunID}) {
		t.Fatalf("started: %v", started)
	}
	if !reflect.DeepEqual(host.removed, []string{rn.Path(), rn.Path()}) {
		t.Fatalf("removals: %v", host.removed)
	}
	if !reflect.DeepEqual(rn.Git.(*testGit).added, []string{rn.Path(), "", "head"}) {
		t.Fatalf("worktree: %v", rn.Git.(*testGit).added)
	}
	if !reflect.DeepEqual(host.pushed, []bool{false}) {
		t.Fatalf("push state: %v", host.pushed)
	}
	if host.gateCalls != 1 || host.reviewCalls != 1 || !strings.Contains(host.packet, "ok\n") || !strings.Contains(host.packet, "head: head") {
		t.Fatalf("gate/review: %+v", host)
	}
	if !reflect.DeepEqual(hosting.calls, []string{"list", "comment", "view", "merge"}) {
		t.Fatalf("hosting calls: %v", hosting.calls)
	}
	assertStoredRun(t, rn, host, target, "")
	assertPassEvents(t, rn, host.finished.RunID)
}

func assertStoredRun(t *testing.T, rn *Runner, host *testHost, target Target, failure graph.Failure) {
	run, err := rn.Store.LatestReleaseRun(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	status := "succeeded"
	if failure != "" {
		status = "failed"
	}
	data, err := json.Marshal(host.finished.Result)
	if err != nil {
		t.Fatal(err)
	}
	want := store.Run{ID: host.finished.RunID, GoalID: target.Task.GoalID, TaskID: target.Task.ID, Attempt: target.Task.Attempt, Round: 1, Stage: "release", Status: status, Failure: failure, BaseCommit: "base", CandidateCommit: "head", Worktree: rn.Path(), Usage: host.finished.Usage, Result: string(data), StartedAt: rn.Clock.Now(), FinishedAt: rn.Clock.Now()}
	if !reflect.DeepEqual(run, want) {
		t.Fatalf("stored run: %+v; want %+v", run, want)
	}
	wantFinish := Run{Task: target.Task, Round: 1, RunID: run.ID, Worktree: rn.Path(), Base: "base", Candidate: "head", Result: host.finished.Result, Usage: host.finished.Usage}
	if !reflect.DeepEqual(host.finished, wantFinish) {
		t.Fatalf("finish snapshot: %+v; want %+v", host.finished, wantFinish)
	}
}

type eventValue struct{ kind, payload string }

func assertPassEvents(t *testing.T, rn *Runner, runID int64) {
	var want []eventValue
	note := func(step string) { want = append(want, eventValue{"note", `{"release_step":"` + step + `"}`}) }
	record := func(argv []string, name string) {
		call, _ := json.Marshal(map[string]any{"argv": argv})
		result := map[string]any{"argv": argv, "exit_code": 0}
		if name != "" {
			result["stdout"], result["stderr"] = "stdout "+name, "stderr "+name
		}
		data, _ := json.Marshal(result)
		want = append(want, eventValue{"tool_call", string(call)}, eventValue{"tool_result", string(data)})
	}
	note("push")
	record([]string{"git", "push", "--", "origin", "main"}, "")
	record([]string{"git", "fetch", "--", "origin", "release"}, "")
	record([]string{"git", "push", "--", "origin", "head:refs/heads/theora-release"}, "")
	note("gate")
	note("pr")
	record([]string{"gh", "pr", "list"}, "list")
	note("review")
	note("comment")
	record([]string{"gh", "pr", "comment"}, "comment")
	note("merge")
	record([]string{"gh", "pr", "view"}, "view")
	record([]string{"gh", "pr", "merge"}, "merge")
	record([]string{"git", "fetch", "--", "origin", "release"}, "")
	record([]string{"git", "update-ref", "refs/heads/release"}, "")
	events, err := rn.Store.Events(context.Background(), runID)
	if err != nil {
		t.Fatal(err)
	}
	var got []eventValue
	for _, event := range events {
		got = append(got, eventValue{event.Kind, event.Payload})
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("events:\n%+v\nwant:\n%+v", got, want)
	}
}

func TestRunGateFailOpensFixGoal(t *testing.T) {
	for _, count := range []int{0, 3} {
		t.Run(fmt.Sprintf("prior_%d", count), func(t *testing.T) {
			rn, host, hosting := newRunner(t)
			target := releaseTarget(t, rn)
			host.report.Passed = false
			for i := 1; i <= count; i++ {
				id := fmt.Sprintf("fix-7-%d", i)
				if err := rn.Store.AddGoal(context.Background(), graph.Goal{ID: id}, nil, nil); err != nil {
					t.Fatal(err)
				}
			}
			if err := rn.Release(context.Background(), target, func(int64) {}); err != nil {
				t.Fatal(err)
			}
			out := host.finished.Result
			if host.finishCalls != 1 || host.cause != nil || host.reviewCalls != 0 || out.Gate != "fail" || out.Verdict != nil {
				t.Fatalf("finish: %+v; cause %v; reviews %d", out, host.cause, host.reviewCalls)
			}
			assertFixGoal(t, rn, out, count)
			if !reflect.DeepEqual(hosting.calls, []string{"list", "comment"}) {
				t.Fatalf("unexpected merge: %v", hosting.calls)
			}
			assertStoredRun(t, rn, host, target, "")
		})
	}
}

func assertFixGoal(t *testing.T, rn *Runner, out *Result, count int) {
	ids, err := rn.Store.GoalIDsWithPrefix(context.Background(), "fix-7-")
	if err != nil {
		t.Fatal(err)
	}
	if count == 0 {
		if len(ids) != 1 || out.FixGoal != ids[0] || out.FixLimit {
			t.Fatalf("fix Goal: %+v; ids %v", out, ids)
		}
		tasks, err := rn.Store.Tasks(context.Background(), ids[0])
		if err != nil || len(tasks) != 1 {
			t.Fatalf("fix tasks: %+v, %v", tasks, err)
		}
	} else if len(ids) != 3 || !out.FixLimit || out.FixGoal != "" {
		t.Fatalf("fix limit: %+v; ids %v", out, ids)
	}
}

func TestRunProviderRejectedReachesFinish(t *testing.T) {
	rn, host, hosting := newRunner(t)
	target := releaseTarget(t, rn)
	cause := &agent.RunError{Failure: string(graph.ProviderRejected), Cause: errors.New("denied")}
	host.reviewErr = cause
	if err := rn.Release(context.Background(), target, func(int64) {}); err != nil {
		t.Fatal(err)
	}
	if host.finishCalls != 1 || host.cause != cause || host.finished.Usage != host.usage || host.reviewCalls != 1 {
		t.Fatalf("finish: %+v; cause %v", host.finished, host.cause)
	}
	if !reflect.DeepEqual(host.removed, []string{rn.Path(), rn.Path()}) {
		t.Fatalf("removals: %v", host.removed)
	}
	if !reflect.DeepEqual(hosting.calls, []string{"list"}) {
		t.Fatalf("calls after rejection: %v", hosting.calls)
	}
	assertStoredRun(t, rn, host, target, graph.ProviderRejected)
}
