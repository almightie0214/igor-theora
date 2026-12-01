package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestCLIWorkDir(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"http", "primary", "fallback"} {
		t.Run("review/"+mode, parallelFixtureBubble(func(t *testing.T) { checkCLIReviewDir(t, mode) }))
		t.Run("implement/"+mode, parallelFixtureBubble(func(t *testing.T) { checkCLIImplementDir(t, mode) }))
	}
	t.Run("cause", parallelFixtureBubble(checkCLICauseDir))
	t.Run("advisor-request-snapshot", parallelFixtureBubble(checkCLIAdvisorDir))
	t.Run("advisor-cancel-queued", parallelFixtureBubble(checkCLIAdvisorCancel))
	t.Run("advisor-snapshot-error", parallelFixtureBubble(checkCLIAdvisorSnapshotError))
	for _, mode := range []string{"http", "primary", "fallback", "head-error"} {
		t.Run("design-review/"+mode, parallelFixtureBubble(func(t *testing.T) { checkCLIDesignDir(t, mode) }))
	}
	for _, original := range []bool{false, true} {
		t.Run(fmt.Sprintf("goal-review/original=%t", original), parallelFixtureBubble(func(t *testing.T) { checkCLIGoalDir(t, original) }))
	}
	t.Run("grade", parallelFixtureBubble(checkCLIGradeDir))
	t.Run("retro", parallelFixtureBubble(checkCLIRetroDir))
	t.Run("curator", parallelFixtureBubble(checkCLICuratorDir))
	t.Run("delegate-settings-change", parallelFixtureBubble(checkCLIDelegateReload))
	for _, mode := range []string{"provider", "cancel", "checkout"} {
		t.Run("cleanup/"+mode, parallelFixtureBubble(func(t *testing.T) { checkCLIFailureCleanup(t, mode) }))
	}
}

func cliTestRole(role Role, mode string) Role {
	switch mode {
	case "primary":
		role.Provider = "agy"
	case "fallback":
		role.Fallback = []codex.Target{{Provider: "claudecode", Model: "cli", ContextTokens: 166667}}
	}
	return role
}

func cliPath(f *fixture, req codex.Request) string {
	return filepath.Join(f.dir, ".theora", "tmp", "run-"+req.RunID+"-cli")
}

func cliCheckoutHead(ctx context.Context, git Git, path string) (string, error) {
	head, err := git.Local(ctx, path, "rev-parse", "--verify", "HEAD^{commit}")
	return strings.TrimSpace(head), err
}

func checkCLITree(t *testing.T, f *fixture, req codex.Request, commit string) {
	t.Helper()
	want := cliPath(f, req)
	if req.CLI == nil || req.CLI.Dir != want {
		t.Errorf("CLI dir = %+v, want %s", req.CLI, want)
		return
	}
	head, err := cliCheckoutHead(context.Background(), f.git, want)
	if err != nil || head != commit {
		t.Errorf("CLI revision = %s, %v; want %s", head, err, commit)
	}
	wantCall := fmt.Sprintf("AddWorktree [%s  %s]", want, commit)
	if !slices.Contains(f.calls("AddWorktree"), wantCall) {
		t.Errorf("missing detached addition %s", wantCall)
	}
}

func checkCLIClean(t *testing.T, f *fixture, req codex.Request) {
	t.Helper()
	path := cliPath(f, req)
	if !slices.Contains(f.calls("RemoveWorktree"), fmt.Sprintf("RemoveWorktree [%s ]", path)) {
		t.Error("CLI worktree not removed", path)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("CLI worktree survived", path, err)
	}
}

