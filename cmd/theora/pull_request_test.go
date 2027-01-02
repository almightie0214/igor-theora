package main_test

import (
	"encoding/json"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/github"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// fakeGitHub plays GitHub's own MCP server.
type fakeGitHub struct {
	sync.Mutex
	command []string // starts it
	calls   []string
	listed  map[string]any // arguments of list_pull_requests
	wrote   map[string]any // by the last call that changes something
	// says is what each tool, or method of the tool that reads a pull request, answers with. A string is why it refuses.
	// For actions_list, actions:<status> answers for a status filter and the method answers for the rest.
	says map[string]any
}

func newGitHub(t *testing.T, home, profile string) *fakeGitHub {
	t.Helper()
	g := &fakeGitHub{says: map[string]any{}}
	g.command = mcpCommand(t, "github-mcp-server.mjs", mcpRPC(t, []string{"create_pull_request", "merge_pull_request"}, func(tool string, args map[string]any) (string, bool) {
		g.Lock()
		defer g.Unlock()
		g.calls = append(g.calls, tool)
		if !github.Reads(tool) {
			g.wrote = args
		} else if tool == "list_pull_requests" {
			g.listed = args
		}
		if method, ok := args["method"].(string); ok {
			tool = method
			if filter, ok := args["workflow_runs_filter"].(map[string]any); ok && method == "list_workflow_runs" && args["branch"] == nil && filter["branch"] == nil {
				if status, ok := filter["status"].(string); ok && g.says["actions:"+status] != nil {
					tool = "actions:" + status
				}
			}
		}
		if why, ok := g.says[tool].(string); ok {
			return why, true
		}
		data, _ := json.Marshal(g.says[tool])
		return string(data), false
	}))
	testdir.WriteMCPServers(t, home, profile, map[string]config.MCPServer{"github": {Command: g.command, External: new(false)}})
	return g
}

// pull puts a pull request there, with nothing found about it yet.
func (g *fakeGitHub) pull(number int, branch, commit string) {
	side := func(ref, sha string) map[string]any {
		return map[string]any{"ref": ref, "sha": sha, "repo": map[string]string{"full_name": "almond-lab/demo-kit"}}
	}
	pull := map[string]any{"number": number, "title": "세션을 만료 전에 새로 받기", "state": "open", "mergeable_state": "clean", "commits": 3, "additions": 64, "deletions": 18,
		"html_url": "https://github.com/almond-lab/demo-kit/pull/128", "user": map[string]string{"login": "haneul-p"}, "head": side(branch, commit), "base": side("main", commit)}
	g.Lock()
	defer g.Unlock()
	g.says = map[string]any{"list_pull_requests": []any{pull}, "get": pull, "get_check_runs": map[string]any{"check_runs": []any{}}, "get_status": map[string]any{"statuses": []any{}}, "get_reviews": []any{}, "get_review_comments": map[string]any{"review_threads": []any{}}}
}

func (g *fakeGitHub) called() []string {
	g.Lock()
	defer g.Unlock()
	return slices.Clone(g.calls)
}

// A screen that shows a pull request only reads at GitHub. What the person merges is what they saw of it, and a server that
// they turned off hears nothing more. The connection ends without an error and leaves nothing, whether they turn the server
// off or the console ends over it.
func TestConsolePullRequest(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	g := newGitHub(t, home, profile)
	repo := projectRepo(t)
	git := func(args ...string) string { return mustGit(t, repo, args...) }
	git("remote", "add", "origin", "git@github.com:almond-lab/demo-kit.git")
	git("switch", "-c", "fix/session")
	commit := git("rev-parse", "HEAD")
	git("update-ref", "refs/remotes/origin/fix/session", commit)
	g.pull(128, "fix/session", commit)
	c := startConsole(t, home, profile, testdir.ModelServer(t, testdir.Fixed(testdir.Text("Ready."))))
	line := "/api/projects/pull-request?age=0&repo=" + url.QueryEscape(repo)
	var state struct {
		Pull  *github.Pull
		Place string
	}
	c.get(line, &state)
	if state.Pull == nil || state.Pull.Number != 128 || state.Pull.Commits != 3 {
		t.Fatalf("pull request: %+v", state.Pull)
	}
	if i := slices.IndexFunc(g.called(), func(tool string) bool { return !github.Reads(tool) }); i >= 0 {
		t.Fatalf("a screen that shows a pull request called %s", g.called()[i])
	}
	g.Lock()
	g.says["merge_pull_request"] = map[string]any{"merged": true}
	g.Unlock()
	merge := map[string]any{"repo": repo, "place": state.Place, "number": 128, "commit": commit, "how": "squash"}
	git("remote", "set-url", "origin", "git@github.com:almond-lab/another.git")
	c.call("POST", "/api/projects/pull-request/merge", merge, 409)
	git("remote", "set-url", "origin", "git@github.com:almond-lab/demo-kit.git")
	c.call("POST", "/api/projects/pull-request/merge", merge, 200)
	if want := map[string]any{"owner": "almond-lab", "repo": "demo-kit", "pullNumber": 128.0, "merge_method": "squash", "expectedHeadSha": commit}; !maps.Equal(g.wrote, want) {
		t.Fatalf("merged %v, want %v", g.wrote, want)
	}
	heard := len(g.called())
	c.call("PUT", "/api/mcp/github/on", map[string]bool{"on": false}, 200)
	state.Pull = nil
	c.get(line, &state)
	if state.Pull != nil || len(g.called()) != heard {
		t.Fatalf("with the server off: %+v, calls %v", state.Pull, g.called()[heard:])
	}
	c.call("PUT", "/api/mcp/github/on", map[string]bool{"on": true}, 200)
	if c.get(line, &state); state.Pull == nil {
		t.Fatal("no pull request with the server on again")
	}
	c.quit() // It fails the test when the console ends with an error.
	if said := c.tail(); strings.Contains(said, "연결을 정리하지 못함") {
		t.Fatalf("ending the connection: %s", said)
	}
	if left, err := os.ReadDir(filepath.Join(home, config.MCPTests)); err != nil || len(left) != 0 {
		t.Fatalf("left of the connections: %v, %v", left, err)
	}
}
