package main_test

import (
	"net/url"
	"slices"
	"testing"

	"github.com/almightie0214/igor-theora/core/github"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// The GitHub screen shows the open pull requests of the repository and its active Actions runs whichever branch the
// folder is on. When one part fails the other stays, and a server that is off is asked nothing.
func TestConsoleGitHub(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	g := newGitHub(t, home, profile)
	repo := projectRepo(t)
	git := func(args ...string) string { return mustGit(t, repo, args...) }
	git("remote", "add", "origin", "git@github.com:almond-lab/demo-kit.git")
	g.pull(128, "fix/session", git("rev-parse", "HEAD"))
	runs := map[string]any{
		"actions:in_progress": map[string]any{"total_count": 1, "workflow_runs": []any{map[string]any{"id": 501, "name": "CI", "run_number": 7, "status": "in_progress", "head_branch": "fix/session", "html_url": "https://github.com/almond-lab/demo-kit/actions/runs/501"}}},
		"actions:queued":      map[string]any{"total_count": 1, "workflow_runs": []any{map[string]any{"id": 502, "name": "Lint", "run_number": 8, "status": "queued", "head_branch": "feature/other", "html_url": "https://github.com/almond-lab/demo-kit/actions/runs/502"}}},
		"actions:waiting":     map[string]any{"total_count": 0, "workflow_runs": []any{}},
		"actions:requested":   map[string]any{"total_count": 0, "workflow_runs": []any{}},
		"list_workflow_runs":  "status code: 500",
	}
	g.Lock()
	for key, value := range runs {
		g.says[key] = value
	}
	g.Unlock()
	c := startConsole(t, home, profile, testdir.ModelServer(t, testdir.Fixed(testdir.Text("Ready."))))
	line := "/api/projects/github?age=0&repo=" + url.QueryEscape(repo)
	type seen struct {
		Repository string
		Place      string
		Off        string
		Pulls      []github.Pull
		PullsAt    string `json:"pulls_at"`
		Runs       []github.WorkflowRun
		PullsFail  *github.Failure `json:"pulls_failed"`
		RunsFail   *github.Failure `json:"runs_failed"`
	}
	read := func() (state seen) { c.get(line, &state); return state }
	state := read()
	checkGitHubList(t, g, state.Pulls, state.Runs)
	if state.Repository != "almond-lab/demo-kit" || state.Place != "github.com/almond-lab/demo-kit" || state.Off != "" {
		t.Fatalf("place: %+v", state)
	}
	// When the pull requests fail, the runs stay and the reason is there.
	g.Lock()
	pulls := g.says["list_pull_requests"]
	g.says["list_pull_requests"] = "status code: 404"
	g.Unlock()
	state = read()
	checkFailure(t, state.PullsFail, github.NoAccess, state.RunsFail, len(state.Runs), 2)
	if state.PullsAt == "" {
		t.Fatal("missing time of last successful read")
	}
	// When the runs fail, the pull requests stay.
	g.Lock()
	g.says["list_pull_requests"] = pulls
	for key := range runs {
		g.says[key] = "status code: 500"
	}
	g.Unlock()
	state = read()
	checkFailure(t, state.RunsFail, github.Offline, state.PullsFail, len(state.Pulls), 1)

	// A server that is off is asked nothing.
	heard := len(g.called())
	c.call("PUT", "/api/mcp/github/on", map[string]bool{"on": false}, 200)
	state = read()
	if state.Off != "github.com" || len(state.Pulls) != 0 || len(state.Runs) != 0 || len(g.called()) != heard {
		t.Fatalf("with the server off: %+v, calls %v", state, g.called()[heard:])
	}
	g.Lock()
	for key, value := range runs {
		g.says[key] = value
	}
	g.Unlock()
	c.call("PUT", "/api/mcp/github/on", map[string]bool{"on": true}, 200)
	state = read()
	checkGitHubList(t, g, state.Pulls, state.Runs)
}

func checkFailure(t *testing.T, failed *github.Failure, why string, other *github.Failure, count, want int) {
	t.Helper()
	if failed == nil || failed.Why != why || other != nil || count != want {
		t.Fatalf("wanted %s and %d results on the other side, got %v and %d (%v)", why, want, failed, count, other)
	}
}

func checkGitHubList(t *testing.T, g *fakeGitHub, pulls []github.Pull, runs []github.WorkflowRun) {
	t.Helper()
	g.Lock()
	args := g.listed
	g.Unlock()
	if args["state"] != "open" || args["head"] != nil || args["base"] != nil {
		t.Fatalf("not all open pull requests: %v", args)
	}
	if len(pulls) != 1 || pulls[0].Number != 128 || pulls[0].Branch != "fix/session" {
		t.Fatalf("pulls: %+v", pulls)
	}
	if len(runs) != 2 || runs[0].Name != "CI" || runs[0].Status != "in_progress" || runs[1].Name != "Lint" || runs[1].Branch != "feature/other" {
		t.Fatalf("runs: %+v", runs)
	}
	if i := slices.IndexFunc(g.called(), func(tool string) bool { return !github.Reads(tool) }); i >= 0 {
		t.Fatalf("the GitHub screen called %s", g.called()[i])
	}
}
