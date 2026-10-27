package engine

import (
	"context"
	"encoding/hex"
	"errors"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
)

func checkFailedHeadSyncInherit(t *testing.T, attempt int) {
	f, a := headSyncStart(t)
	f.e.deps.Limits.MaxAttempts = 2
	target := moveSyncHead(f, "upstream.txt", "upstream\n")
	a.syncHead = true
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "kept\n"})), nil
		}
		return response(codex.Item{Kind: "message", Role: "assistant", Text: "No submission."}), nil
	})
	err := f.e.implement(f.ctx, a)
	if err == nil {
		t.Fatal("expected no submission")
	}
	merged := f.treeHead(a.worktree)
	out := f.e.fail(f.ctx, a, err)
	if out.err != nil {
		t.Fatal(out.err)
	}
	task := a.task
	task.Attempt = attempt
	next := f.e.newAttempt(task, nil)
	if err := f.e.openStage(f.ctx, next, "prepare"); err != nil {
		t.Fatal(err)
	}
	ok, err := f.e.adoptTree(f.ctx, next)
	if err != nil || !ok || next.base != target {
		t.Fatal("synced tree not inherited", ok, err, next.base, target)
	}
	data, err := os.ReadFile(filepath.Join(next.worktree, "t1.txt"))
	if err != nil || string(data) != "kept\n" {
		t.Fatal("model edit lost", string(data), err)
	}
	parents, err := f.git.CommitParents(f.ctx, f.treeHead(next.worktree))
	if err != nil || len(parents) != 1 || parents[0] != merged {
		t.Fatal("carry parent changed", parents, err)
	}
	bad, err := f.e.changedTaskAttempts(f.ctx, f.runs("t1"))
	if err != nil || len(bad) != 0 {
		t.Fatal("synced source marked changed", bad, err)
	}
}

type stopFailureAbortGit struct {
	Git
	after bool
}

func (g stopFailureAbortGit) Bind(ctx context.Context, branch string) (Git, error) {
	bound, err := g.Git.Bind(ctx, branch)
	if err != nil {
		return nil, err
	}
	return stopFailureAbortGit{Git: bound, after: g.after}, nil
}

func (g stopFailureAbortGit) AbortMerge(ctx context.Context, path string) error {
	if g.after {
		if err := g.Git.AbortMerge(ctx, path); err != nil {
			return err
		}
	}
	return context.Canceled
}

func checkHeadSyncPriorAbortInherit(t *testing.T) {
	f, a, source := conflictPrepareSource(t, "after_abort")
	f.write("base.txt", "candidate\n")
	target := moveSyncHead(f, "upstream.txt", "new\n")
	ok, err := f.e.adoptInPlace(f.ctx, a, f.git, f.runs("t1"), source)
	if err != nil || !ok || a.base != target {
		t.Fatal("prepare sync after abort", ok, err, a.base, target)
	}
	merged := f.treeHead(a.worktree)
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.worktree, "t1.txt"), []byte("kept\n"), 0600); err != nil {
		t.Fatal(err)
	}
	next := f.e.newAttempt(a.task, nil)
	if err := f.e.openStage(f.ctx, next, "prepare"); err != nil {
		t.Fatal(err)
	}
	ok, err = f.e.adoptTree(f.ctx, next)
	if err != nil || !ok || next.base != target {
		t.Fatal("older abort overrode sync", ok, err, next.base, target)
	}
	parents, err := f.git.CommitParents(f.ctx, f.treeHead(next.worktree))
	if err != nil || len(parents) != 1 || parents[0] != merged {
		t.Fatal("synced head not carried", parents, err)
	}
}

