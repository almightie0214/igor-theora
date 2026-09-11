//go:build theora_fixture && windows

package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Only the remote wire is synthetic. OAuth acquisition, Studio selection,
// parallel NodeRun dispatch and Flow quarantine all use production composition.
// HTTP status/Retry-After alone are not trusted no-execution evidence; the
// currently unconnected cooldown/auth repair authority must remain fail closed.
type parallelFailureWire struct {
	*productionWireFixture
	status  int
	entered chan struct{}
	release chan struct{}
	calls   atomic.Int32
}

func (f *parallelFailureWire) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.String() != studio.CodexProfile().Endpoint {
		return f.productionWireFixture.RoundTrip(r)
	}
	f.calls.Add(1)
	select {
	case f.entered <- struct{}{}:
	case <-r.Context().Done():
		return nil, r.Context().Err()
	}
	select {
	case <-f.release:
	case <-r.Context().Done():
		return nil, r.Context().Err()
	}
	if f.status == 0 {
		return nil, errors.New("fixture response lost after send")
	}
	body := `{"error":{"type":"rate_limit_error","code":"rate_limit_exceeded"}}`
	if f.status == 401 {
		body = `{"error":{"type":"authentication_error","code":"invalid_api_key"}}`
	}
	header := make(http.Header)
	header.Set("Retry-After", "120")
	return &http.Response{StatusCode: f.status, Header: header, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func TestParallelProviderFailureQuarantineAndReopen(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
	}{{"cooldown-unproven", 429}, {"auth-unproven", 401}, {"response-lost", 0}} {
		t.Run(tc.name, func(t *testing.T) { runParallelProviderFailure(t, tc.status) })
	}
}

func runParallelProviderFailure(t *testing.T, status int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	config := resolvedTestConfig(t, t.TempDir())
	config.ExecutionCapacity = 2
	rt, err := openRuntime(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { rt.Close() }()
	wire := &parallelFailureWire{productionWireFixture: newProductionWireFixture(t), status: status, entered: make(chan struct{}, 2), release: make(chan struct{})}
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: wire})
	one, oc := fixtureOperatorAccount(t, rt, "failure-one")
	two, tc := fixtureOperatorAccount(t, rt, "failure-two")
	accounts := []studio.AccountSnapshot{one, two}
	binding := fixtureProductionBinding(t, rt, accounts, []studio.CodexObservations{oc, tc})
	binding.Crew.Profile = crew.ProfileID(crew.RoleImplementer)
	rt.agents = newAgentRuntime(rt.root, rt.agents.store)
	publishProductionNodes(t, rt)
	bindings, resources := parallelWorkspaceBindings(t, binding)
	batch, err := rt.agents.DispatchReady(ctx, flow.DispatchCommand{Claim: flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "parallel-failures", Resources: resources}, Concurrency: 2}, bindings)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { batch.Cancel(); batch.Wait() }()
	if len(batch.Runs) != 2 {
		t.Fatalf("runs: %d", len(batch.Runs))
	}
	for range 2 {
		select {
		case <-wire.entered:
		case <-ctx.Done():
			t.Fatal("provider requests did not overlap")
		}
	}
	groupReservations := captureParallelGroupReservations(t, rt, one.Spec.QuotaGroup)
	close(wire.release)
	awaitParallelWaiting(t, rt)
	batch.Cancel()
	waitParallelFailureSettlement(t, ctx, batch)
	assertParallelGroupReservations(t, rt, one.Spec.QuotaGroup, groupReservations)
	assertParallelFailureHolds(t, rt, accounts, wire)
	assertParallelGroupReservations(t, rt, one.Spec.QuotaGroup, groupReservations)
	if err = rt.Close(); err != nil {
		t.Fatal(err)
	}
	rt, err = openRuntime(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: wire})
	assertParallelGroupReservations(t, rt, one.Spec.QuotaGroup, groupReservations)
	assertParallelFailureHolds(t, rt, accounts, wire)
	assertParallelGroupReservations(t, rt, one.Spec.QuotaGroup, groupReservations)
}

func waitParallelFailureSettlement(t *testing.T, ctx context.Context, batch *flow.DispatchBatch) {
	t.Helper()
	for _, run := range batch.Runs {
		select {
		case result := <-run.Done:
			if !errors.Is(result.Err, studio.ErrRunWaiting) || len(result.Receipt.Artifacts) != 0 {
				t.Fatalf("failure settlement: %+v", result)
			}
		case <-ctx.Done():
			t.Fatal("failure settlement did not drain")
		}
	}
	batch.Wait()
}

