//go:build theora_fixture && windows

package bridge

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestDevelopmentWorkspaceRecoveryRollbackAndReopen(t *testing.T) {
	s, _, q, intent := workspaceRecoveryFixture(t)
	ctx := context.Background()
	config := resolvedTestConfig(t, filepath.Dir(s.rt.lease.file.Name()))
	// Fault injection changes no owner rows: fail the final existing receipt write
	// to prove operation settlement, slot release and Node readiness roll back.
	_, err := s.rt.database.Exec(`CREATE TRIGGER fail_workspace_confirmation BEFORE INSERT ON flow_receipts
 WHEN NEW.command_id LIKE 'workspace-recovered-%' BEGIN SELECT RAISE(ABORT,'injected confirmation loss'); END`)
	if err != nil {
		t.Fatal(err)
	}
	command := sessionWorkspaceRecoveryCommand{Project: q.Project, Run: q.RunID}
	if _, err = s.recoverWorkspace(ctx, command); err == nil {
		t.Fatal("fault not reached")
	}
	if _, err = os.Stat(filepath.Join(filepath.Dir(intent.Path), "receipt.json")); err != nil {
		t.Fatal("Studio completion lost", err)
	}
	if _, err = s.rt.root.flow.ReadWorkspaceRecoverySource(ctx, q.Project, q.RunID); err != nil {
		t.Fatal("partial Flow commit", err)
	}
	if _, err = s.rt.database.Exec(`DROP TRIGGER fail_workspace_confirmation`); err != nil {
		t.Fatal(err)
	}
	if err = s.rt.Close(); err != nil {
		t.Fatal(err)
	}
	s.rt, err = openRuntime(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.rt.Close() })
	api, token, err := s.rt.newLocalAPI(LocalAPIConfig{Project: q.Project, Principal: "operator", AuthorityRevision: "recovery-test", Mutations: true}, "http://127.0.0.1:1456")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(api.Close)
	api.sessionRecoveryRoutes(s)
	response := localRequest(t, api, token, "/api/development/workspace/recover", command)
	if response.Code != 200 {
		t.Fatal(response.Code, response.Body.String())
	}
	response = localRequest(t, api, token, "/api/development/workspace/recover", command)
	if response.Code != 200 {
		t.Fatal("lost response replay", response.Code, response.Body.String())
	}
	state, err := s.rt.root.flow.QueryRunDetail(ctx, q.Project, q.Goal, q.RunID)
	if err != nil || state.Run.SlotState != "" || state.Class != "effect_unknown" {
		t.Fatal(state, err)
	}
	t.Log("receipt-write rollback retained quarantine; reopened normal API completed original receipt and exact slot settlement")
}

func TestDevelopmentWorkspaceRecoveryRetainsUnrelatedEffects(t *testing.T) {
	for _, kind := range []string{"operation", "call"} {
		t.Run(kind, func(t *testing.T) {
			s, _, q, _ := workspaceRecoveryFixture(t, func(rt *bridgeRuntime, q flow.ExecutionRequest) {
				if kind == "operation" {
					ok, err := rt.root.flow.ReserveExecutionOperation(context.Background(), q, "other", q.Resources.OperationKeys[0])
					if err != nil || !ok {
						t.Fatal(ok, err)
					}
					if err = rt.root.flow.SettleExecutionOperation(context.Background(), q, "other", true); err != nil {
						t.Fatal(err)
					}
					return
				}
				route := flow.CallRoute{Provider: "recovery-test", Group: "group", Account: "account", Model: "model"}
				if err := rt.root.flow.ConfigureCallRoute(context.Background(), route, flow.CallLimits{Provider: 1, Group: 1, Account: 1, Model: 1}); err != nil {
					t.Fatal(err)
				}
				c := flow.ReserveCallCommand{Project: q.Project, CommandID: "held-call", RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, AgentRun: "agent", Invocation: "invocation", Dispatch: "dispatch", Route: route}
				if _, err := rt.root.flow.ReserveCall(context.Background(), c, c.ExecutionClaim()); err != nil {
					t.Fatal(err)
				}
			})
			if _, err := s.recoverWorkspace(context.Background(), sessionWorkspaceRecoveryCommand{Project: q.Project, Run: q.RunID}); err == nil {
				t.Fatal("unrelated effect released")
			}
			state, err := s.rt.root.flow.QueryRunDetail(context.Background(), q.Project, q.Goal, q.RunID)
			if err != nil || state.Run.SlotState != "quarantined" {
				t.Fatal(state, err)
			}
		})
	}
}
