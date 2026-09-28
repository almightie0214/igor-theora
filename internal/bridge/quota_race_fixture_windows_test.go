//go:build theora_fixture && windows

package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type quotaRaceTransport struct {
	base           http.RoundTripper
	calls          atomic.Int32
	account        string
	quotaWorkspace atomic.Pointer[string]
}

func (t *quotaRaceTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if workspace := t.quotaWorkspace.Load(); workspace != nil && strings.HasSuffix(r.URL.Path, "/wham/usage") && r.Header.Get("ChatGPT-Account-ID") == *workspace {
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"rate_limit":{"primary_window":{"used_percent":100,"limit_window_seconds":18000,"reset_at":2000000000}}}`)), Request: r}, nil
	}
	if r.URL.String() != studio.CodexProfile().Endpoint {
		return t.base.RoundTrip(r)
	}
	if t.calls.Add(1) == 1 {
		t.account = r.Header.Get("Authorization")
		workspace := r.Header.Get("ChatGPT-Account-ID")
		t.quotaWorkspace.Store(&workspace)
		return &http.Response{StatusCode: 429, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"error":{"code":"insufficient_quota"}}`)), Request: r}, nil
	}
	return t.base.RoundTrip(r)
}

func TestParallelPreDispatchQuotaChangeReselectsAccount(t *testing.T) {
	testParallelPreDispatchQuotaChange(t, true)
}

func TestParallelPreDispatchQuotaChangeWaitsWithoutIndependentGroup(t *testing.T) {
	testParallelPreDispatchQuotaChange(t, false)
}

type quotaRaceFixture struct {
	runtime     *bridgeRuntime
	base        *productionWireFixture
	transport   *quotaRaceTransport
	target      atomic.Pointer[string]
	independent bool
}

type quotaRaceRunResult struct {
	request flow.ExecutionRequest
	result  flow.DispatchResult
}

func testParallelPreDispatchQuotaChange(t *testing.T, independent bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	fixture, binding := newQuotaRaceFixture(t, ctx, independent)
	defer fixture.runtime.Close()
	batch := fixture.dispatch(t, ctx, binding)
	defer func() { batch.Cancel(); batch.Wait() }()
	outcomes := fixture.collect(t, batch)
	fixture.assert(t, outcomes)
}

func newQuotaRaceFixture(t *testing.T, ctx context.Context, independent bool) (*quotaRaceFixture, AgentBinding) {
	t.Helper()
	config := resolvedTestConfig(t, t.TempDir())
	config.ExecutionCapacity = 2
	rt, err := openRuntime(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	base := newProductionWireFixture(t)
	if independent {
		base.workspaces = map[string]string{"quota-race-a": "quota-race-workspace-a", "quota-race-b": "quota-race-workspace-b"}
	}
	transport := &quotaRaceTransport{base: base}
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: transport})
	a, ao := fixtureOperatorAccount(t, rt, "quota-race-a")
	b, bo := fixtureOperatorAccount(t, rt, "quota-race-b")
	binding := fixtureProductionBinding(t, rt, []studio.AccountSnapshot{a, b}, []studio.CodexObservations{ao, bo})
	if _, err := rt.agents.store.PublishRotation(ctx, studio.PolicyCaller{Principal: "operator", Administrator: true}, studio.RotationCommand{Command: "continuity", Provider: "openai", ExpectedRevision: 1, Mode: studio.RotationContinuity}); err != nil {
		t.Fatal(err)
	}
	rt.agents = newAgentRuntime(rt.root)
	fixture := &quotaRaceFixture{runtime: rt, base: base, transport: transport, independent: independent}
	fixture.installBarrier()
	publishProductionNodes(t, rt)
	return fixture, binding
}

func (f *quotaRaceFixture) installBarrier() {
	var validations atomic.Int32
	port := agentDispatchPort(f.runtime.root.flow)
	validated := port.Validate
	port.Validate = func(ctx context.Context, reservation studio.ReservationResult, claim studio.CallExecutionClaim) error {
		if validations.Add(1) == 2 {
			runID := claim.RunID
			f.target.Store(&runID)
			if err := awaitQuotaRaceFailure(ctx, f.runtime); err != nil {
				return err
			}
			if err := settleQuotaRace(ctx, f.runtime); err != nil {
				return err
			}
		}
		return validated(ctx, reservation, claim)
	}
	f.runtime.agents.codex = studio.NewCodexExecutor(f.runtime.agents.store, port)
}

