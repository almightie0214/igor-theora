package bridge

import (
	"context"
	"net/http"
	"path/filepath"
	"reflect"
	"testing"
	"time"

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
	s := &developmentSession{rt: rt, config: DevelopmentSessionConfig{API: api.config, Tasks: []DevelopmentTaskConfig{config}}, processes: map[string]*sessionProcess{"run": {Run: "run", Goal: "goal", Task: "A", Execution: studio.ExecutionScope{Workspace: w, Scratch: scratch, ScopeDigest: [32]byte{1}, Profile: p.ID, Platform: p.Platform, Revision: p.Revision}, Profile: p}}, gates: map[string]*sessionGate{}}
	api.developmentRoutes(s)
	return api, token, s
}
func permissionProposal(t *testing.T, api *LocalAPI, token string) permissionPreview {
	return localResult[permissionPreview](t, api, token, "/api/development/permission/preview", permissionPreviewRequest{Project: "project", Kind: "process", Run: "run", Hours: 1})
}
func TestPermissionPreviewApprovalAndRevocation(t *testing.T) {
	api, token, s := permissionFixture(t)
	p := permissionProposal(t, api, token)
	if p.Approval.ScopeDigest != studio.ProcessDelegationScopeDigest(p.Approval.Scope) || p.Target.Workspace == "" || p.Approval.Approver != api.config.Principal {
		t.Fatal("not bound to trusted target")
	}
	command := permissionApproveRequest{Project: "project", Preview: p.ID, Acknowledged: true}
	first := localResult[studio.ProcessDelegation](t, api, token, "/api/development/permission/approve", command)
	current, err := s.rt.agents.store.CurrentProcessDelegation(context.Background(), "project", "goal", "A")
	if err != nil || current.ID != first.ID {
		t.Fatal("not bound to Task", err)
	}
	s.processes["run"].finished = true
	replay := localResult[studio.ProcessDelegation](t, api, token, "/api/development/permission/approve", command)
	if !reflect.DeepEqual(first, replay) {
		t.Fatal("finished replay changed approval")
	}
	localResult[studio.ProcessDelegationStatus](t, api, token, "/api/development/delegation/revoke", delegationRevokeRequest{Project: "project", Command: "revoke", DelegationID: first.ID, DelegationCommand: first.Payload.Command})
	replay = localResult[studio.ProcessDelegation](t, api, token, "/api/development/permission/approve", command)
	status := localResult[studio.ProcessDelegationStatus](t, api, token, "/api/development/delegation/query", localQuery{Project: "project", Command: first.Payload.Command})
	if !reflect.DeepEqual(first, replay) || len(status.Revocations) != 1 {
		t.Fatal("replay renewed revoked approval")
	}
	if r := localRequest(t, api, token, "/api/development/permission/preview", permissionPreviewRequest{Project: "project", Kind: "process", Run: "run", Hours: 1}); r.Code != 409 {
		t.Fatal("auto-renewed finished/revoked scope")
	}
}
func TestPermissionPreviewRejectsChanges(t *testing.T) {
	cases := map[string]func(*LocalAPI, *developmentSession, string){
		"path": func(_ *LocalAPI, s *developmentSession, _ string) {
			s.processes["run"].Execution.Workspace = t.TempDir()
		},
		"scope": func(_ *LocalAPI, s *developmentSession, _ string) {
			s.processes["run"].Execution.ScopeDigest = [32]byte{9}
		},
		"origin":   func(_ *LocalAPI, s *developmentSession, _ string) { s.processes["run"].Task = "other" },
		"finished": func(_ *LocalAPI, s *developmentSession, _ string) { s.processes["run"].finished = true },
		"profile":  func(_ *LocalAPI, s *developmentSession, _ string) { s.processes["run"].Profile.Revision++ },
		"expired": func(a *LocalAPI, _ *developmentSession, id string) {
			p := a.permissions.previews[id]
			p.ValidUntil = time.Now().Add(-time.Second)
			a.permissions.previews[id] = p
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			api, token, s := permissionFixture(t)
			p := permissionProposal(t, api, token)
			change(api, s, p.ID)
			r := localRequest(t, api, token, "/api/development/permission/approve", permissionApproveRequest{Project: "project", Preview: p.ID, Acknowledged: true})
			if r.Code != 409 || s.processes["run"].ApprovalID != "" {
				t.Fatalf("stale approval accepted: %d", r.Code)
			}
		})
	}
}
func TestPermissionPreviewReconnectAndClientForgery(t *testing.T) {
	api, token, s := permissionFixture(t)
	p := permissionProposal(t, api, token)
	forged := map[string]any{"Project": "project", "Preview": p.ID, "Acknowledged": true, "ScopeDigest": [32]byte{3}}
	if r := localRequest(t, api, token, "/api/development/permission/approve", forged); r.Code != http.StatusBadRequest {
		t.Fatal("client binding accepted")
	}
	if r := localRequest(t, api, token, "/api/development/permission/approve", permissionApproveRequest{Project: "project", Preview: p.ID}); r.Code != 409 {
		t.Fatal("missing acknowledgement accepted")
	}
	next, nextToken, err := s.rt.newLocalAPI(api.config, "http://127.0.0.1:1456")
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	next.developmentRoutes(s)
	if r := localRequest(t, next, nextToken, "/api/development/permission/approve", permissionApproveRequest{Project: "project", Preview: p.ID, Acknowledged: true}); r.Code != 409 {
		t.Fatal("old session preview accepted")
	}
	caller := studio.ProcessCaller{Project: "project", Principal: api.config.Principal, PolicyRevision: api.config.AuthorityRevision, Operator: true}
	if _, err := s.rt.agents.store.ProcessDelegationByCommand(context.Background(), caller, "project", p.ID); err == nil {
		t.Fatal("preview created approval")
	}
}

func TestPermissionInitialTaskDelegationBeforeScope(t *testing.T) {
	api, token, s := permissionFixture(t)
	s.processes = map[string]*sessionProcess{}
	request := taskDelegationPreviewRequest{Project: "project", Goal: "goal", Task: "A", Hours: 1}
	p := localResult[permissionPreview](t, api, token, "/api/development/delegation/preview", request)
	if p.Target.Kind != "task" || p.Approval.Scope.WorktreeRoot != s.config.Tasks[0].Stages[flow.DevelopmentImplement].Development.WorktreeRoot {
		t.Fatal("untrusted initial scope")
	}
	grant := localResult[studio.ProcessDelegation](t, api, token, "/api/development/permission/approve", permissionApproveRequest{Project: "project", Preview: p.ID, Acknowledged: true})
	if grant.Payload.Scope.Task != "A" {
		t.Fatal("wrong Task")
	}
	active := localResult[struct{ Revision uint64 }](t, api, token, "/api/flow/scope/query", localQuery{Project: "project"})
	if active.Revision != 0 {
		t.Fatal("process grant changed Flow scope")
	}
}