func checkCLIReviewDir(t *testing.T, mode string) {
	f := newFixture(t, oneTask(), nil)
	f.deps.Roles.Reviewer = cliTestRole(f.deps.Roles.Reviewer, mode)
	f.e = New(f.deps)
	requests := make(chan codex.Request, 2)
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		run, err := f.db.LastRun(f.ctx, graph.TaskRef{GoalID: "G-1", ID: "T-1"}, "review")
		if err != nil {
			return codex.Response{}, err
		}
		if mode != "http" {
			checkCLITree(t, f, req, run.CandidateCommit)
		}
		if n == 0 {
			requests <- req
			if mode != "http" {
				// A native relative write must not change the tree seen by Theora's read_file.
				if err := os.WriteFile(filepath.Join(req.CLI.Dir, "t1.txt"), []byte("native edit"), 0600); err != nil {
					return codex.Response{}, err
				}
			}
			return response(toolCall("read_file", map[string]any{"path": "t1.txt"})), nil
		}
		out := producerOutput(req, "read_file")
		if !strings.Contains(out, "implemented") || strings.Contains(out, "native edit") {
			t.Error("Theora tool boundary changed", out)
		}
		return passReview(), nil
	})
	f.done()
	req := awaitSignal(t, f.waitCtx, requests)
	if mode == "http" {
		for _, call := range f.calls("AddWorktree") {
			if strings.Contains(call, "-cli ") {
				t.Error("HTTP chain created CLI worktree", call)
			}
		}
	} else {
		checkCLIClean(t, f, req)
	}
}

func checkCLIImplementDir(t *testing.T, mode string) {
	f := newFixture(t, oneTask(), nil)
	f.deps.Roles.Implementer = cliTestRole(f.deps.Roles.Implementer, mode)
	f.e = New(f.deps)
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		run, err := f.db.LastRun(f.ctx, graph.TaskRef{GoalID: "G-1", ID: "T-1"}, "implement")
		if err != nil {
			return codex.Response{}, err
		}
		if req.CLI == nil || req.CLI.Dir != run.Worktree {
			t.Errorf("writer CLI dir = %+v, task worktree = %s", req.CLI, run.Worktree)
		}
		delegate := slices.ContainsFunc(req.Tools, func(tool codex.ToolSpec) bool { return tool.Name == "delegate" })
		if delegate != (mode == "http") {
			t.Error("wrong delegate availability", mode, delegate)
		}
		return writeSubmit("t1.txt", "implemented\n"), nil
	})
	f.done()
	for _, call := range f.calls("AddWorktree") {
		if strings.Contains(call, "-cli ") {
			t.Error("writer created CLI checkout", call)
		}
	}
}

func checkCLICauseDir(t *testing.T) {
	f := newCauseFixture(t)
	f.deps.Roles.Reviewer = cliTestRole(f.deps.Roles.Reviewer, "fallback")
	f.e = New(f.deps)
	requests := make(chan codex.Request, 1)
	f.provider.set("T-1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "initial\n"), nil
		}
		return response(toolCall("write_file", map[string]string{"path": "t1.txt", "content": "submitted tree\n"}), causeSubmit("fixed")), nil
	})
	reviews := 0
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if strings.Contains(req.Items[0].Text, "# Cause check") {
			child, err := f.db.LastRun(f.ctx, lanesRef(), "review")
			if err != nil {
				return codex.Response{}, err
			}
			head, err := cliCheckoutHead(f.ctx, f.git, req.CLI.Dir)
			if err != nil {
				return codex.Response{}, err
			}
			checkCLITree(t, f, req, head)
			parents, err := f.git.CommitParents(f.ctx, head)
			if err != nil {
				return codex.Response{}, err
			}
			if !slices.Equal(parents, []string{f.base}) {
				t.Error("snapshot parent is not attempt base", parents)
			}
			if !slices.Contains(f.calls("SnapshotCommit"), fmt.Sprintf("SnapshotCommit [%s %s]", child.CandidateCommit, f.base)) {
				t.Error("cause did not snapshot submitted tree")
			}
			data, err := os.ReadFile(filepath.Join(req.CLI.Dir, "t1.txt"))
			if err != nil || string(data) != "submitted tree\n" {
				t.Error("cause revision", string(data), err)
			}
			requests <- req
			return causeReply(true), nil
		}
		reviews++
		if reviews == 1 {
			return response(toolCall("submit_review", agent.Review{Verdict: "changes_requested", Summary: "Fix", Findings: causeFindings(), Prior: []agent.PriorFinding{}})), nil
		}
		return passReview(1, 2), nil
	})
	f.done()
	req := awaitSignal(t, f.waitCtx, requests)
	checkCLIClean(t, f, req)
	children := causeChildren(t, f)
	if len(children) != 1 || children[0].Status != "succeeded" {
		t.Fatal("cause did not finish", children)
	}
}

