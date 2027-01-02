package main_test

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Theora has no model for the roles that the person left open while no list can be read, and the Task says which those are.
func TestTaskMissingRolesLeavesChatAvailable(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	repo := projectRepo(t)
	id := registerTask(t, home, profile, repo, "Missing roles", "Finished")
	var offline atomic.Bool
	offline.Store(true)
	model := testdir.ModelHandler(t, testdir.Turns(testdir.Text("Ready.")))
	c := startConsole(t, home, profile, testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if offline.Load() {
			http.Error(w, "offline", http.StatusServiceUnavailable)
			return
		}
		model(w, r)
	}))
	c.waitCleanup()
	events := c.events(t.Context(), "")

	unsized := modelTarget("openai", "chat")
	unsized.ContextWindow = 0
	only := config.Roles{Orchestrator: []config.Target{unsized}}
	c.call("PUT", "/api/settings/roles", map[string]any{"roles": only}, 200)
	got := string(c.call("POST", "/api/tasks/"+id+"/run", nil, 409))
	if !strings.Contains(got, "작업 모델") || !strings.Contains(got, "검토 모델") || strings.Contains(got, "총괄 모델") {
		t.Fatal(got)
	}
	offline.Store(false)
	path := c.createConversation(repo, "Hello")
	c.waitReply(events, path, "Ready.")
	target := only.Orchestrator[0]
	only.Reviewer = []config.Target{target, target}
	problem := string(c.call("PUT", "/api/settings/roles", map[string]any{"roles": only}, 400))
	if !strings.Contains(problem, `"role":"reviewer"`) || !strings.Contains(problem, "검토 모델 · 2번째 대상: 중복") || strings.Contains(problem, "roles.") {
		t.Fatal(problem)
	}
	writeSettings(t, home, only)
	got = string(c.call("POST", "/api/tasks/"+id+"/run", nil, 409))
	if !strings.Contains(got, "theora.json: 검토 모델 · 2번째 대상: 중복") {
		t.Fatal(got)
	}
}
