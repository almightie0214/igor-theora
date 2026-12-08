package taskloop_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestReviewedTreeLanding(t *testing.T) {
	root := testdir.New(t)
	g, o, p := fixture(t, root)
	parent := git(t, g.Repo, "rev-parse", "HEAD")

	long := strings.Repeat("diff evidence\n", 2048) + "end-of-diff\n"
	// A reply cut off by the provider must not run its calls.
	truncated := reply(write("truncated", "half"))
	truncated.Status = "incomplete"
	p.turns = []codex.Response{truncated,
		reply(write(".gitignore", "patch\n"), write("new.tmp", "ignored"), write("large", "excluded"), write("patch", long),
			write(".gitattributes", "*.raw text eol=lf\nfiltered filter=x\n"), write("bytes.raw", "a\r\nb\r\n"), write("filtered", "original"),
			tool("shell", map[string]string{"command": shellLine("echo no links", `printf '#!/bin/sh\n' > run.sh && chmod +x run.sh && ln -s run.sh link`)}),
			write(".git/config", "invalid git config"), report("done", "private interpretation")),
	}
	reviewer := &script{}
	o.Reviewer = reviewer
	reviewer.turns = []codex.Response{
		reply(tool("read", map[string]string{"path": "base"}), write("forbidden", "x"),
			tool("edit", map[string]string{"path": "base", "old": "base", "new": "bad"}),
			tool("shell", map[string]string{"command": shellLine("findstr base base", "cat base")}),
			tool("report", map[string]any{"findings": []any{map[string]any{"number": 1, "observation": "missing location and expectation"}}})),
		reply(reviewPass()),
	}
	var progress bytes.Buffer
	o.Progress = &progress
	// Internal Git must ignore the host environment when preparing the candidate.
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "user.name")
	t.Setenv("GIT_CONFIG_VALUE_0", "Host checkout")
	ran := hostGitConfig(t)
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" || res.Round != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	checkLandedTree(t, g.Repo, res, parent, long)
	checkHostGitConfig(t, g.Repo, res.Commit, ran)
	checkWorkspaceRemoved(t, progress.String(), o.Home)
	if len(p.requests) != 2 || len(reviewer.requests) != 2 {
		t.Fatalf("implementer/reviewer requests %d/%d", len(p.requests), len(reviewer.requests))
	}
	expectOutput(t, p.requests[1], "write", "error:", "truncated")
	checkReviewRequests(t, slices.Concat(p.requests[:1], reviewer.requests), g.Outcome, long)
	if !strings.Contains(progress.String(), "passed") || evidence(t, res.Dir, "result.json")["commit"] != res.Commit {
		t.Fatal("missing progress or result")
	}
}

func checkLandedTree(t *testing.T, repo string, res taskloop.Result, parent, long string) {
	t.Helper()
	if got := git(t, repo, "rev-parse", res.Commit+"^"); got != parent {
		t.Fatal(got)
	}
	if got := git(t, repo, "rev-parse", "HEAD"); got != res.Commit {
		t.Fatalf("HEAD %s, landed %s", got, res.Commit)
	}
	if got := git(t, repo, "show", "-s", "--format=%an", res.Commit); got != "Theora" {
		t.Fatal("host configuration changed the landing author", got)
	}
	if got := git(t, repo, "show", res.Commit+":patch"); got != strings.TrimSpace(long) {
		t.Fatal("wrong exported patch")
	}
	if got := git(t, repo, "show", res.Commit+":bytes.raw"); got != "a\r\nb" {
		t.Fatalf("raw bytes %q", got)
	}
	if got := git(t, repo, "show", res.Commit+":base"); got != "base" || get(t, repo, "base") != "base" {
		t.Fatal("wrong base or source checkout changed")
	}
	names := strings.Fields(git(t, repo, "ls-tree", "-r", "--name-only", res.Commit))
	// A file tracked in the base stays although the base rules ignore it: landing must not delete it.
	if got := git(t, repo, "show", res.Commit+":tracked.tmp"); got != "original" {
		t.Fatalf("tracked ignored file %q", got)
	}
	for _, n := range []string{"large", "new.tmp", "forbidden", "truncated"} {
		if slices.Contains(names, n) {
			t.Fatalf("unexpected export %q", n)
		}
	}
}