func checkCLIAdvisorDir(t *testing.T) {
	f, a, spec, q := advisorFixture(t)
	f.e.deps.Roles.Reviewer = cliTestRole(f.e.deps.Roles.Reviewer, "primary")
	first := advisorSource(t, f, a, "question", "first")
	second := advisorSource(t, f, a, "question", "second")
	entered, release := make(chan struct{}), make(chan struct{})
	requests := make(chan codex.Request, 2)
	f.provider.set("T-1/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
		}
		head, err := cliCheckoutHead(ctx, f.git, req.CLI.Dir)
		if err != nil {
			return codex.Response{}, err
		}
		checkCLITree(t, f, req, head)
		parents, err := f.git.CommitParents(ctx, head)
		if err != nil {
			return codex.Response{}, err
		}
		if !slices.Equal(parents, []string{a.base}) {
			t.Error("advisor snapshot parent", parents)
		}
		data, err := os.ReadFile(filepath.Join(req.CLI.Dir, "t1.txt"))
		want, id := "first snapshot", first.ID
		if n == 1 {
			want, id = "second snapshot", second.ID
		}
		if err != nil || string(data) != want {
			t.Error("advisor lost request-time content", string(data), want, err)
		}
		requests <- req
		return advisorReply(id, "answer"), nil
	})
	writeCLIFile(t, a.worktree, "t1.txt", "first snapshot")
	if _, err := spec.RequestAdvice(f.ctx, first); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, f.waitCtx, entered)
	writeCLIFile(t, a.worktree, "t1.txt", "second snapshot")
	if _, err := spec.RequestAdvice(f.ctx, second); err != nil {
		t.Fatal(err)
	}
	writeCLIFile(t, a.worktree, "t1.txt", "changed after requests")
	close(release)
	if _, err := spec.Join(f.ctx); err != nil {
		t.Fatal(err)
	}
	q.close()
	for range 2 {
		checkCLIClean(t, f, awaitSignal(t, f.waitCtx, requests))
	}
	for _, child := range laneRows(t, f, a.runID) {
		if child.Status != "succeeded" {
			t.Fatal(child)
		}
	}
}

