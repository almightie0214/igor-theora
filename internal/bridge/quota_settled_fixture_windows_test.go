//go:build theora_fixture && windows

package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type settledQuotaTransport struct {
	base  http.RoundTripper
	calls atomic.Int32
}

func (t *settledQuotaTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.String() != studio.CodexProfile().Endpoint {
		return t.base.RoundTrip(r)
	}
	if t.calls.Add(1) == 2 {
		return &http.Response{StatusCode: 429, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"error":{"code":"insufficient_quota"}}`)), Request: r}, nil
	}
	return t.base.RoundTrip(r)
}
func TestProductionSettledQuotaContinuesCanonicalHistory(t *testing.T) {
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	f := newProductionWireFixture(t)
	f.privateReplay = true
	f.workspaces = map[string]string{"one": "independent-one", "two": "independent-two"}
	transport := &settledQuotaTransport{base: f}
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: transport})
	a, o := fixtureOperatorAccount(t, rt, "one")
	b, p := fixtureOperatorAccount(t, rt, "two")
	binding := fixtureProductionBinding(t, rt, []studio.AccountSnapshot{a, b}, []studio.CodexObservations{o, p})
	if _, err := rt.agents.store.PublishRotation(ctx, studio.PolicyCaller{Principal: "operator", Administrator: true}, studio.RotationCommand{Command: "continuity", Provider: "openai", ExpectedRevision: 1, Mode: studio.RotationContinuity}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binding.Execution.Workspace, "x"), []byte("preserved-tool-after-quota"), 0600); err != nil {
		t.Fatal(err)
	}
	rt.agents = newAgentRuntime(rt.root, rt.agents.store)
	publishProductionNodes(t, rt)
	bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := rt.agents.DispatchNext(bounded, flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "settled-quota"}, binding)
		done <- err
	}()
	run := awaitQuotaWait(t, rt)
	original := settleProviderQuotaFixture(t, rt)
	if err := <-done; err != nil {
		t.Fatal("settled continuation", err)
	}
	assertSettledQuotaHistory(t, rt, run, original, transport, f)
}
func settleProviderQuotaFixture(t *testing.T, rt *bridgeRuntime) []byte {
	t.Helper()
	var raw []byte
	if err := rt.database.QueryRow(`SELECT evidence FROM studio_http_responses WHERE json_extract(evidence,'$.Status')=429`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var e studio.DispatchEvidence
	if err := json.Unmarshal(raw, &e); err != nil {
		t.Fatal(err)
	}
	m, err := rt.agents.store.RunManifest(context.Background(), "project", studio.AgentRunID(e.Reservation.Binding.AgentRun))
	if err != nil {
		t.Fatal(err)
	}
	zero := uint64(0)
	usage := studio.InvocationUsage{Input: studio.InvocationMeasure{Value: &zero, Unit: "tokens", Inclusion: "total", Source: "provider-receipt"}, Output: studio.InvocationMeasure{Value: &zero, Unit: "tokens", Inclusion: "total", Source: "provider-receipt"}}
	observation := studio.CallConfirmation{RecordID: "verified", Lane: m.Admission.Lane, Run: m.ID, Dispatch: e.Dispatch, RequestDigest: e.RequestDigest, EvidenceReference: "verified-provider-receipt", Source: "provider_receipt", ObservedAt: time.Now().UTC(), ReceiptDigest: sha256.Sum256([]byte("verified termination and measured zero usage fixture")), Effect: "ended", Usage: usage}
	invalid := observation
	invalid.Source = "unverified_client"
	if err := rt.agents.codex.ConfirmCall(context.Background(), invalid); !errors.Is(err, studio.ErrConflict) {
		t.Fatal("unverified usage admitted", err)
	}
	if err := rt.agents.codex.ConfirmCall(context.Background(), observation); err != nil {
		t.Fatal(err)
	}
	return raw
}
func assertSettledQuotaHistory(t *testing.T, rt *bridgeRuntime, run string, original []byte, transport *settledQuotaTransport, f *productionWireFixture) {
	t.Helper()
	if transport.calls.Load() != 3 {
		t.Fatal("attempt identity lost", transport.calls.Load())
	}
	var current []byte
	if err := rt.database.QueryRow(`SELECT evidence FROM studio_http_responses WHERE json_extract(evidence,'$.Status')=429`).Scan(&current); err != nil || string(current) != string(original) {
		t.Fatal("failure evidence rewritten", err)
	}
	f.mu.Lock()
	wire := string(f.bodies[len(f.bodies)-1])
	f.mu.Unlock()
	if strings.Count(wire, "preserved-tool-after-quota") != 1 || strings.Contains(wire, "fixture-private-cipher") {
		t.Fatal("history lost or cross-account private replay")
	}
	var count int
	if err := rt.database.QueryRow(`SELECT count(*) FROM flow_runs WHERE id=? AND state='succeeded'`, run).Scan(&count); err != nil || count != 1 {
		t.Fatal("same Run did not succeed", count, err)
	}
	assertSettledQuotaMeters(t, rt)

}

func assertSettledQuotaMeters(t *testing.T, rt *bridgeRuntime) {
	t.Helper()
	var count int
	if err := rt.database.QueryRow(`SELECT count(*) FROM studio_http_responses WHERE kind='confirmation'`).Scan(&count); err != nil || count != 1 {
		t.Fatal("missing independent settlement", count, err)
	}
	var raw []byte
	if err := rt.database.QueryRow(`SELECT result FROM studio_loops WHERE result IS NOT NULL`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var result studio.LoopResult
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	total := result.Budget.InvocationMeterTotal("input")
	if len(result.Budget.InvocationMeters) != 3 || len(result.Budget.InvocationSettlements) != 1 || total.Value == nil || *total.Value != 6 {
		t.Fatal("meter history or settled total lost")
	}

}
