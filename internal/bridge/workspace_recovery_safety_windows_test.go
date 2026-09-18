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
	if err = reconcileWorkspaceFixture(ctx, s, q); err == nil {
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
	for range 2 {
		if err = s.rt.agents.reconcileExecutionOperations(ctx, q.Project, s.operationBinding); err != nil {
			t.Fatal("reopened lost-response reconciliation", err)
		}
		receipt, err := s.rt.root.flow.WorkspaceRecovery(ctx, q.Project, q.RunID)
		if err != nil || receipt.Path != intent.Path {
			t.Fatal("original allocation receipt", receipt, err)
		}
	}
	state, err := s.rt.root.flow.QueryRunDetail(ctx, q.Project, q.Goal, q.RunID)
	if err != nil || state.Run.SlotState != "" || state.Class != "effect_unknown" {
		t.Fatal(state, err)
	}
	t.Log("receipt-write rollback retained quarantine; reopened common admission reconciliation completed original receipt and exact slot settlement")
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
			if err := reconcileWorkspaceFixture(context.Background(), s, q); err == nil {
				t.Fatal("unrelated effect released")
			}
			state, err := s.rt.root.flow.QueryRunDetail(context.Background(), q.Project, q.Goal, q.RunID)
			if err != nil || state.Run.SlotState != "quarantined" {
				t.Fatal(state, err)
			}
		})
	}
}