func failureAbortFixture(t *testing.T, phase string) (*fixture, *attemptState) {
	f, _ := newConflictFixture(t)
	f.e.deps.Limits.MaxAttempts = 2
	a := seedConflictBoundary(t, f)
	seedConflictStop(t, f, a, "after_request")
	if err := f.e.recordTaskGit(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	f.e.deps.Git = stopFailureAbortGit{Git: f.git, after: phase != "before"}
	out := f.e.fail(f.ctx, a, &agent.RunError{Failure: string(graph.NoSubmit)})
	if !errors.Is(out.err, context.Canceled) {
		t.Fatal("failure abort did not interrupt", out.err)
	}
	f.e.deps.Git = f.git
	if phase == "changed" {
		changeTaskGit(t, f, a.worktree, "merge")
	}
	a.afterAbort, a.result = nil, nil
	if err := f.e.closeStage(f.ctx, a, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	return f, a
}

func checkFailureAbortRestart(t *testing.T, phase string) {
	f, a := failureAbortFixture(t, phase)
	head, branch := f.treeHead(a.worktree), f.branchHead(a.branch)
	file, err := os.ReadFile(filepath.Join(a.worktree, "base.txt"))
	if err != nil {
		t.Fatal(err)
	}
	aborts, captures, pushes := len(f.calls("AbortMerge")), len(f.calls("Capture")), len(f.calls("PushCommit"))
	f.e = New(f.e.deps)
	restarted, err := f.e.restartAttempt(f.ctx, a.task)
	if phase == "changed" {
		if err == nil || restarted != nil {
			t.Fatal("changed abort accepted", err)
		}
		checkFailureAbortUnchanged(t, f, a, head, branch, file, []int{aborts, captures, pushes})
		return
	}
	if err != nil || restarted == nil || restarted.gitExpected == nil {
		t.Fatal("normal abort restart", err)
	}
	next := f.e.newAttempt(a.task, nil)
	if err := f.e.openStage(f.ctx, next, "prepare"); err != nil {
		t.Fatal(err)
	}
	ok, err := f.e.adoptTree(f.ctx, next)
	if err != nil || !ok {
		t.Fatal("normal abort not inherited", ok, err)
	}
	bad, err := f.e.changedTaskAttempts(f.ctx, f.runs("t1"))
	if err != nil || len(bad) != 0 {
		t.Fatal("normal abort marked changed", bad, err)
	}
}

func checkFailureAbortUnchanged(t *testing.T, f *fixture, a *attemptState, head, branch string, file []byte, counts []int) {
	after, err := os.ReadFile(filepath.Join(a.worktree, "base.txt"))
	if err != nil || string(after) != string(file) || f.treeHead(a.worktree) != head || f.branchHead(a.branch) != branch {
		t.Fatal("changed abort tree modified", err)
	}
	for i, method := range []string{"AbortMerge", "Capture", "PushCommit"} {
		if len(f.calls(method)) != counts[i] {
			t.Fatal("changed abort used", method)
		}
	}
}

func contractTemplate(t *testing.T) string {
	c := &gitContract{t: t, ctx: testContext(t), dir: t.TempDir()}
	c.command("init", "-b", "main")
	c.command("config", "user.name", "Fixture")
	c.command("config", "user.email", "fixture@local")
	for name, body := range fixtureFiles() {
		c.write(c.dir, name, string(body))
	}
	c.command("add", ".")
	c.command("commit", "-qm", "Initial fixture")
	return c.dir
}

type gitContract struct {
	t          *testing.T
	ctx        context.Context
	git        Git
	dir, base  string
	moveRemote func(string, string)
}

func (c *gitContract) command(args ...string) string {
	return c.commandEnv(nil, args...)
}

func (c *gitContract) commandEnv(extra []string, args ...string) string {
	cmd := exec.CommandContext(c.ctx, "git", fixtureGitArgs(c.dir, args...)...)
	// Drop repository selectors and config injection; keep host essentials.
	var env []string
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if !strings.HasPrefix(strings.ToUpper(key), "GIT_") {
			env = append(env, entry)
		}
	}
	cmd.Env = append(append(env, "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1"), extra...)
	data, err := cmd.CombinedOutput()
	if err != nil {
		c.t.Fatalf("git %v: %v\n%s", args, err, data)
	}
	return strings.TrimSpace(string(data))
}

func (c *gitContract) must(err error) {
	if err != nil {
		c.t.Fatal(err)
	}
}

func (c *gitContract) write(path, name, body string) {
	file := filepath.Join(path, filepath.FromSlash(name))
	c.must(os.MkdirAll(filepath.Dir(file), 0700))
	c.must(os.WriteFile(file, []byte(body), 0600))
}

func (c *gitContract) head(g Git) string {
	id, err := g.Head(c.ctx)
	c.must(err)
	c.checkID(id)
	return id
}

func (c *gitContract) checkID(id string) {
	data, err := hex.DecodeString(id)
	if err != nil || len(data) != 20 {
		c.t.Fatalf("not a 40-character hex commit: %q", id)
	}
}

func (c *gitContract) tree(name, base string) string {
	path := filepath.Join(c.dir, ".theora", "worktrees", name)
	c.must(c.git.AddWorktree(c.ctx, path, "theora/g/"+name+"/a1", base))
	return path
}

func (c *gitContract) capture(path string) string {
	id, err := c.git.Capture(c.ctx, path, gitops.Message{Summary: "Contract change", Task: "g/task", Attempt: 1, Round: 1})
	c.must(err)
	c.checkID(id)
	return id
}

func (c *gitContract) treeHead(path string) string {
	id, err := c.git.WorktreeHead(c.ctx, path)
	c.must(err)
	return id
}

func (c *gitContract) parents(id string) []string {
	parents, err := c.git.CommitParents(c.ctx, id)
	c.must(err)
	return parents
}

func (c *gitContract) count(id string) int {
	return countCommits(c.t, c.ctx, c.git, c.base, id)
}

func (c *gitContract) changes(base, head string) string {
	names, err := c.git.ChangedFiles(c.ctx, base, head)
	c.must(err)
	return strings.Join(names, ",")
}

func (c *gitContract) at(id, name string) string {
	data, err := c.git.FileAt(c.ctx, id, name)
	c.must(err)
	return string(data)
}

func (c *gitContract) disk(path, name string) string {
	data, err := os.ReadFile(filepath.Join(path, filepath.FromSlash(name)))
	c.must(err)
	return string(data)
}

func (c *gitContract) dirty(path string) bool {
	dirty, err := c.git.Dirty(c.ctx, path)
	c.must(err)
	return dirty
}

func (c *gitContract) integration(head string) string {
	path, err := c.git.PrepareIntegration(c.ctx)
	c.must(err)
	_, err = c.git.Local(c.ctx, path, "checkout", "--detach", head)
	c.must(err)
	return path
}

func (c *gitContract) fork(conflict bool) (string, string, string, string) {
	left, right := c.tree("left", c.base), c.tree("right", c.base)
	ln, rn := "left.txt", "right.txt"
	if conflict {
		ln, rn = "base.txt", "base.txt"
	}
	c.write(left, ln, "left\n")
	c.write(right, rn, "right\n")
	return left, right, c.capture(left), c.capture(right)
}

func contractChatBase(c *gitContract) []any {
	status, err := c.git.Local(c.ctx, c.dir, "status", "--porcelain")
	c.must(err)
	clean := len(strings.Fields(status))
	c.write(c.dir, "base.txt", "changed\n")
	c.write(c.dir, "untracked.txt", "new\n")
	status, err = c.git.Local(c.ctx, c.dir, "status", "--porcelain")
	c.must(err)
	_, err = c.git.Local(c.ctx, filepath.Join(c.dir, "absent"), "status", "--porcelain")
	return []any{clean, len(strings.Split(strings.TrimSpace(status), "\n")), err != nil}
}

func TestFakeGitContract(t *testing.T) {
	t.Parallel()
	template := contractTemplate(t)
	scenarios := []struct {
		name string
		run  func(*gitContract) []any
		want []any
	}{
		{"a", contractCapture, []any{1, 1, true, "new.txt", "new\n", "new\n", false, "empty"}},
		{"BaseCheckCommit", contractBaseCheck, []any{"base.txt,new.go", "base\n", "regression\n", "corrected\n", true, true, true, true}},
		{"SubmitTree", contractSubmitTree, []any{true, true, "base.txt,new.txt", true, true, true, true, true, "base.txt,new.txt", true}},
		{"b", contractMerge, []any{"nil", 2, 3, true, "left.txt,right.txt", "left\n", "right\n", "left\n", "right\n", true}},
		{"c", contractFF, []any{"nil", true, 1, "base\n", "candidate\n", "candidate\n", true}},
		{"c2", contractOlder, []any{"error", true, "new\n", "new\n", 1}},
		{"c3", contractSame, []any{"nil", true, true, true, true, true}},
		{"tree-shape", contractTreeShape, []any{"node,node/deep/child.txt", "file\n", "file\n", true, false, "child\n", "child\n", true, 2}},
		{"d", contractConflict, []any{"conflict:base.txt", "left\n", true, "error", true, 1}},
		{"e", contractAbort, []any{"base.txt", "nil", true, "base.txt", "base.txt", "nil", true, false, "left\n", true}},
		{"e2", func(c *gitContract) []any { return contractFinish(c, "resolved\n") }, []any{"base.txt", 2, 3, true, false, false, "resolved\n", "resolved\n"}},
		{"e3", func(c *gitContract) []any { return contractFinish(c, "left\n") }, []any{"base.txt", 2, 3, true, false, false, "left\n", "left\n"}},
		{"e2-mixed", contractMixedFinish, []any{"base.txt", true, "right\n", "changed\n", true, 2, 4, false, false, "base.txt,right.txt,shared.txt", "right\n", "changed\n", "right\n", "changed\n", "resolved\n"}},
		{"e4", contractDirtyMerge, []any{"refused", false, true, true, "dirty\n"}},
		{"e5", contractMergeHead, []any{"", "nil", 2, 3, true, false, false, "left\n", "right\n", "", "nil", true, true, true}},
		{"f", contractPush, []any{true, true, true, true, "error", true}},
		{"g", contractMissing, []any{"missing"}},
		{"h", contractDirty, []any{false, true, false, "changed\n", "changed\n"}},
		{"chat-base", contractChatBase, []any{0, 2, true}},
		{"i", contractWorktree, []any{true, true, true, "base\n", true, true, true, false, false}},
		{"j", contractBind, []any{true, true, true, true, true, true, true, true, "error"}},
		{"k", contractMove, []any{false, true, true, true, true, false, true, true, "base\n", true, true, true}},
		{"graph", contractGraph, []any{true, false, true}},
		{"advance", contractAdvance, []any{true, true, true, true}},
		{"markers", contractMarkers, []any{"base.txt", true, true, true, true, true}},
		{"budget-diff", func(c *gitContract) []any { return []any{contractBudgetDiff(c)} }, []any{[]string{"", "theora.budget.json\x00", "unknown commit rejected"}}},
		{"salvage", contractSalvage, []any{true, true, true, true, true, true}},
		{"log", contractLog, []any{[]string{"Merge task candidate", "Right change", "Left change"}, []string{"Merge task candidate", "Right change"}, true, true}},
		{"log-limit", contractLogLimit, []any{50, "History 50", "History 01", true}},
		{"design", contractDesign, []any{true, true, true, true, true, true, true, true, true, true, true, true}},
		{"design-invalid", contractDesignInvalid, []any{true, true, true}},
		{"wiki-run", contractWikiRunGit, []any{0, "file", wikiIndex, wikiIndex, ".obsidian/\n", "base\n", "not wiki\n", 0, true, true, true, "", true, true, true}},
		{"wiki-pick", func(c *gitContract) []any { return contractWikiPick(c, "moved") }, []any{"clean", "docs/wiki/topic.md", wikiPublishEdit(wikiPublishEdit(wikiPublishPage(), "Librarian", 0), "Human", 15), true, true, true}},
		{"wiki-pick-conflict", func(c *gitContract) []any { return contractWikiPick(c, "conflict") }, []any{"conflict", "docs/wiki/topic.md", wikiPublishEdit(wikiPublishPage(), "Human", 0), true, true, true}},
		{"wiki-pick-rename", func(c *gitContract) []any { return contractWikiPick(c, "rename") }, []any{"clean", "docs/wiki/human/topic.md", wikiPublishEdit(wikiPublishEdit(wikiPublishPage(), "Librarian", 0), "Human", 15), true, true, true}},
		{"wiki-pick-rename-conflict", func(c *gitContract) []any { return contractWikiPick(c, "rename-conflict") }, []any{"conflict", "docs/wiki/human/topic.md", wikiPublishEdit(wikiPublishPage(), "Human", 0), true, true, true}},
		{"CommitBudget", contractCommitBudget, []any{true, true, true, true, true, true}},
		{"task-forward", contractTaskForward, []any{true, true, true, true, true, true, true, true, true}},
		{"task-state", contractTaskState, []any{true, true, true, true, true, true, true, true, true, true, true, true}},
		{"compare-ref", contractCompareRef, []any{true, true, true, true, true, true, true, true}},
	}
	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			results := map[string][]any{}
			t.Cleanup(func() {
				if len(results) == 2 && !reflect.DeepEqual(results["fake"], results["real"]) {
					t.Errorf("fake %v != real %v", results["fake"], results["real"])
				}
			})
			for _, variant := range []string{"fake", "real"} {
				t.Run(variant, func(t *testing.T) {
					t.Parallel()
					got := scenario.run(newGitContract(t, variant == "real", template))
					mu.Lock()
					results[variant] = got
					mu.Unlock()
					if !reflect.DeepEqual(got, scenario.want) {
						t.Errorf("got %#v; want %#v", got, scenario.want)
					}
				})
			}
		})
	}
}