func checkCLIAdvisorCancel(t *testing.T) {
	f, a, spec, q := advisorFixture(t)
	f.e.deps.Roles.Reviewer = cliTestRole(f.e.deps.Roles.Reviewer, "primary")
	first := advisorSource(t, f, a, "question", "first")
	second := advisorSource(t, f, a, "question", "queued")
	entered := make(chan struct{})
	f.provider.set("T-1/reviewer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	if _, err := spec.RequestAdvice(f.ctx, first); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, f.waitCtx, entered)
	if _, err := spec.RequestAdvice(f.ctx, second); err != nil {
		t.Fatal(err)
	}
	q.close()
	children := laneRows(t, f, a.runID)
	if len(children) != 2 || f.provider.count("T-1/reviewer") != 1 {
		t.Fatal("queued child ran", children)
	}
	for _, child := range children {
		if child.Status != "interrupted" {
			t.Error("cancel left open child", child)
		}
		checkCLIClean(t, f, codex.Request{RunID: fmt.Sprint(child.ID)})
	}
}

type cliSnapshotFailure struct{ Git }

func (g cliSnapshotFailure) SnapshotCommit(context.Context, string, string) (string, error) {
	return "", fmt.Errorf("snapshot object write failed")
}

func checkCLIAdvisorSnapshotError(t *testing.T) {
	f, a, spec, _ := advisorFixture(t)
	f.e.deps.Roles.Reviewer = cliTestRole(f.e.deps.Roles.Reviewer, "primary")
	f.e.deps.Git = cliSnapshotFailure{Git: f.git}
	request := advisorSource(t, f, a, "question", "snapshot fails")
	id, err := spec.RequestAdvice(f.ctx, request)
	if id != 0 || err == nil || !strings.Contains(err.Error(), "snapshot object write failed") {
		t.Fatal("snapshot error lost", id, err)
	}
	children := laneRows(t, f, a.runID)
	if len(children) != 1 || children[0].Status != "failed" || !strings.Contains(children[0].Result, "snapshot object write failed") {
		t.Fatal("preparation failure left child open", children)
	}
	if f.provider.count("T-1/reviewer") != 0 {
		t.Fatal("failed snapshot reached provider")
	}
}

func writeCLIFile(t *testing.T, dir, file, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

// WorktreeHead is for engine worktrees, not the user's checkout or run tmp trees.
// Keep this strict boundary local until the independent designBase defect is fixed.
type cliStrictGit struct {
	Git
	project string
}

func (g cliStrictGit) WorktreeHead(ctx context.Context, path string) (string, error) {
	if filepath.Dir(filepath.Clean(path)) != filepath.Join(g.project, ".theora", "worktrees") {
		return "", errors.New("worktree must be a direct child of .theora/worktrees")
	}
	return g.Git.WorktreeHead(ctx, path)
}

func (g cliStrictGit) Bind(ctx context.Context, branch string) (Git, error) {
	bound, err := g.Git.Bind(ctx, branch)
	g.Git = bound
	return g, err
}

type cliCheckoutHeadFailure struct{ Git }

func (g cliCheckoutHeadFailure) Local(ctx context.Context, path string, args ...string) (string, error) {
	if slices.Equal(args, []string{"rev-parse", "--verify", "HEAD^{commit}"}) {
		return "", errors.New("checkout HEAD read failed")
	}
	return g.Git.Local(ctx, path, args...)
}

func checkCLIDesignDir(t *testing.T, mode string) {
	f := newDesignFixture(t, nil)
	f.e.deps.Git = cliStrictGit{Git: f.git, project: f.dir}
	roleMode := mode
	if mode == "head-error" {
		roleMode = "primary"
		f.e.deps.Git = cliCheckoutHeadFailure{Git: f.e.deps.Git}
	}
	f.e.deps.Roles.Reviewer = cliTestRole(f.e.deps.Roles.Reviewer, roleMode)
	// Keep both the bound branch and integration head behind the user's detached HEAD.
	head := f.commit(map[string]string{"checkout.txt": "user HEAD"})
	f.resetHead(f.base)
	if _, err := f.git.Local(f.ctx, f.dir, "checkout", "--detach", head); err != nil {
		t.Fatal(err)
	}
	if f.branchHead("main") == head || f.remoteHead() == head {
		t.Fatal("fixture must distinguish checkout HEAD from branch heads")
	}
	turn := queueDesignReview(t, f, 0, &agent.DraftAction{Action: "review", Draft: "D-1", Revision: 1})
	requests := make(chan codex.Request, 1)
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if mode != "http" {
			checkCLITree(t, f, req, head)
		}
		if req.CLI.Dir == f.dir {
			t.Error("design reviewer uses user checkout")
		}
		requests <- req
		return passReview(), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	if mode == "head-error" {
		checkCLIDesignReadFailure(t, f)
		return
	}
	checkDesignPassOnly(t, f, turn, 1)
	req := awaitSignal(t, f.waitCtx, requests)
	if mode == "http" {
		if slices.Contains(f.calls("Local"), fmt.Sprintf("Local [%s [rev-parse --verify HEAD^{commit}]]", f.dir)) {
			t.Error("HTTP review newly requires checkout HEAD")
		}
		for _, call := range f.calls("AddWorktree") {
			if strings.Contains(call, "-cli ") {
				t.Error("HTTP design review created CLI worktree", call)
			}
		}
	} else {
		checkCLIClean(t, f, req)
	}
}

func checkCLIDesignReadFailure(t *testing.T, f *fixture) {
	t.Helper()
	run, err := f.db.LastRun(f.ctx, designRef(), "design_review")
	if err != nil || run.Status != "failed" || !strings.Contains(run.Result, "checkout HEAD read failed") {
		t.Fatal("checkout read failure lost", run, err)
	}
	if f.provider.count("/reviewer") != 0 {
		t.Fatal("failed checkout read reached provider")
	}
	for _, call := range f.calls("AddWorktree") {
		if strings.Contains(call, "-cli ") {
			t.Error("failed checkout read created CLI worktree", call)
		}
	}
}

func checkCLIGoalDir(t *testing.T, original bool) {
	f := newFixture(t, twoReviewTasks(), nil)
	f.deps.Roles.Reviewer = cliTestRole(f.deps.Roles.Reviewer, "fallback")
	f.e = New(f.deps)
	f.e.deps.startBrowserServe = func(_ context.Context, dir string, argv []string, _ io.Writer) (agent.BrowserProcess, error) {
		if dir != filepath.Join(f.dir, ".theora", "worktrees", "release") {
			return nil, fmt.Errorf("serve uses wrong worktree %s", dir)
		}
		server, err := f.network.serve("127.0.0.1:"+argv[1], http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
		if err != nil {
			return nil, err
		}
		return &browserTestProcess{done: make(chan struct{}), server: server}, nil
	}
	requests := make(chan codex.Request, 1)
	f.provider.set("T-3/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		release := filepath.Join(f.dir, ".theora", "worktrees", "release")
		if n == 0 {
			head, err := f.git.WorktreeHead(f.ctx, release)
			if err != nil {
				return codex.Response{}, err
			}
			checkCLITree(t, f, req, head)
			dir := req.CLI.Dir
			if original {
				dir = release
			}
			if err := os.WriteFile(filepath.Join(dir, "t1.txt"), []byte("native relative edit"), 0600); err != nil {
				return codex.Response{}, err
			}
			requests <- req
			return response(toolCall("browser", map[string]any{"action": "serve", "argv": []string{"fixture", "{port}"}})), nil
		}
		out := producerOutput(req, "browser")
		if !strings.Contains(out, `"origin":"http://127.0.0.1:`) || strings.Contains(out, "tool_error") {
			t.Error("serve failed", out)
		}
		return passReview(), nil
	})
	f.until(func() bool { return f.e.goalReview != nil })
	job := f.e.goalReview
	if err := waitBackground(f.waitCtx, job); err != nil {
		t.Fatal(err)
	}
	run, err := f.db.LastRun(f.ctx, graph.TaskRef{GoalID: "G-1", ID: "T-3"}, "goal_review")
	if err != nil {
		t.Fatal(err)
	}
	if original {
		if run.Failure != graph.ToolDenied || run.Status != "failed" {
			t.Fatal("original worktree edit escaped guard", run)
		}
	} else {
		if run.Status != "succeeded" || !strings.Contains(run.Result, `"verdict":"pass"`) {
			t.Fatal("native disposable edit rejected", run)
		}
		f.done()
	}
	checkCLIClean(t, f, awaitSignal(t, f.waitCtx, requests))
}

func checkCLIRetroDir(t *testing.T) {
	f := newRetro(t)
	f.e.deps.Roles.Retro = cliTestRole(f.e.deps.Roles.Retro, "primary")
	requests := make(chan codex.Request, 1)
	f.provider.set("retro/retro", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		head, err := f.git.WorktreeHead(f.ctx, f.e.retroTree())
		if err != nil {
			return codex.Response{}, err
		}
		checkCLITree(t, f, req, head)
		if req.CLI.Dir == f.e.retroTree() {
			t.Error("retro native writes share Theora tree")
		}
		requests <- req
		return response(toolCall("submit_cards", map[string]any{"cards": []agent.Card{}})), nil
	})
	f.tick()
	waitRetro(t, f)
	if run := retroRuns(t, f)[0]; run.Status != "succeeded" {
		t.Fatal(run)
	}
	checkCLIClean(t, f, awaitSignal(t, f.waitCtx, requests))
}

func checkCLICuratorDir(t *testing.T) {
	f := newCurator(t)
	f.e.deps.Roles.Retro = cliTestRole(f.e.deps.Roles.Retro, "primary")
	seedCurator(f, 20)
	requests := make(chan codex.Request, 1)
	f.provider.set("T-1/curator", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		want := filepath.Join(f.dir, ".theora", "tmp", "run-"+req.RunID+"-retro")
		if req.CLI == nil || req.CLI.Dir != want || req.CLI.Dir == f.dir {
			return codex.Response{}, fmt.Errorf("curator CLI dir = %+v; want %s", req.CLI, want)
		}
		if err := os.WriteFile(filepath.Join(req.CLI.Dir, "native.txt"), []byte("temporary"), 0600); err != nil {
			return codex.Response{}, err
		}
		requests <- req
		return digestReply(digestText("20", "New digest")), nil
	})
	checkCurator(t, f)
	waitCurator(t, f)
	awaitSignal(t, f.waitCtx, requests)
	if _, err := os.Stat(filepath.Join(f.dir, "native.txt")); !os.IsNotExist(err) {
		t.Error("curator native write entered checkout", err)
	}
	runs := curateRuns(t, f)
	if len(runs) != 1 || runs[0].Status != "succeeded" {
		t.Fatal(runs)
	}
	for _, call := range f.calls("AddWorktree") {
		if strings.Contains(call, "-cli ") {
			t.Error("curator created detached tree", call)
		}
	}
}

