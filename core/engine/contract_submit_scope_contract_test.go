package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"slices"
	"strings"
	"testing"
)

func contractSubmitTree(c *gitContract) []any {
	path := c.tree("task", c.base)
	c.write(path, "base.txt", "changed\n")
	c.write(path, "new.txt", "new\n")
	tree, files, err := c.git.SubmitTree(c.ctx, path, c.base)
	c.must(err)
	c.checkID(tree)
	again, names, err := c.git.SubmitTree(c.ctx, path, c.base)
	c.must(err)
	mainSame, taskSame := c.head(c.git) == c.base, c.treeHead(path) == c.base
	ctx, cancel := context.WithCancel(c.ctx)
	cancel()
	_, _, err = c.git.SubmitTree(ctx, path, c.base)
	cancelled := errors.Is(err, context.Canceled)
	after, afterFiles, err := c.git.SubmitTree(c.ctx, path, c.base)
	c.must(err)
	afterSame := after == tree && slices.Equal(files, afterFiles) && c.treeHead(path) == c.base && c.head(c.git) == c.base
	c.write(path, "new.txt", "different\n")
	changed, _, err := c.git.SubmitTree(c.ctx, path, c.base)
	c.must(err)
	id := c.capture(path)
	return []any{tree == again, slices.Equal(files, names), strings.Join(files, ","), mainSame, taskSame,
		cancelled, afterSame, changed != tree, c.changes(c.base, id), c.treeHead(path) == id}
}

func (g scopeSnapshotGit) SubmitTree(ctx context.Context, path, base string) (string, []string, error) {
	tree, files, err := g.Git.SubmitTree(ctx, path, base)
	if err == nil {
		g.files <- slices.Clone(files)
	}
	return tree, files, err
}

func TestSubmitScope(t *testing.T) {
	t.Parallel()
	t.Run("submit snapshot", checkSubmitSnapshot)
	for _, tc := range []submitScopeCase{
		{name: "repeated missing grounds and spec claim", file: "src/setup_test.go", rejects: 2, match: "[test] — 근거 없음", finalRule: "1"},
		{name: "other directory 2a", file: "other/extra.go", rule: "2a", check: []string{"go", "test", "./other"}, rejects: 1, match: "[other] — §3.5 밖"},
		{name: "production rule 1", file: "src/extra.go", rule: "1", rejects: 1, match: "[same-dir] — §3.5 밖"},
		{name: "2a without check", file: "src/extra.go", rule: "2a", rejects: 1, match: "[same-dir] — §3.5 밖"},
		{name: "test rule 2b", file: "src/extra_test.go", rule: "2b", rejects: 1, match: "[test] — §3.5 밖"},
		{name: "JSON path", file: "src/extra&name.go", rejects: 1, match: "[same-dir] — 근거 없음"},
		{name: "valid test grounds", file: "src/extra_test.go", rule: "1"},
		{name: "valid declaration grounds", file: "src/extra.go", rule: "2b"},
		{name: "inside allowed", file: "src/main.go"},
		{name: "no allowed", file: "other/extra.go", rule: "2a", noAllowed: true},
	} {
		t.Run(tc.name, func(t *testing.T) { checkSubmitScopeCase(t, tc) })
	}
}

func checkSubmitSnapshot(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1", Allowed: []string{"src/main.go"}}}, nil)
	snapshots := make(chan []string, 4)
	f.deps.Git = scopeSnapshotGit{Git: f.git, files: snapshots}
	f.e = New(f.deps)
	installScopeFlow(t, f, "grounds")
	f.done()
	checkScopeFlow(t, f, "grounds")
	if len(snapshots) != 2 {
		t.Fatalf("submit did not stop for a notice and resubmit: %d snapshots", len(snapshots))
	}
	want := []string{"src/main.go", "src/setup_test.go"}
	for len(snapshots) > 0 {
		if got := awaitSignal(t, f.waitCtx, snapshots); !slices.Equal(got, want) {
			t.Fatalf("consumed submit files %v != candidate/review files %v", got, want)
		}
	}

	if f.provider.count("t1/implementer") != 2 || f.provider.count("t1/reviewer") != 1 {
		t.Fatal("real boundary skipped notice or review")
	}
}

type scopeSnapshotGit struct {
	Git
	files chan []string
}

type submitScopeCase struct {
	name, file, rule, match, finalRule string
	check                              []string
	rejects                            int
	noAllowed                          bool
}