func contractTaskState(c *gitContract) []any {
	path, _, left, right := c.fork(true)
	branch := "theora/g/left/a1"
	state, err := c.git.TaskState(c.ctx, path, branch)
	c.must(err)
	initial := state.Head == left && len(state.Operations) == 0
	_, err = c.git.MergeHead(c.ctx, path, right)
	c.must(err)
	state, err = c.git.TaskState(c.ctx, path, branch)
	c.must(err)
	pending := state.Head == left && slices.Equal(state.Operations, []string{"MERGE_HEAD=" + right})
	c.write(path, "base.txt", "resolved\n")
	state, err = c.git.TaskState(c.ctx, path, branch)
	c.must(err)
	edited := state.Head == left && slices.Equal(state.Operations, []string{"MERGE_HEAD=" + right})
	merged := c.capture(path)
	state, err = c.git.TaskState(c.ctx, path, branch)
	c.must(err)
	captured := state.Head == merged && len(state.Operations) == 0
	tree, _, err := c.git.SubmitTree(c.ctx, path, merged)
	c.must(err)
	commitTree, err := c.git.TaskCommitTree(c.ctx, merged)
	c.must(err)
	_, missingCommit := c.git.TaskCommitTree(c.ctx, strings.Repeat("0", 40))
	_, wrongBranch := c.git.TaskState(c.ctx, path, "theora/g/right/a1")
	c.must(os.WriteFile(path+".owner", []byte("other"), 0600))
	_, wrongOwner := c.git.TaskState(c.ctx, path, branch)
	c.must(os.WriteFile(path+".owner", []byte(branch), 0600))
	ctx, cancel := context.WithCancel(c.ctx)
	cancel()
	_, cancelled := c.git.TaskState(ctx, path, branch)
	_, missing := c.git.TaskState(c.ctx, filepath.Join(c.dir, ".theora", "worktrees", "absent"), branch)
	_, err = c.git.Local(c.ctx, path, "checkout", "--detach", merged)
	c.must(err)
	_, detached := c.git.TaskState(c.ctx, path, branch)
	_, notTask := c.git.TaskState(c.ctx, path, "main")
	return []any{initial, pending, edited, captured, wrongBranch != nil, wrongOwner != nil, cancelled != nil, missing != nil, detached != nil, notTask != nil, tree == commitTree, missingCommit != nil}
}

