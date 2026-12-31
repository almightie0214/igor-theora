package main_test

import (
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestTaskMissingRolesLeavesChatAvailable(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	repo := projectRepo(t)
	id := registerTask(t, home, profile, repo, "Missing roles", "Finished")
	model := testdir.ModelServer(t, testdir.Turns(testdir.Text("Ready.")))
	c := startConsole(t, home, profile, model)
	c.waitCleanup()
	events := c.events(t.Context(), "")

	only := config.Roles{Orchestrator: []config.Target{modelTarget("openai", "chat")}}
	c.call("PUT", "/api/settings/roles", map[string]any{"roles": only}, 200)
	got := string(c.call("POST", "/api/tasks/"+id+"/run", nil, 409))
	if !strings.Contains(got, "구현자 모델") || !strings.Contains(got, "리뷰어 모델") || strings.Contains(got, "조율자") {
		t.Fatal(got)
	}
	path := c.createConversation(repo, "Hello")
	c.waitReply(events, path, "Ready.")
	target := only.Orchestrator[0]
	only.Reviewer = []config.Target{target, target}
	problem := string(c.call("PUT", "/api/settings/roles", map[string]any{"roles": only}, 400))
	if !strings.Contains(problem, `"role":"reviewer"`) || !strings.Contains(problem, "리뷰어 · 2번째 대상: 중복") || strings.Contains(problem, "roles.") {
		t.Fatal(problem)
	}
	writeSettings(t, home, only)
	got = string(c.call("POST", "/api/tasks/"+id+"/run", nil, 409))
	if !strings.Contains(got, "theora.json: 리뷰어 · 2번째 대상: 중복") {
		t.Fatal(got)
	}
}
