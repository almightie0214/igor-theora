package bridge

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Exercise the real Bridge ports and durable Flow owner, not an in-memory
// capacity substitute. The two Projects deliberately share opaque quota keys.
func TestParallelReservationLastSlotAcrossProjects(t *testing.T) {
	for _, shared := range []string{"account", "group"} {
		t.Run(shared, func(t *testing.T) {
			rt, commands := parallelCallFixture(t, shared)
			port := selectionReservationPort(rt.root.flow)
			var results [2]studio.ReservationResult
			errs := parallelCallActions(func(i int) error {
				var err error
				results[i], err = port.Reserve(context.Background(), commands[i], fixtureStudioClaim(commands[i]))
				return err
			})
			winner := -1
			for i, result := range results {
				if errs[i] != nil {
					t.Fatal(errs[i])
				}
				if result.ReservationID != "" {
					if winner != -1 {
						t.Fatal("shared last slot reserved twice")
					}
					winner = i
				} else if result.Reason != "capacity_wait" {
					t.Fatalf("missing wait reason: %+v", result)
				}
			}
			if winner == -1 {
				t.Fatal("no winner")
			}
			assertParallelCallReplay(t, rt, commands, results)
			assertBusyFailoverAndLateRelease(t, rt, commands[1-winner], results[winner])
		})
	}
}

func parallelCallFixture(t *testing.T, shared string) (*bridgeRuntime, [2]studio.CallBinding) {
	t.Helper()
	ctx := context.Background()
	config := resolvedTestConfig(t, t.TempDir())
	config.ExecutionCapacity = 2
	rt, err := openRuntime(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close() })
	var commands [2]studio.CallBinding
	for i := range commands {
		project := flow.ProjectKey(fmt.Sprintf("project-%d", i))
		bundle := harnessBundle()
		bundle.Project = project
		if _, err = rt.root.flow.Publish(ctx, flow.PublishCommand{Project: project, CommandID: "publish", Bundle: bundle}); err != nil {
			t.Fatal(err)
		}
		approveFlowFixture(t, rt.root.flow, project)
		claim, err := rt.root.flow.Claim(ctx, flow.ClaimCommand{Project: project, Goal: bundle.ID, CommandID: "claim"})
		if err != nil || claim.Request == nil {
			t.Fatalf("claim: %+v %v", claim, err)
		}
		q := claim.Request
		route := studio.SelectionRoute{Provider: "openai", Group: "shared", Account: "same-account", Model: "fixture-model"}
		limits := flow.CallLimits{Provider: 4, Group: 4, Account: 1, Model: 4}
		if shared == "group" {
			route.Account = fmt.Sprintf("alias-%d", i)
			limits.Group, limits.Account = 1, 2
		}
		if err = rt.root.flow.ConfigureCallRoute(ctx, flow.CallRoute(route), limits); err != nil {
			t.Fatal(err)
		}
		id := string(project)
		commands[i] = studio.CallBinding{Project: id, CommandID: "reserve", RunID: q.RunID, ClaimToken: q.ClaimToken, Epoch: q.Epoch, AgentRun: id, Invocation: id, Dispatch: id, Route: route}
	}
	return rt, commands
}

func parallelCallActions(action func(int) error) [2]error {
	var wg sync.WaitGroup
	var errs [2]error
	start := make(chan struct{})
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			errs[i] = action(i)
		}(i)
	}
	close(start)
	wg.Wait()
	return errs
}