func checkCLIDelegateReload(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := laneAttempt(t, f)
	spec := f.e.agentSpec(f.ctx, a, "implementer")
	f.e.deps.Roles.Implementer = cliTestRole(f.e.deps.Roles.Implementer, "fallback")
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("delegate", map[string]any{"lanes": []agent.Lane{{Paths: []string{"t1.txt"}, Brief: "implement file"}}})), nil
		}
		out := producerOutput(req, "delegate")
		if !strings.Contains(out, "tool_error") || !strings.Contains(out, "CLI") {
			t.Error("missing CLI refusal", out)
		}
		return writeSubmit("t1.txt", "implemented"), nil
	})
	if _, err := f.e.runAdvised(f.ctx, a, spec); err != nil {
		t.Fatal(err)
	}
	if rows := laneRows(t, f, a.runID); len(rows) != 0 {
		t.Fatal("CLI setting opened lanes", rows)
	}
}

type cliCheckoutFailure struct{ Git }

func (g cliCheckoutFailure) AddWorktree(ctx context.Context, path, branch, base string) error {
	if err := g.Git.AddWorktree(ctx, path, branch, base); err != nil {
		return err
	}
	return fmt.Errorf("checkout interrupted after registration")
}

func checkCLIGradeDir(t *testing.T) {
	f := newCompareFixture(t, "T-1")
	meta, err := readCompare(f.task("T-1").Compare)
	if err != nil {
		t.Fatal(err)
	}
	meta.Grader = cliTestRole(meta.Grader, "fallback")
	scopeSQL(t, f, "UPDATE tasks SET compare=? WHERE goal_id=? AND id='T-1'", briefJSON(meta), f.goalID)
	requests := make(chan codex.Request, 1)
	f.provider.set("T-1/grader", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		head, err := f.git.WorktreeHead(f.ctx, f.e.gradeTree())
		if err != nil {
			return codex.Response{}, err
		}
		checkCLITree(t, f, req, head)
		if req.CLI.Dir == f.e.gradeTree() {
			t.Error("grade native tools share Theora worktree")
		}
		requests <- req
		return passReview(), nil
	})
	f.done()
	f.until(func() bool { return f.e.grade == nil })
	rows := runsAt(f.runs("T-1"), "grade")
	if len(rows) != 1 || rows[0].Status != "succeeded" {
		t.Fatal("grade failed", rows)
	}
	checkCLIClean(t, f, awaitSignal(t, f.waitCtx, requests))
}