func awaitQuotaRaceFailure(ctx context.Context, rt *bridgeRuntime) error {
	for {
		var recorded, quarantined int
		if err := rt.database.QueryRowContext(ctx, `SELECT count(*) FROM studio_http_responses WHERE kind='response' AND json_extract(evidence,'$.Status')=429`).Scan(&recorded); err != nil {
			return err
		}
		if err := rt.database.QueryRowContext(ctx, `SELECT count(*) FROM flow_call_states WHERE state='quarantined'`).Scan(&quarantined); err != nil {
			return err
		}
		if recorded == 1 && quarantined == 1 {
			return nil
		}
		select {
		case <-time.After(time.Millisecond):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (f *quotaRaceFixture) dispatch(t *testing.T, ctx context.Context, binding AgentBinding) *flow.DispatchBatch {
	t.Helper()
	bindings, resources := parallelWorkspaceBindings(t, binding)
	batch, err := f.runtime.agents.DispatchReady(ctx, flow.DispatchCommand{Claim: flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "quota-race", Resources: resources}, Concurrency: 2}, bindings)
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Runs) != 2 {
		t.Fatalf("runs=%d", len(batch.Runs))
	}
	return batch
}

func (f *quotaRaceFixture) collect(t *testing.T, batch *flow.DispatchBatch) map[string]flow.DispatchResult {
	t.Helper()
	results := make(chan quotaRaceRunResult, len(batch.Runs))
	for _, run := range batch.Runs {
		go func() {
			results <- quotaRaceRunResult{run.Request, <-run.Done}
		}()
	}
	outcomes := make(map[string]flow.DispatchResult, len(batch.Runs))
	for range batch.Runs {
		out := <-results
		result := out.result
		outcomes[out.request.RunID] = result
		if result.Err != nil && !errors.Is(result.Err, studio.ErrRunWaiting) {
			t.Fatalf("unexpected quota race result: %+v calls=%d sends=%v", result, f.transport.calls.Load(), f.base.sends)
		}
		if target := f.target.Load(); target != nil && out.request.RunID == *target {
			if f.independent && result.Err == nil && result.Receipt.Artifacts["out"].ProducerRun == out.request.RunID || !f.independent && errors.Is(result.Err, studio.ErrRunWaiting) {
				batch.Cancel()
			}
		}
	}
	return outcomes
}

func (f *quotaRaceFixture) assert(t *testing.T, outcomes map[string]flow.DispatchResult) {
	t.Helper()
	target := f.target.Load()
	if target == nil {
		t.Fatal("pre-dispatch quota race did not run")
	}
	result := outcomes[*target]
	if f.independent {
		if result.Err != nil || result.Receipt.RunID != *target || result.Receipt.Artifacts["out"].ProducerRun != *target {
			t.Fatalf("pre-dispatch run did not continue: %+v", result)
		}
	} else if !errors.Is(result.Err, studio.ErrRunWaiting) {
		t.Fatalf("same-group alternatives escaped quota wait: %+v", result)
	}
	calls := f.transport.calls.Load()
	if !f.validCallCount(calls) || f.base.sends[f.transport.account] != 0 {
		t.Fatalf("blocked account was resent: calls=%d sends=%v blocked=%q", calls, f.base.sends, f.transport.account)
	}
	var noDispatch, released int
	if err := f.runtime.database.QueryRow(`SELECT count(*) FROM studio_http_responses WHERE json_extract(evidence,'$.OAuth.NoDispatch')=1`).Scan(&noDispatch); err != nil {
		t.Fatal(err)
	}
	if err := f.runtime.database.QueryRow(`SELECT count(*) FROM flow_call_states WHERE state='released'`).Scan(&released); err != nil {
		t.Fatal(err)
	}
	wantReleased := 2
	if f.independent {
		wantReleased = 3
	}
	if noDispatch != 1 || released < wantReleased {
		t.Fatalf("no-dispatch settlement missing: responses=%d released=%d", noDispatch, released)
	}
}

func (f *quotaRaceFixture) validCallCount(calls int32) bool {
	if f.independent {
		// One 429 plus two target calls; the sibling can finish zero, one, or
		// two calls on the independent account before batch cancellation.
		return calls >= 3 && calls <= 5
	}
	return calls == 1
}

func settleQuotaRace(ctx context.Context, rt *bridgeRuntime) error {
	var raw []byte
	if err := rt.database.QueryRowContext(ctx, `SELECT evidence FROM studio_http_responses WHERE json_extract(evidence,'$.Status')=429`).Scan(&raw); err != nil {
		return err
	}
	var evidence studio.DispatchEvidence
	if err := json.Unmarshal(raw, &evidence); err != nil {
		return err
	}
	manifest, err := rt.agents.store.RunManifest(ctx, "project", studio.AgentRunID(evidence.Reservation.Binding.AgentRun))
	if err != nil {
		return err
	}
	zero := uint64(0)
	measure := studio.InvocationMeasure{Value: &zero, Unit: "tokens", Inclusion: "total", Source: "provider-receipt"}
	if err := rt.agents.codex.ConfirmCall(ctx, studio.CallConfirmation{RecordID: "quota-race-settled", Lane: manifest.Admission.Lane, Run: manifest.ID, Dispatch: evidence.Dispatch, RequestDigest: evidence.RequestDigest, EvidenceReference: "quota-race-provider-receipt", Source: "provider_receipt", ObservedAt: time.Now().UTC(), ReceiptDigest: sha256.Sum256([]byte("quota race settled")), Effect: "ended", Usage: studio.InvocationUsage{Input: measure, Output: measure}}); err != nil {
		return err
	}
	// The other run observes confirmed exhaustion, not merely an earlier 429.
	_, err = rt.agents.store.ObserveCodex(ctx, studio.AccountID(evidence.Reservation.Binding.Route.Account))
	return err
}
