//go:build theora_fixture && windows

package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func publishProductionNodes(t *testing.T, rt *bridgeRuntime) {
	t.Helper()
	b := harnessBundle()
	b.Objective = "protected goal canary"
	b.Edges = nil
	for i := range b.Tasks {
		n := b.Tasks[0].Graph.Nodes[0]
		n.ID, n.Key = flow.NodeID(fmt.Sprintf("produce-%d", i)), flow.NodeKey(fmt.Sprintf("produce-%d", i))
		b.Tasks[i].Graph.Nodes = []flow.Node{n}
		b.Tasks[i].Graph.Edges = nil
		b.Tasks[i].Graph.CompletionNodes = []flow.NodeID{n.ID}
	}
	if _, err := rt.root.flow.Publish(context.Background(), flow.PublishCommand{Project: b.Project, CommandID: "production-publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	approveFlowFixture(t, rt.root.flow, b.Project)
}

func TestProductionBridgeSharedQuotaStopAndOriginalReceipt(t *testing.T) {
	ctx := context.Background()
	config := resolvedTestConfig(t, t.TempDir())
	rt, err := openRuntime(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { rt.Close() }()
	f := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: f})
	one, oc := fixtureOperatorAccount(t, rt, "one")
	two, tc := fixtureOperatorAccount(t, rt, "two")
	bind := fixtureProductionBinding(t, rt, []studio.AccountSnapshot{one, two}, []studio.CodexObservations{oc, tc})
	rt.agents = newAgentRuntime(rt.root)
	publishProductionNodes(t, rt)
	f.block, f.entered = make(chan struct{}), make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() {
		_, err := rt.agents.DispatchNext(ctx, flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "stop-claim", ReplayClass: flow.ReplaySideEffectFree}, bind)
		done <- err
	}()
	select {
	case <-f.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("no dispatch")
	}
	var raw []byte
	var admission studio.AdmissionSnapshot
	if err = rt.database.QueryRowContext(ctx, `SELECT admission FROM studio_runs ORDER BY rowid DESC LIMIT 1`).Scan(&raw); err != nil || json.Unmarshal(raw, &admission) != nil {
		t.Fatal("manifest", err)
	}
	assertSharedQuotaHeld(t, rt, admission, one, two)
	origin := admission.Origin.NodeRun
	caller := flow.ExecutionPolicyCaller{Project: flow.ProjectKey(origin.Project), Principal: "operator", Operator: true, AuthorityRevision: "fixture"}
	if _, err = rt.root.flow.StopExecution(ctx, caller, flow.StopExecutionCommand{Target: flow.ExecutionTarget{Project: flow.ProjectKey(origin.Project), Goal: flow.GoalID(origin.Goal), Task: flow.TaskID(origin.Task)}, CommandID: "stop-live-http", Reason: "fixture scoped stop"}); err != nil {
		t.Fatal(err)
	}
	if err = <-done; err != nil && !errors.Is(err, studio.ErrRunWaiting) {
		t.Fatal("stop settlement did not drain", err)
	}
	if err = rt.Close(); err != nil {
		t.Fatal(err)
	}
	rt, err = openRuntime(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	assertStoppedOAuthReceipt(t, rt, admission, f)
}

func assertStoppedOAuthReceipt(t *testing.T, rt *bridgeRuntime, admission studio.AdmissionSnapshot, f *productionWireFixture) {
	t.Helper()
	ctx := context.Background()
	var run studio.AgentRunID
	var dispatch string
	if err := rt.database.QueryRowContext(ctx, `SELECT run_id,dispatch FROM studio_http_intents LIMIT 1`).Scan(&run, &dispatch); err != nil {
		t.Fatal(err)
	}
	evidence, err := rt.agents.store.DispatchEvidence(ctx, admission.Lane, run, dispatch)
	if err != nil || evidence.OAuth.NoDispatch || evidence.OAuth.Result.Terminal.Effect == "ended" {
		t.Fatal("stop fabricated no-send/termination", err)
	}
	if err = rt.agents.codex.SettleDispatch(ctx, admission.Lane, run, dispatch); err != nil {
		t.Fatal("original receipt replay", err)
	}
	if len(f.bodies) != 1 {
		t.Fatal("restart resent HTTP")
	}
	available, err := rt.root.flow.CallAvailability(ctx, flow.CallRoute(evidence.Reservation.Binding.Route))
	if err != nil || available.Used != 1 {
		t.Fatal("unknown hold lost", available, err)
	}
}

func assertSharedQuotaHeld(t *testing.T, rt *bridgeRuntime, admission studio.AdmissionSnapshot, one, two studio.AccountSnapshot) {
	t.Helper()
	ctx := context.Background()
	q := admission.Origin.NodeRun
	var actual string
	if err := rt.database.QueryRowContext(ctx, `SELECT json_extract(receipt,'$.Binding.Route.Account') FROM studio_selections LIMIT 1`).Scan(&actual); err != nil {
		t.Fatal(err)
	}
	other := one
	if actual == string(one.ID) {
		other = two
	}
	route := flow.CallRoute{Provider: "openai", Group: other.Spec.QuotaGroup, Account: string(other.ID), Model: "fixture-model"}
	r, err := rt.root.flow.ReserveCall(ctx, flow.ReserveCallCommand{Project: flow.ProjectKey(q.Project), CommandID: "shared-probe", RunID: q.RunID, ClaimToken: q.ClaimToken, Epoch: q.Epoch, AgentRun: "shared-probe", Invocation: "shared-inv", Dispatch: "shared-http", Route: route}, (flow.ReserveCallCommand{Project: flow.ProjectKey(q.Project), CommandID: "shared-probe", RunID: q.RunID, ClaimToken: q.ClaimToken, Epoch: q.Epoch, AgentRun: "shared-probe", Invocation: "shared-inv", Dispatch: "shared-http", Route: route}).ExecutionClaim())
	if err != nil || r.ReservationID == "" {
		t.Fatal("second group slot", err)
	}
	available, err := rt.root.flow.CallAvailability(ctx, route)
	if err != nil || available.Available || available.Used != 1 {
		t.Fatal("shared group bypassed", available, err)
	}
	// This fixture reservation never enters Studio or transport.
	_, err = rt.root.flow.SettleCall(ctx, flow.SettleCallCommand{CommandID: "shared-probe-not-sent", Reservation: r, Outcome: flow.CallNotDispatched, EvidenceRef: "fixture-no-transport"})
	if err != nil {
		t.Fatal(err)
	}
}

func TestProductionBridgeOperatorAccountsAndReopen(t *testing.T) {
	ctx := context.Background()
	config := resolvedTestConfig(t, t.TempDir())
	rt, err := openRuntime(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { rt.Close() }()
	f := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: f})
	one, oneCatalog := fixtureOperatorAccount(t, rt, "one")
	two, twoCatalog := fixtureOperatorAccount(t, rt, "two")
	if one.PrincipalRef == two.PrincipalRef || one.Spec.QuotaGroup != two.Spec.QuotaGroup {
		t.Fatal("account/shared group isolation")
	}
	if err = rt.Close(); err != nil {
		t.Fatal(err)
	}
	rt, err = openRuntime(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: f})
	rt.agents = newAgentRuntime(rt.root)
	read, err := rt.agents.store.Account(ctx, one.ID)
	if err != nil || read.CredentialRevision != one.CredentialRevision {
		t.Fatal("grant reopen", err)
	}
	accounts := []studio.AccountSnapshot{one, two}
	bind := fixtureProductionBinding(t, rt, accounts, []studio.CodexObservations{oneCatalog, twoCatalog})
	if err = os.WriteFile(filepath.Join(bind.Execution.Workspace, "x"), []byte("fixture read result"), 0600); err != nil {
		t.Fatal(err)
	}
	publishProductionNodes(t, rt)
	for _, id := range []string{"first", "second"} {
		claim := flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: id, ReplayClass: flow.ReplaySideEffectFree}
		r, err := rt.runNodeRun(ctx, NodeRunCommand{Claim: claim, Binding: bind})
		if err != nil || r.Artifacts["out"].ProducerRun == "" {
			t.Fatalf("production %s result=%+v error=%v", id, r, err)
		}
		if _, err = rt.agents.DispatchNext(ctx, claim, bind); err == nil {
			t.Fatal("replayed Flow claim executed")
		}
	}
	assertProductionWire(t, f)
	assertProductionReceipts(t, rt)
	assertProductionCapacityReleased(t, rt, accounts)
}