func contractCapture(c *gitContract) []any {
	path := c.tree("task", c.base)
	c.write(path, "new.txt", "new\n")
	id := c.capture(path)
	parents := c.parents(id)
	_, err := c.git.Capture(c.ctx, path, gitops.Message{Summary: "Empty", Task: "g/task", Attempt: 1, Round: 1})
	return []any{len(parents), c.count(id), parents[0] == c.base, c.changes(c.base, id), c.at(id, "new.txt"), c.disk(path, "new.txt"), c.dirty(path), contractError(err)}
}

func contractMerge(c *gitContract) []any {
	_, _, left, right := c.fork(false)
	path := c.integration(left)
	id, err := c.git.Merge(c.ctx, path, left, right)
	c.must(err)
	return []any{contractError(err), len(c.parents(id)), c.count(id), slices.Equal(c.parents(id), []string{left, right}), c.changes(c.base, id), c.disk(path, "left.txt"), c.disk(path, "right.txt"), c.at(id, "left.txt"), c.at(id, "right.txt"), c.head(c.git) == c.base}
}

func contractFF(c *gitContract) []any {
	task := c.tree("task", c.base)
	c.write(task, "base.txt", "candidate\n")
	candidate := c.capture(task)
	path := c.integration(c.base)
	id, err := c.git.Merge(c.ctx, path, c.base, candidate)
	c.must(err)
	before := c.disk(path, "base.txt")
	_, err = c.git.Local(c.ctx, path, "checkout", "--detach", candidate)
	c.must(err)
	return []any{"nil", id == candidate, c.count(id), before, c.disk(path, "base.txt"), c.at(id, "base.txt"), c.head(c.git) == c.base}
}