func checkSubmitScopeCase(t *testing.T, tc submitScopeCase) {
	t.Parallel()
	allowed := []string{"src/main.go"}
	if tc.noAllowed {
		allowed = nil
	}
	f := newFixture(t, []graph.Task{{ID: "t1", Allowed: allowed}}, nil)
	f.e.deps.RunAllow = [][]string{{"go"}}
	entries := []agent.Adjacent{}
	if tc.rule != "" {
		entries = append(entries, agent.Adjacent{File: tc.file, Rule: tc.rule, Reason: "file-specific grounds", Check: tc.check})
	}
	final := agent.Submit{Summary: "Checked scope", TestsRun: []string{}}
	if tc.rejects == 0 {
		final.Adjacent = entries
	} else if tc.finalRule != "" {
		final.Adjacent = []agent.Adjacent{{File: tc.file, Rule: tc.finalRule, Reason: "file-specific grounds"}}
	}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n > tc.rejects {
			return codex.Response{}, fmt.Errorf("unexpected implementer response %d", n)
		}
		if n > 0 {
			checkScopeRefusal(t, f, req, tc)
		}
		var calls []codex.Item
		if n == 0 {
			calls = append(calls, toolCall("write_file", map[string]string{"path": tc.file, "content": "changed\n"}))
			if tc.file != "src/main.go" {
				calls = append(calls, toolCall("write_file", map[string]string{"path": "src/main.go", "content": "changed\n"}))
			}
		}
		s := final
		if n < tc.rejects {
			s.Summary, s.Adjacent = "Explicit Task spec exception: "+tc.file, entries
		} else if tc.rejects > 0 && tc.finalRule == "" {
			calls = append(calls, toolCall("delete_file", map[string]string{"path": tc.file}))
		}
		calls = append(calls, toolCall("submit", s), toolCall("write_file", map[string]string{"path": "discarded.txt", "content": "must not run\n"}))
		return response(calls...), nil
	})
	f.until(func() bool { status := f.task("t1").Status; return status == graph.Done || status == graph.Blocked })
	checkScopeCompletion(t, f, tc)
}

func checkScopeCompletion(t *testing.T, f *fixture, tc submitScopeCase) {
	if f.task("t1").Status != graph.Done {
		t.Fatalf("scope flow blocked: %+v", f.runs("t1"))
	}
	if f.provider.count("t1/implementer") != tc.rejects+1 || f.provider.count("t1/reviewer") != 1 || scopeEventNotices(t, f) != tc.rejects {
		t.Fatalf("unexpected refusal/review counts: %d/%d/%d", f.provider.count("t1/implementer"), f.provider.count("t1/reviewer"), scopeEventNotices(t, f))
	}
	wantFiles := []string{"src/main.go"}
	if tc.rejects == 0 || tc.finalRule != "" {
		wantFiles = append(wantFiles, tc.file)
	}
	slices.Sort(wantFiles)
	wantFiles = slices.Compact(wantFiles)
	files, err := f.git.ChangedFiles(f.ctx, f.base, f.task("t1").MergedCommit)
	if err != nil || !slices.Equal(files, wantFiles) {
		t.Fatalf("merged files %v, want %v: %v", files, wantFiles, err)
	}
	for _, run := range runsAt(f.runs("t1"), "implement") {
		var s agent.Submit
		if err := json.Unmarshal([]byte(run.Result), &s); err != nil {
			t.Fatal(err)
		}
		if s.Summary != "Checked scope" || len(s.Dispositions) != 0 || run.Round != 1 || run.Status != "succeeded" {
			t.Fatalf("refused submit became terminal or a new round: %+v %+v", run, s)
		}
	}
}

func checkScopeRefusal(t *testing.T, f *fixture, req codex.Request, tc submitScopeCase) {
	var output string
	for _, item := range req.Items {
		if item.Name == "submit" && item.Kind == "function_call_output" {
			output = item.Output
		}
	}
	name, err := json.Marshal(tc.file)
	if err != nil {
		t.Fatal(err)
	}
	requireText(t, output, "submit scope notice: ", "Not submitted yet", "- "+string(name)+" "+tc.match, "dispositions", "adjacent", "check", "ask_user", "allowed")
	if f.provider.count("t1/reviewer") != 0 || f.publishedHead() != f.base {
		t.Error("refused submit reached review or integration")
	}
}