// hostGitConfig gives the user's Git a global filter and hooks that log the
// directory they ran in, and returns the log path.
func hostGitConfig(t *testing.T) string {
	t.Helper()
	dir := testdir.New(t)
	ran := filepath.ToSlash(filepath.Join(dir, "ran"))
	hooks := filepath.Join(dir, "hooks")
	if err := os.Mkdir(hooks, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"post-checkout", "post-index-change", "reference-transaction", "pre-commit", "post-commit"} {
		putExecutable(t, filepath.Join(hooks, name), "#!/bin/sh\necho \""+name+" $(pwd)\" >> '"+ran+"'\n")
	}
	global := filepath.Join(dir, "global")
	put(t, global, fmt.Sprintf("[filter \"x\"]\n\tclean = \"echo clean $(pwd) >> '%[1]s'; sed s/original/CLEANED/\"\n\tsmudge = \"echo smudge $(pwd) >> '%[1]s'; sed s/original/SMUDGED/\"\n\trequired = true\n[core]\n\thooksPath = %[2]s\n", ran, filepath.ToSlash(hooks)))
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	return ran
}

// The internal Git keeps raw bytes and never runs the user's filters or hooks.
// The user's Git runs them in the user's checkout and in the landing preview,
// which copies that checkout on purpose.
func checkHostGitConfig(t *testing.T, repo, commit, ran string) {
	t.Helper()
	if got := git(t, repo, "show", commit+":filtered"); got != "original" || get(t, repo, "filtered") != "SMUDGED" {
		t.Fatalf("landed blob %q, checkout %q", got, get(t, repo, "filtered"))
	}
	// Git's shell prints I:\dir as /i/dir.
	checkout := filepath.ToSlash(repo)
	checkout = checkout[len(filepath.VolumeName(repo)):]
	log := get(t, filepath.Dir(ran), "ran")
	for line := range strings.Lines(log) {
		_, dir, _ := strings.Cut(strings.TrimSpace(line), " ")
		if !strings.HasSuffix(strings.ToLower(dir), strings.ToLower(checkout)) && !strings.Contains(dir, "/reapply-") {
			t.Errorf("user Git configuration ran outside the user's checkout: %s", line)
		}
	}
	if !strings.Contains(log, "reference-transaction") {
		t.Errorf("user Git hooks never ran: %q", log)
	}
	if runtime.GOOS == "linux" {
		if modes := git(t, repo, "ls-tree", commit, "run.sh", "link"); !strings.Contains(modes, "100755 blob") || !strings.Contains(modes, "120000 blob") {
			t.Fatalf("landed modes %q", modes)
		}
	}
}

func checkReviewRequests(t *testing.T, requests []codex.Request, task, long string) {
	t.Helper()
	first, review := requests[0], requests[1]
	checkReviewerTools(t, review)
	if !strings.Contains(messages(first), "# AGENTS.md\nsource A\n# CLAUDE.md\nsource C\n") || !strings.Contains(messages(first), task) {
		t.Fatalf("implementer input %+v", first)
	}
	prompt := messages(review)
	if first.RunID == review.RunID || !strings.Contains(prompt, strings.ReplaceAll(strings.TrimSuffix(long, "\n"), "\n", "\n+")) || !strings.Contains(prompt, "test-result") || !strings.Contains(prompt, task) || strings.Contains(prompt, "private interpretation") {
		t.Fatal("incomplete or shared reviewer context")
	}
	if out := messages(requests[2]); strings.Count(out, "error: unknown tool") != 2 || !strings.Contains(out, "exit_code=0\nstdout:\nbase") {
		t.Fatal("unexpected reviewer tool results")
	}
	expectOutput(t, requests[2], "report", "error:")
}