func contractOlder(c *gitContract) []any {
	task := c.tree("task", c.base)
	c.write(task, "base.txt", "new\n")
	head := c.capture(task)
	path := c.integration(head)
	_, err := c.git.Merge(c.ctx, path, head, c.base)
	return []any{contractError(err), c.treeHead(path) == head, c.disk(path, "base.txt"), c.at(head, "base.txt"), c.count(c.treeHead(path))}
}

func contractSame(c *gitContract) []any {
	path := c.tree("task", c.base)
	c.write(path, "base.txt", "new\n")
	head := c.capture(path)
	integration := c.integration(head)
	before, err := fakeReadTree(integration)
	c.must(err)
	parents := c.parents(head)
	count := c.count(head)
	id, err := c.git.Merge(c.ctx, integration, head, head)
	c.must(err)
	after, err := fakeReadTree(integration)
	c.must(err)
	return []any{contractError(err), id == head, c.treeHead(integration) == head, reflect.DeepEqual(before, after), slices.Equal(c.parents(id), parents), c.count(id) == count}
}

func contractTreeShape(c *gitContract) []any {
	path := c.tree("task", c.base)
	c.write(path, "node/deep/child.txt", "child\n")
	directory := c.capture(path)
	c.must(os.RemoveAll(filepath.Join(path, "node")))
	c.write(path, "node", "file\n")
	file := c.capture(path)
	integration := c.integration(directory)
	_, err := c.git.Local(c.ctx, integration, "checkout", "--detach", file)
	c.must(err)
	fileData := c.disk(integration, "node")
	tree, err := fakeReadTree(integration)
	c.must(err)
	_, childExists := tree["node/deep/child.txt"]
	fileHead := c.treeHead(integration) == file
	_, err = c.git.Local(c.ctx, integration, "checkout", "--detach", directory)
	c.must(err)
	return []any{c.changes(directory, file), fileData, c.at(file, "node"), fileHead, childExists, c.disk(integration, "node/deep/child.txt"), c.at(directory, "node/deep/child.txt"), c.treeHead(integration) == directory, c.count(file)}
}

func contractConflict(c *gitContract) []any {
	_, _, left, right := c.fork(true)
	path := c.integration(left)
	_, err := c.git.Merge(c.ctx, path, left, right)
	_, pendingErr := c.git.Local(c.ctx, path, "rev-parse", "--verify", "MERGE_HEAD")
	return []any{contractError(err), c.disk(path, "base.txt"), c.treeHead(path) == left, contractError(pendingErr), c.head(c.git) == c.base, c.count(c.treeHead(path))}
}

func contractAbort(c *gitContract) []any {
	path, _, left, right := c.fork(true)
	files, err := c.git.MergeHead(c.ctx, path, right)
	c.must(err)
	pending := c.git.PendingMerge(c.ctx, path)
	listed, err := c.git.ConflictFiles(c.ctx, path)
	c.must(err)
	again, err := c.git.MergeHead(c.ctx, path, right)
	c.must(err)
	stillPending := c.git.PendingMerge(c.ctx, path)
	c.must(c.git.AbortMerge(c.ctx, path))
	return []any{strings.Join(files, ","), "nil", pending, strings.Join(listed, ","), strings.Join(again, ","), "nil", stillPending, c.git.PendingMerge(c.ctx, path), c.disk(path, "base.txt"), c.treeHead(path) == left}
}

func contractFinish(c *gitContract, body string) []any {
	path, _, left, right := c.fork(true)
	files, err := c.git.MergeHead(c.ctx, path, right)
	c.must(err)

	c.write(path, "base.txt", body)
	id := c.capture(path)
	return []any{strings.Join(files, ","), len(c.parents(id)), c.count(id), slices.Equal(c.parents(id), []string{left, right}), c.git.PendingMerge(c.ctx, path), c.dirty(path), c.at(id, "base.txt"), c.disk(path, "base.txt")}
}

func contractMixedFinish(c *gitContract) []any {
	seedPath := c.tree("seed", c.base)
	c.write(seedPath, "shared.txt", "old\n")
	seed := c.capture(seedPath)
	path, other := c.tree("left", seed), c.tree("right", seed)
	c.write(path, "base.txt", "left\n")
	left := c.capture(path)
	c.write(other, "base.txt", "right\n")
	c.write(other, "right.txt", "right\n")
	c.write(other, "shared.txt", "changed\n")
	right := c.capture(other)
	files, err := c.git.MergeHead(c.ctx, path, right)
	c.must(err)
	pending := c.git.PendingMerge(c.ctx, path)

	added, changed := c.disk(path, "right.txt"), c.disk(path, "shared.txt")
	c.write(path, "base.txt", "resolved\n")
	id := c.capture(path)
	return []any{strings.Join(files, ","), pending, added, changed, slices.Equal(c.parents(id), []string{left, right}), len(c.parents(id)), c.count(id), c.git.PendingMerge(c.ctx, path), c.dirty(path), c.changes(seed, id), c.at(id, "right.txt"), c.at(id, "shared.txt"), c.disk(path, "right.txt"), c.disk(path, "shared.txt"), c.at(id, "base.txt")}
}

