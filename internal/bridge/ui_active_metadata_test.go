package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Uses isolated owner stores and real HTTP/browser queries. No provider or
// production execution is started; owner activity is driven between snapshots.
func TestUIActiveMetadata(t *testing.T) {
	if os.Getenv("THEORA_UI_ACCEPTANCE") != "1" {
		t.Skip("native browser acceptance is opt-in")
	}
	s, token, err := StartLocalAPI(t.Context(), resolvedTestConfig(t, t.TempDir()), LocalAPIConfig{Project: "project", Principal: "operator", AuthorityRevision: "policy-v1"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	rt := s.runtime
	// Bind the actual session routes and broadcaster, without starting a provider.
	session := &developmentSession{rt: rt}
	s.handler.developmentRoutes(session)
	session.record("running", nil, nil, 1)
	bundle := harnessBundle()
	bundle.Tasks[0].Workflow.Units = bundle.Tasks[0].Workflow.Units[:1]
	bundle.Tasks[0].Workflow.Requirements = nil
	bundle.Tasks[0].Workflow.Required = []flow.WorkID{"produce"}
	if _, err := rt.root.flow.Publish(t.Context(), flow.PublishCommand{Project: "project", CommandID: "publish", Bundle: bundle}); err != nil {
		t.Fatal(err)
	}
	approveFlowFixture(t, rt.root.flow, "project")
	run := harnessClaim(t, rt.root.flow, "active-metadata")
	manifest := admitDetailFixture(t, rt, run, "workspace.read")
	if err := os.WriteFile(filepath.Join(manifest.Admission.Execution.Workspace, "AGENTS.md"), []byte("isolated tool read\n"), 0600); err != nil {
		t.Fatal(err)
	}
	account, err := rt.agents.store.CreateOAuthAccount(t.Context(), studio.OperatorAccountCommand{Command: "account", Name: "initial"})
	if err != nil {
		t.Fatal(err)
	}
	account, err = rt.agents.store.AccountLifecycle(t.Context(), studio.AccountLifecycleCommand{Command: "disconnect", ID: account.ID, ExpectedRevision: account.Revision, Action: "disconnect"})
	if err != nil {
		t.Fatal(err)
	}
	s.handler.routes["/api/test/activity"] = localRoute{execute: localCommand(func(ctx context.Context, c struct {
		Project flow.ProjectKey
		Kind    string
		Index   int
	}) (any, error) {
		switch c.Kind {
		case "lease":
			return rt.root.flow.RenewLease(ctx, flow.RenewLeaseCommand{Project: run.Project, RunID: run.RunID, Epoch: run.Epoch, ClaimToken: run.ClaimToken, CommandID: fmt.Sprintf("lease-%d", c.Index)})
		case "session":
			session.record(fmt.Sprintf("active-phase-%d", c.Index), nil, nil, 1)
			return session.observe(), nil
		case "settle":
			return rt.root.flow.Settle(ctx, fakeResult(run))
		case "tool", "read_error":
			path := "AGENTS.md"
			if c.Kind == "read_error" {
				path = "missing"
			}
			out, err := rt.agents.store.DispatchTool(ctx, studio.ToolCall{Lane: manifest.Admission.Lane, Run: manifest.ID, Invocation: "active-invocation", ID: fmt.Sprintf("%s-%d", c.Kind, c.Index), Tool: "workspace.read", Path: path})
			if err != nil {
				t.Logf("isolated tool owner: %v", err)
			}
			return out, err
		case "account":
			var err error
			account, err = rt.agents.store.RenameAccount(ctx, studio.OperatorAccountCommand{Command: fmt.Sprintf("rename-%d", c.Index), ID: account.ID, ExpectedRevision: account.Revision, Name: fmt.Sprintf("account-%d", c.Index)})
			return account, err
		default:
			return nil, fmt.Errorf("unknown test activity")
		}
	})}
	result := acceptanceBrowser(t, s, token, map[string]any{"phase": "active-metadata", "baseline": os.Getenv("ACTIVE_METADATA_BASELINE") == "1"})
	raw, _ := json.Marshal(result)
	t.Log(string(raw))
	if name := os.Getenv("ACTIVE_METADATA_EVIDENCE"); name != "" {
		if err := os.WriteFile(name, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
