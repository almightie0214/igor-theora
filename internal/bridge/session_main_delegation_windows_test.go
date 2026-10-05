//go:build theora_fixture && windows

package bridge

import (
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestMainFallbackInvestigationDelegation(t *testing.T) {
	for _, mode := range []string{"active", "absent", "revoked", "policy", "scope"} {
		t.Run(mode, func(t *testing.T) {
			f := newSessionFixture(t, func(f *sessionFixture) {
				for i := range f.session.Tasks {
					for stage, b := range f.session.Tasks[i].Stages {
						b.Development.IntegrationGitTarget.BranchRef = "refs/heads/saved"
						f.session.Tasks[i].Stages[stage] = b
					}
				}
			})
			f.bundle.Tasks = f.bundle.Tasks[:1]
			f.bundle.Edges = nil
			f.bundle.Tasks[0].Workflow.Units[0].MainIntegration = true
			work := f.bundle.Tasks[0].Workflow.Units[0].ID
			f.api(t, "/api/flow/publish", flow.PublishCommand{Project: "project", CommandID: "delegation-publish", Bundle: f.bundle}, nil)
			session := f.server.development
			ctx := t.Context()
			original, err := session.taskProcessScope(ctx, f.bundle.ID, "A", "")
			if err != nil {
				t.Fatal(err)
			}
			main, err := session.taskProcessScope(ctx, f.bundle.ID, "A", work)
			if err != nil || main.IntegrationGitTarget.BranchRef != "refs/heads/main" {
				t.Fatal("Flow main scope unavailable", main, err)
			}
			caller := studio.ProcessCaller{Project: "project", Principal: "operator", PolicyRevision: "session", Operator: true}
			store := f.server.runtime.agents.store
			if mode != "absent" {
				grant, grantErr := store.DevelopmentAccess(ctx, caller, original)
				if grantErr != nil {
					t.Fatal(grantErr)
				}
				if mode == "revoked" {
					if err = store.RevokeProcessDelegation(ctx, caller, "project", grant.ID, "revoke"); err != nil {
						t.Fatal(err)
					}
				}
			}
			if mode == "policy" {
				session.config.API.AuthorityRevision = "changed"
			}
			if mode == "scope" {
				main.ScratchRoot = t.TempDir()
			}
			_, err = session.investigationDelegation(ctx, main)
			if mode != "active" {
				if err == nil {
					t.Fatal("main recovery broadened authority", mode)
				}
				return
			}
			if err != nil {
				t.Fatal("first main Prepare conflict lost saved Gate authority", err)
			}
			if _, err = store.ValidateTaskDelegation(ctx, "project", "session", main); err != nil {
				t.Fatal("main Investigation continuation lacks exact authority", err)
			}
		})
	}
}