func contractDirtyMerge(c *gitContract) []any {
	task, other := c.tree("task", c.base), c.tree("other", c.base)
	c.write(other, "base.txt", "other\n")
	commit := c.capture(other)
	c.write(task, "base.txt", "dirty\n")
	_, err := c.git.MergeHead(c.ctx, task, commit)
	return []any{contractError(err), c.git.PendingMerge(c.ctx, task), c.dirty(task), c.treeHead(task) == c.base, c.disk(task, "base.txt")}
}

func contractMergeHead(c *gitContract) []any {
	path, _, left, right := c.fork(false)
	files, err := c.git.MergeHead(c.ctx, path, right)
	c.must(err)
	head := c.treeHead(path)
	parents := c.parents(head)
	tree, err := fakeReadTree(path)
	c.must(err)
	again, err := c.git.MergeHead(c.ctx, path, right)
	c.must(err)
	after, err := fakeReadTree(path)
	c.must(err)
	return []any{strings.Join(files, ","), "nil", len(parents), c.count(head), slices.Equal(parents, []string{left, right}), c.git.PendingMerge(c.ctx, path), c.dirty(path), c.disk(path, "left.txt"), c.disk(path, "right.txt"), strings.Join(again, ","), "nil", c.treeHead(path) == head, slices.Equal(c.parents(c.treeHead(path)), parents), reflect.DeepEqual(tree, after)}
}

func (c *gitContract) remoteHead() string {
	head, err := c.git.RemoteHead(c.ctx, "fixture", "main")
	c.must(err)
	return head
}

func contractPush(c *gitContract) []any {
	path := c.tree("task", c.base)
	c.write(path, "base.txt", "first\n")
	first := c.capture(path)
	c.must(c.git.PushCommit(c.ctx, "fixture", first, "main"))
	firstSeen := c.remoteHead() == first
	mainUnchanged := c.head(c.git) == c.base
	c.write(path, "base.txt", "second\n")
	second := c.capture(path)
	c.moveRemote("main", second)
	hidden := c.remoteHead() == first
	_, err := c.git.Fetch(c.ctx, "fixture", "main")
	c.must(err)
	seen := c.remoteHead() == second
	err = c.git.PushCommit(c.ctx, "fixture", first, "main")

	rejected := contractError(err)
	staysAhead := c.remoteHead() == second
	c.must(c.git.PushCommit(c.ctx, "fixture", second, "main"))
	return []any{firstSeen, mainUnchanged, hidden, seen, rejected, staysAhead}
}

func contractMissing(c *gitContract) []any {
	_, err := c.git.FileAt(c.ctx, c.base, "absent.txt")
	return []any{contractError(err)}
}

func contractDirty(c *gitContract) []any {
	path := c.tree("task", c.base)
	before := c.dirty(path)
	c.write(path, "base.txt", "changed\n")
	during := c.dirty(path)
	id := c.capture(path)
	return []any{before, during, c.dirty(path), c.at(id, "base.txt"), c.disk(path, "base.txt")}
}

func contractWorktree(c *gitContract) []any {
	path := c.tree("task", c.base)
	branch := "theora/g/task/a1"
	registered, owner, err := c.git.Registration(c.ctx, path)
	c.must(err)
	owned := c.git.Confirmed(c.ctx, path, branch)
	disk := c.disk(path, "base.txt")
	marker, err := os.ReadFile(path + ".owner")
	c.must(err)
	c.must(c.git.RemoveWorktree(c.ctx, path, branch))
	_, diskErr := os.Stat(path)
	_, markerErr := os.Stat(path + ".owner")
	registeredAfter, ok, err := c.git.RegisteredBranch(c.ctx, path)
	c.must(err)
	exists, err := c.git.BranchExists(c.ctx, branch)
	c.must(err)
	return []any{registered == branch, owner == branch, owned, disk, string(marker) == branch, os.IsNotExist(diskErr), os.IsNotExist(markerErr), ok || registeredAfter != "", exists}
}

func contractBind(c *gitContract) []any {
	path := c.tree("task", c.base)
	main, err := c.git.Bind(c.ctx, "main")
	c.must(err)
	task, err := c.git.Bind(c.ctx, "theora/g/task/a1")
	c.must(err)
	initial := c.head(main) == c.base && c.head(task) == c.base
	c.write(path, "new.txt", "first\n")
	first, err := main.Capture(c.ctx, path, gitops.Message{Summary: "Main handle, task path", Task: "g/task", Attempt: 1, Round: 1})
	c.must(err)
	taskMoved := c.head(task) == first
	mainStayed := c.head(main) == c.base
	branchHead, ok, err := main.BranchHead(c.ctx, "theora/g/task/a1")
	c.must(err)
	mh, err := main.WorktreeHead(c.ctx, path)
	c.must(err)
	th, err := task.WorktreeHead(c.ctx, path)
	c.must(err)
	c.write(path, "new.txt", "second\n")
	md, err := main.Dirty(c.ctx, path)
	c.must(err)
	td, err := task.Dirty(c.ctx, path)
	c.must(err)
	second := c.capture(path)
	_, bindErr := main.Bind(c.ctx, "unknown")
	return []any{initial, taskMoved, mainStayed, ok && branchHead == first, mh == first && th == first, md && td, c.head(task) == second, c.head(main) == c.base, contractError(bindErr)}
}