func assertParallelFailureHolds(t *testing.T, rt *bridgeRuntime, accounts []studio.AccountSnapshot, wire *parallelFailureWire) {
	t.Helper()
	ctx := context.Background()
	rows, err := rt.database.Query(`SELECT dispatch,run_id FROM studio_http_intents ORDER BY dispatch`)
	if err != nil {
		t.Fatal(err)
	}
	type identity struct{ dispatch, run string }
	var ids []identity
	for rows.Next() {
		var id identity
		if err := rows.Scan(&id.dispatch, &id.run); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil || len(ids) != 2 {
		t.Fatalf("dispatch identities: %+v %v", ids, err)
	}
	for _, id := range ids {
		assertParallelFailureIdentity(t, rt, id.dispatch, studio.AgentRunID(id.run), wire.status)
	}
	for _, account := range accounts {
		route := flow.CallRoute{Provider: "openai", Group: account.Spec.QuotaGroup, Account: string(account.ID), Model: "fixture-model"}
		capacity, err := rt.root.flow.CallAvailability(ctx, route)
		if err != nil || capacity.Available || capacity.Used != 1 {
			t.Fatalf("account occupancy/route quarantine: %+v %v", capacity, err)
		}
	}
	if wire.calls.Load() != 2 {
		t.Fatalf("blind replay or duplicate dispatch: %d", wire.calls.Load())
	}
}

func assertParallelFailureIdentity(t *testing.T, rt *bridgeRuntime, dispatch string, run studio.AgentRunID, status int) {
	t.Helper()
	ctx := context.Background()
	var raw []byte
	var admission studio.AdmissionSnapshot
	if err := rt.database.QueryRow(`SELECT admission FROM studio_runs WHERE run_id=?`, run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &admission); err != nil {
		t.Fatal(err)
	}
	lane := admission.Lane
	evidence, err := rt.agents.store.DispatchEvidence(ctx, lane, run, dispatch)
	if err != nil || evidence.OAuth == nil || evidence.OAuth.NoDispatch || evidence.OAuth.Result.Terminal.Effect == "ended" {
		t.Fatalf("failure invented termination: %+v %v", evidence, err)
	}
	assertFailureDiagnostic(t, evidence, status)
	for _, err := range parallelCallActions(func(int) error { return rt.agents.codex.SettleDispatch(ctx, lane, run, dispatch) }) {
		if err != nil {
			t.Fatal("duplicate/late settlement", err)
		}
	}
	b := evidence.Reservation.Binding
	b.CommandID, b.Invocation, b.Dispatch = "replacement-"+dispatch, "replacement-"+dispatch, "replacement-"+dispatch
	if _, err := selectionReservationPort(rt.root.flow).Reserve(ctx, b, fixtureStudioClaim(b)); err == nil {
		t.Fatal("unknown effect permitted replacement reservation")
	}
	if agentDispatchPort(rt.root.flow).Validate(ctx, evidence.Reservation, fixtureStudioClaim(evidence.Reservation.Binding)) == nil {
		t.Fatal("quarantined reservation permitted dispatch")
	}
}

// Capture reservation identities before releasing the HTTP barrier. Read the
// reservations rather than deriving the expected set from possibly damaged holds.
func captureParallelGroupReservations(t *testing.T, rt *bridgeRuntime, group string) []string {
	t.Helper()
	rows, err := rt.database.Query(`SELECT r.id FROM flow_call_reservations r
 JOIN studio_http_intents i ON i.dispatch=r.dispatch ORDER BY r.id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || ids[0] == ids[1] {
		t.Fatalf("expected two distinct in-flight reservations: %v", ids)
	}
	rows.Close()
	assertParallelGroupReservations(t, rt, group, ids)
	return ids
}

func assertParallelGroupReservations(t *testing.T, rt *bridgeRuntime, group string, ids []string) {
	t.Helper()
	// Available can be false solely because provider/model limits are full;
	// Used describes account occupancy. Neither proves group hold durability.
	key, err := json.Marshal([]string{"openai", group})
	if err != nil {
		t.Fatal(err)
	}
	var total, matching int
	err = rt.database.QueryRow(`SELECT count(*),
 COALESCE(sum(CASE WHEN reservation_id IN (?,?) THEN 1 ELSE 0 END),0)
 FROM flow_call_holds WHERE kind='group' AND resource_key=?`, ids[0], ids[1], string(key)).Scan(&total, &matching)
	if err != nil || total != 2 || matching != 2 {
		t.Fatalf("shared group reservation identities lost: total=%d matching=%d want=%v: %v", total, matching, ids, err)
	}
}

func assertFailureDiagnostic(t *testing.T, evidence studio.DispatchEvidence, status int) {
	t.Helper()
	if evidence.Status != status {
		t.Fatalf("failure status lost: %d want %d", evidence.Status, status)
	}
	if status == 0 {
		return
	}
	want := "rate_limit_exceeded"
	if status == 401 {
		want = "invalid_api_key"
	}
	if evidence.OAuth.HTTPError == nil || evidence.OAuth.HTTPError.Code != want {
		t.Fatalf("failure diagnostic lost: %+v", evidence.OAuth.HTTPError)
	}
}

func awaitParallelWaiting(t *testing.T, rt *bridgeRuntime) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var count int
		if err := rt.database.QueryRow("SELECT count(*) FROM studio_loops WHERE state='waiting'").Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count == 2 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("parallel executions did not reach common wait")
}