func assertParallelCallReplay(t *testing.T, rt *bridgeRuntime, commands [2]studio.CallBinding, want [2]studio.ReservationResult) {
	t.Helper()
	port := selectionReservationPort(rt.root.flow)
	errs := parallelCallActions(func(i int) error {
		got, err := port.Reserve(context.Background(), commands[i], fixtureStudioClaim(commands[i]))
		if err == nil && got != want[i] {
			return fmt.Errorf("reservation replay changed: %+v", got)
		}
		return err
	})
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func assertBusyFailoverAndLateRelease(t *testing.T, rt *bridgeRuntime, waiting studio.CallBinding, active studio.ReservationResult) {
	t.Helper()
	ctx := context.Background()
	reserve, dispatch := selectionReservationPort(rt.root.flow), agentDispatchPort(rt.root.flow)
	waiting.Route = active.Binding.Route
	waiting.CommandID, waiting.Invocation, waiting.Dispatch = "failover", "failover", "failover"
	wait, err := reserve.Reserve(ctx, waiting, fixtureStudioClaim(waiting))
	if err != nil || wait.Reason != "capacity_wait" || wait.ReservationID != "" {
		t.Fatalf("busy account failover: %+v %v", wait, err)
	}
	if err = dispatch.Validate(ctx, wait, fixtureStudioClaim(wait.Binding)); err == nil {
		t.Fatal("wait receipt authorized dispatch")
	}
	ended := studio.DispatchEvidence{OAuth: &studio.OAuthDispatchEvidence{Result: studio.InvocationResult{Terminal: studio.InvocationTerminal{Effect: "ended"}}}}
	for _, err := range parallelCallActions(func(int) error { return settleFixtureDispatch(ctx, dispatch, active, ended) }) {
		if err != nil {
			t.Fatal(err)
		}
	}
	// A capacity_wait command stays immutable; only a fresh attempt can proceed.
	replay, err := reserve.Reserve(ctx, waiting, fixtureStudioClaim(waiting))
	if err != nil || replay != wait {
		t.Fatalf("wait replay changed: %+v %v", replay, err)
	}
	waiting.CommandID, waiting.Invocation, waiting.Dispatch = "after-end", "after-end", "after-end"
	next, err := reserve.Reserve(ctx, waiting, fixtureStudioClaim(waiting))
	if err != nil || next.ReservationID == "" || next.ReservationID == active.ReservationID {
		t.Fatalf("failover after termination: %+v %v", next, err)
	}
	assertOldCallCannotReleaseSuccessor(t, rt, active, next, ended)
}

func assertOldCallCannotReleaseSuccessor(t *testing.T, rt *bridgeRuntime, old, next studio.ReservationResult, ended studio.DispatchEvidence) {
	t.Helper()
	ctx := context.Background()
	port := agentDispatchPort(rt.root.flow)
	for _, err := range parallelCallActions(func(int) error { return settleFixtureDispatch(ctx, port, old, ended) }) {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, field := range []string{"token", "route"} {
		forged := next
		if field == "token" {
			forged.Binding.ClaimToken = "stale"
		} else {
			forged.Binding.Route.Account = "foreign"
		}
		if port.Validate(ctx, forged, fixtureStudioClaim(forged.Binding)) == nil || settleFixtureDispatch(ctx, port, forged, ended) == nil {
			t.Fatalf("%s mismatch accepted", field)
		}
	}
	if port.Validate(ctx, old, fixtureStudioClaim(old.Binding)) == nil || port.Validate(ctx, next, fixtureStudioClaim(next.Binding)) != nil {
		t.Fatal("late result released successor or revived old dispatch")
	}
	// A completed remote invocation can coexist with an unresolved local Tool:
	// the provider hold is gone, but the NodeRun effect slot must remain fenced.
	b := old.Binding
	unknown := studio.ToolQuarantine{Project: b.Project, RunID: b.RunID, Epoch: b.Epoch, ClaimToken: b.ClaimToken, CommandID: "local-tool", ResultID: "local-tool", AgentRun: studio.AgentRunID(b.AgentRun), Class: "effect_unknown", EffectState: "unknown", ReplayClass: "unknown"}
	if err := toolQuarantinePort(rt.root.flow)(ctx, unknown); err != nil {
		t.Fatal(err)
	}
	var state string
	if err := rt.database.QueryRow(`SELECT state FROM flow_slots WHERE run_id=?`, b.RunID).Scan(&state); err != nil || state != "quarantined" {
		t.Fatalf("local Tool effect lost: %s %v", state, err)
	}
	if err := port.Validate(ctx, next, fixtureStudioClaim(next.Binding)); err != nil {
		t.Fatal("sibling provider slot affected by local Tool", err)
	}
}