func contractMove(c *gitContract) []any {
	from := c.tree("task", c.base)
	to := filepath.Join(c.dir, ".theora", "worktrees", "next")
	old, next := "theora/g/task/a1", "theora/g/task/a2"
	c.must(c.git.RenameBranch(c.ctx, old, next))
	oldExists, err := c.git.BranchExists(c.ctx, old)
	c.must(err)
	newExists, err := c.git.BranchExists(c.ctx, next)
	c.must(err)
	registered, owner, err := c.git.Registration(c.ctx, from)
	c.must(err)
	beforeState, err := c.git.TaskMoveState(c.ctx, from, next)
	c.must(err)
	c.must(c.git.MoveWorktree(c.ctx, from, to))
	afterState, err := c.git.TaskMoveState(c.ctx, to, next)
	c.must(err)
	name, ok, err := c.git.RegisteredBranch(c.ctx, to)
	c.must(err)
	_, oldOK, err := c.git.RegisteredBranch(c.ctx, from)
	c.must(err)
	c.must(c.git.WriteOwner(to, next))
	c.must(c.git.RemoveOwner(from))
	return []any{oldExists, newExists, registered == next, owner == old, ok && name == next, oldOK, c.git.Confirmed(c.ctx, to, next), c.treeHead(to) == c.base, c.disk(to, "base.txt"), c.head(c.git) == c.base, beforeState.Head == c.base && len(beforeState.Operations) == 0, afterState.Head == c.base && len(afterState.Operations) == 0}
}

func contractGraph(c *gitContract) []any {
	path, _, left, right := c.fork(false)
	_, err := c.git.MergeHead(c.ctx, path, right)
	c.must(err)
	head := c.treeHead(path)
	ancestor, err := c.git.IsAncestor(c.ctx, left, head)
	c.must(err)
	reverse, err := c.git.IsAncestor(c.ctx, head, left)
	c.must(err)
	names, err := c.git.BaseTreeFiles(c.ctx, head)
	c.must(err)
	return []any{ancestor, reverse, slices.Contains(names, "left.txt") && slices.Contains(names, "right.txt")}
}

func contractAdvance(c *gitContract) []any {
	path := c.tree("task", c.base)
	c.write(path, "new.txt", "new\n")
	id := c.capture(path)
	_, err := c.git.AdvanceBranch(c.ctx, "main", id, c.base)
	c.must(err)
	head := c.head(c.git)
	_, staleErr := c.git.AdvanceBranch(c.ctx, "main", id, c.base)
	_, backErr := c.git.AdvanceBranch(c.ctx, "theora/g/task/a1", c.base, id)
	return []any{head == id, staleErr != nil, backErr != nil, c.head(c.git) == id}
}

func newGitContract(t *testing.T, real bool, template string) *gitContract {
	c := &gitContract{t: t, ctx: testContext(t), dir: t.TempDir()}
	if real {
		if err := copyDir(template, c.dir); err != nil {
			t.Fatal(err)
		}
		remote := t.TempDir()
		c.command("init", "--bare", remote)
		c.command("remote", "add", "fixture", remote)
		c.command("push", "-u", "fixture", "main")
		repo, err := gitops.Open(c.ctx, c.dir, "main")
		if err != nil {
			t.Fatal(err)
		}
		c.git = RepoGit{Repo: repo}

		c.moveRemote = func(branch, commit string) {
			c.command("--git-dir="+remote, "fetch", "--no-write-fetch-head", c.dir, commit)
			c.command("--git-dir="+remote, "update-ref", "refs/heads/"+branch, commit)
		}
	} else {
		files, err := fakeReadTree(template)
		if err != nil {
			t.Fatal(err)
		}
		g, err := newFakeGit(c.dir, "main", files)
		if err != nil {
			t.Fatal(err)
		}
		c.git, c.moveRemote = g, g.moveRemote
	}
	c.base = c.head(c.git)
	return c
}

func contractError(err error) string {
	var conflict *gitops.ErrMergeConflict
	switch {
	case err == nil:
		return "nil"
	case errors.As(err, &conflict):
		return "conflict:" + strings.Join(conflict.Files, ",")
	case errors.Is(err, gitops.ErrNothingToCommit):
		return "empty"
	case errors.Is(err, gitops.ErrMergeRefused):
		return "refused"
	case errors.Is(err, gitops.ErrFileNotFound):
		return "missing"
	default:
		return "error"
	}
}

func fixtureGitArgs(dir string, args ...string) []string {
	hooks := filepath.Join(dir, ".theora", "hooks")
	return append([]string{"-C", dir, "-c", "core.hooksPath=" + hooks, "-c", "commit.gpgsign=false"}, args...)
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0700)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0600)
	})
}

