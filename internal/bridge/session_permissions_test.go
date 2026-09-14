package bridge

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func permissionFixture(t *testing.T) (*LocalAPI, string, *developmentSession) {
	t.Helper()
	api, token, rt := localAPIFixture(t, true)
	p := studio.ProcessProfiles()[0]
	w, scratch := t.TempDir(), t.TempDir()
	bundle := harnessBundle()
	if _, err := rt.root.flow.Publish(context.Background(), flow.PublishCommand{Project: "project", CommandID: "permission-fixture", Bundle: bundle}); err != nil {
		t.Fatal(err)
	}
	config := DevelopmentTaskConfig{Goal: "goal", Task: "A", GoExecutable: filepath.Join(w, "go.exe"), Stages: map[flow.DevelopmentStage]AgentBinding{flow.DevelopmentImplement: {ProcessTools: true, Execution: studio.ExecutionScope{Scratch: scratch}, Development: &DevelopmentBinding{GitRepository: w, WorktreeRoot: w, IntegrationGitTarget: studio.IntegrationGitTarget{RepositoryRefKey: "target", Identity: "fixture"}}}}}
	s := &developmentSession{rt: rt, config: DevelopmentSessionConfig{API: api.config, Tasks: []DevelopmentTaskConfig{config}}, processes: map[string]*sessionProcess{"run": {Run: "run", Goal: "goal", Task: "A", Execution: studio.ExecutionScope{Workspace: w, Scratch: scratch, ScopeDigest: [32]byte{1}, Profile: p.ID, Platform: p.Platform}, Profile: p}}, gates: map[string]*sessionGate{}}
	api.developmentRoutes(s)
	return api, token, s
}
func TestDevelopmentTaskAccessWithoutPrompt(t *testing.T) {
	api, _, session := permissionFixture(t)
	scope, err := session.taskProcessScope(context.Background(), "goal", "A")
	if err != nil {
		t.Fatal(err)
	}
	// The fixture roots and intent are resolved by the same product owner.
	caller := studio.ProcessCaller{Project: "project", Principal: api.config.Principal, PolicyRevision: api.config.AuthorityRevision, Operator: true}
	grant, err := session.rt.agents.store.DevelopmentAccess(context.Background(), caller, scope)
	if err != nil {
		t.Fatal(err)
	}
	again, err := session.rt.agents.store.DevelopmentAccess(context.Background(), caller, scope)
	if err != nil || grant.ID != again.ID {
		t.Fatal("current access was not reused", err)
	}
	for _, route := range []string{"/api/development/permission/preview", "/api/development/permission/approve", "/api/development/delegation/preview"} {
		if _, ok := api.routes[route]; ok {
			t.Fatal("obsolete approval route", route)
		}
	}
}