func assertProductionWire(t *testing.T, f *productionWireFixture) {
	t.Helper()
	if f.sends["Bearer synthetic-one"] != 2 || f.sends["Bearer synthetic-two"] != 2 {
		t.Fatal("cross-run rotation / within-run pin", f.sends)
	}
	if !strings.Contains(string(f.bodies[0]), "protected goal canary") || !strings.Contains(string(f.bodies[1]), "fixture read result") {
		t.Fatal("protected task/native Tool result missing")
	}
}

func assertProductionReceipts(t *testing.T, rt *bridgeRuntime) {
	t.Helper()
	ctx := context.Background()
	var count int
	if err := rt.database.QueryRowContext(ctx, `SELECT count(*) FROM studio_selection_reservations`).Scan(&count); err != nil || count != 4 {
		t.Fatal("bootstrap reservation duplicated", count, err)
	}
	rows, err := rt.database.QueryContext(ctx, `SELECT result FROM studio_loops`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var r studio.LoopResult
		if rows.Scan(&raw) != nil || json.Unmarshal(raw, &r) != nil {
			t.Fatal("loop readback")
		}
		if r.Outcome != "completed" || len(r.Calls) != 1 || len(r.Dispatches) != 2 || len(r.Budget.SettlementUnsettled) != 0 {
			t.Fatal("incomplete durable loop")
		}
		if len(r.Budget.InvocationMeters) != 2 || r.Budget.InvocationMeterTotal("reasoning").Value != nil {
			t.Fatal("unknown meter lost")
		}
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
}

func assertProductionCapacityReleased(t *testing.T, rt *bridgeRuntime, accounts []studio.AccountSnapshot) {
	t.Helper()
	ctx := context.Background()
	for _, a := range accounts {
		available, err := rt.root.flow.CallAvailability(ctx, flow.CallRoute{Provider: "openai", Group: a.Spec.QuotaGroup, Account: string(a.ID), Model: "fixture-model"})
		if err != nil || available.Used != 0 || !available.Available {
			t.Fatal("Flow call hold leaked", err)
		}
	}
}