func checkCLIFailureCleanup(t *testing.T, mode string) {
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Roles.Reviewer = cliTestRole(f.e.deps.Roles.Reviewer, "primary")
	a := laneAttempt(t, f)
	a.candidate = a.base
	spec := f.e.agentSpec(f.ctx, a, "reviewer")
	requests := make(chan codex.Request, 1)
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		if mode == "cancel" {
			cancel()
			return codex.Response{}, ctx.Err()
		}
		return codex.Response{}, codex.ErrProviderUnavailable
	})
	if mode == "checkout" {
		f.e.deps.Git = cliCheckoutFailure{Git: f.git}
	}
	_, err := f.e.runCLIReadOnly(ctx, spec, a.runID, a.candidate, "")
	if mode == "checkout" {
		if err == nil || !strings.Contains(err.Error(), "checkout interrupted") || f.provider.count("T-1/reviewer") != 0 {
			t.Fatal("failed preparation reached provider", err)
		}
		checkCLIClean(t, f, codex.Request{RunID: fmt.Sprint(a.runID)})
		return
	}
	want := codex.ErrProviderUnavailable
	if mode == "cancel" {
		want = context.Canceled
	}
	if !errors.Is(err, want) {
		t.Fatal("run error lost", err)
	}
	checkCLIClean(t, f, awaitSignal(t, f.waitCtx, requests))
}
