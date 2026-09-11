//go:build theora_fixture && windows

package bridge

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type quotaWaitTransport struct {
	base  http.RoundTripper
	calls atomic.Int32
}

func (t *quotaWaitTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.String() != studio.CodexProfile().Endpoint {
		return t.base.RoundTrip(r)
	}
	t.calls.Add(1)
	return &http.Response{StatusCode: 429, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"error":{"code":"insufficient_quota"}}`)), Request: r}, nil
}
func TestProductionQuotaWaitSurvivesRestartWithoutResend(t *testing.T) {
	ctx := context.Background()
	config := resolvedTestConfig(t, t.TempDir())
	rt, err := openRuntime(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { rt.Close() }()
	transport := &quotaWaitTransport{base: newProductionWireFixture(t)}
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: transport})
	a, o := fixtureOperatorAccount(t, rt, "quota-one")
	b := fixtureProductionBinding(t, rt, []studio.AccountSnapshot{a}, []studio.CodexObservations{o})
	rt.agents = newAgentRuntime(rt.root, rt.agents.store)
	publishProductionNodes(t, rt)
	cancelCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		_, err := rt.agents.DispatchNext(cancelCtx, flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "quota-claim"}, b)
		done <- err
	}()
	run := awaitQuotaWait(t, rt)
	cancel()
	if err := <-done; !errors.Is(err, studio.ErrRunWaiting) {
		t.Fatal(err)
	}
	if err := rt.Close(); err != nil {
		t.Fatal(err)
	}
	rt, err = openRuntime(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: transport})
	rt.agents = newAgentRuntime(rt.root, rt.agents.store)
	resumed, err := rt.root.flow.ClaimProject(ctx, flow.ProjectClaimCommand{Project: "project", CommandID: "quota-resume"})
	if err != nil || resumed.Request == nil || resumed.Request.RunID != run {
		t.Fatal(resumed, err)
	}
	second, cancelSecond := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancelSecond()
	_, err = withAgentClaimLease(second, *resumed.Request, time.Second, rt.root.flow.RenewLease, func(ctx context.Context, s *claimSettlement) (flow.SettleReceipt, error) {
		return rt.agents.executeClaim(ctx, *resumed.Request, b, s)
	})
	if !errors.Is(err, studio.ErrRunWaiting) || transport.calls.Load() != 1 {
		t.Fatal("unknown quota response resent", transport.calls.Load(), err)
	}
}
func awaitQuotaWait(t *testing.T, rt *bridgeRuntime) string {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		var run string
		err := rt.database.QueryRow(`SELECT f.run_id FROM flow_run_call_waits f JOIN studio_codex_waits s ON s.run_id=f.agent_run WHERE f.state='waiting' AND s.state='waiting'`).Scan(&run)
		if err == nil {
			return run
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("missing durable Flow wait")
	return ""
}