func captureAbortFixture(t *testing.T, kind string) (*fixture, *attemptState, error) {
	f, _ := newConflictFixture(t)
	f.e.deps.Limits.MaxAttempts = 2
	a := seedConflictBoundary(t, f)
	seedConflictStop(t, f, a, "after_request")
	if err := f.e.recordTaskGit(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if kind == "sync" {
		f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
			moveSyncHead(f, "base.txt", "second upstream\n")
			return writeSubmit("base.txt", "first resolution\n"), nil
		})
		if err := f.e.implement(f.ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) })
	want := graph.ConflictUnresolved
	if kind == "sync" {
		want = graph.MergeConflict
	}
	if failure(err) != want {
		t.Fatal("second conflict", err)
	}
	if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
		t.Fatal(err)
	}
	a = mustRestartConflict(t, f, a.task)
	designOK(t, f.e.openStage(f.ctx, a, "implement"))
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		if kind == "sync" {
			moveSyncHead(f, "base.txt", "new upstream\n")
			return writeSubmit("base.txt", "resolved\n"), nil
		}
		return response(laneTerminal("submit")), nil
	})
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	err = f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) })
	if failure(err) != graph.MergeConflict || !f.git.PendingMerge(f.ctx, a.worktree) {
		t.Fatal("third conflict", err)
	}
	return f, a, err
}

func checkCaptureAbort(t *testing.T, kind, phase string, run bool) {
	f, a, cause := captureAbortFixture(t, kind)
	if phase != "finished" {
		f.e.deps.Git = stopFailureAbortGit{Git: f.git, after: phase != "before" && !strings.HasPrefix(phase, "repeat")}
	}
	out := f.e.fail(f.ctx, a, cause)
	if phase == "finished" {
		if out.err != nil || out.event.Failure != graph.MergeConflict || f.git.PendingMerge(f.ctx, a.worktree) {
			t.Fatal("conflict failure not finalized", out)
		}
		bad, err := f.e.changedTaskAttempts(f.ctx, f.runs("t1"))
		if err != nil || len(bad) != 0 {
			t.Fatal("normal conflict marked changed", bad, err)
		}
		next := f.e.newAttempt(a.task, nil)
		if err := f.e.openStage(f.ctx, next, "prepare"); err != nil {
			t.Fatal(err)
		}
		if ok, err := f.e.adoptTree(f.ctx, next); err != nil || !ok {
			t.Fatal("finished abort not inherited", ok, err)
		}
		return
	}
	if !errors.Is(out.err, context.Canceled) {
		t.Fatal("abort not interrupted", out.err)
	}
	checkCaptureAbortRestart(t, f, a, phase, run)
}

func checkCaptureAbortRestart(t *testing.T, f *fixture, a *attemptState, phase string, run bool) {
	f.e.deps.Git = f.git
	if kind := map[string]string{"changed": "merge", "head": "head"}[phase]; kind != "" {
		changeTaskGit(t, f, a.worktree, kind)
	}
	head, branch, counts := f.treeHead(a.worktree), f.branchHead(a.branch), []int{len(f.calls("AbortMerge")), len(f.calls("Capture")), len(f.calls("PushCommit"))}
	file, err := os.ReadFile(filepath.Join(a.worktree, "base.txt"))
	if err != nil {
		t.Fatal(err)
	}
	a.result, a.afterAbort = nil, nil
	designOK(t, f.e.closeStage(f.ctx, a, context.Canceled, ""))
	f.e = New(f.e.deps)
	restarted, err := f.e.restartAttempt(f.ctx, a.task)
	if phase == "changed" || phase == "head" {
		if err == nil || restarted != nil {
			t.Fatal("changed capture abort accepted", restarted, err)
		}
		checkFailureAbortUnchanged(t, f, a, head, branch, file, counts)
		assertTaskGitChangedNote(t, f)
		return
	}
	if err != nil || restarted == nil {
		t.Fatal("capture abort restart", restarted, err)
	}
	if strings.HasPrefix(phase, "repeat") {
		repeatCaptureAbort(t, f, restarted, phase, run)
		return
	}
	if strings.HasPrefix(phase, "prepare") {
		interruptedAbortPrepare(t, f, a, phase)
	}
	checkCaptureAbortContinuation(t, f, a, restarted, run)
}

func checkCaptureAbortContinuation(t *testing.T, f *fixture, a, restarted *attemptState, run bool) {
	if run {
		out := f.e.runAttempt(f.ctx, restarted, false)
		if out.err != nil || out.event.Failure != graph.MergeConflict {
			t.Fatal("capture did not finish conflict failure", out.err, out.event)
		}
		return
	}
	next := f.e.newAttempt(a.task, nil)
	if err := f.e.openStage(f.ctx, next, "prepare"); err != nil {
		t.Fatal(err)
	}
	ok, err := f.e.adoptTree(f.ctx, next)
	if err != nil || !ok {
		t.Fatal("capture abort not inherited", ok, err)
	}
	bad, err := f.e.changedTaskAttempts(f.ctx, f.runs("t1"))
	if err != nil || len(bad) != 0 {
		t.Fatal("normal abort marked changed", bad, err)
	}
}
