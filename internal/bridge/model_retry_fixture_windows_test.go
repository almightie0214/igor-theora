//go:build theora_fixture && windows

package bridge

import (
	"context"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
	"net/http"
	"testing"
	"time"
)

type modelRetryTransport struct {
	base  http.RoundTripper
	calls int
}
type cancelledModelStream struct{}

func (cancelledModelStream) Read([]byte) (int, error) { return 0, context.Canceled }
func (cancelledModelStream) Close() error             { return nil }
func (t *modelRetryTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.String() == studio.CodexProfile().Endpoint {
		t.calls++
		if t.calls == 2 {
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: cancelledModelStream{}, Request: r}, nil
		}
	}
	return t.base.RoundTrip(r)
}

func TestProductionCheckpointModelRetryThroughFlow(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	f := newProductionWireFixture(t)
	f.privateReplay = true
	transport := &modelRetryTransport{base: f}
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: transport})
	a, o := fixtureOperatorAccount(t, rt, "model-retry")
	binding := fixtureProductionBinding(t, rt, []studio.AccountSnapshot{a}, []studio.CodexObservations{o})
	rt.agents = newAgentRuntime(rt.root)
	publishProductionNodes(t, rt)
	receipt, err := rt.agents.DispatchNext(ctx, flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "model-retry"}, binding)
	if err != nil || receipt.RunID == "" || transport.calls != 3 {
		t.Fatal("formal retry", receipt, transport.calls, err)
	}
	assertProductionModelRetryState(t, rt)
}

func assertProductionModelRetryState(t *testing.T, rt *bridgeRuntime) {
	t.Helper()
	var pending, dispositions, tools int
	var purpose, action string
	var lookup, lateResponse bool
	if err := rt.database.QueryRow(`SELECT count(*) FROM flow_call_holds`).Scan(&pending); err != nil {
		t.Fatal(err)
	}
	if err := rt.database.QueryRow(`SELECT count(*) FROM studio_http_responses WHERE kind='retry_disposition'`).Scan(&dispositions); err != nil {
		t.Fatal(err)
	}
	if err := rt.database.QueryRow(`SELECT count(*) FROM studio_tool_calls`).Scan(&tools); err != nil {
		t.Fatal(err)
	}
	if err := rt.database.QueryRow(`SELECT json_extract(evidence,'$.Purpose'),json_extract(evidence,'$.Action'),json_extract(evidence,'$.Capabilities.ResponseLookup'),json_extract(evidence,'$.Capabilities.LateResponse') FROM studio_http_responses WHERE kind='retry_disposition'`).Scan(&purpose, &action, &lookup, &lateResponse); err != nil {
		t.Fatal(err)
	}
	if pending != 0 || dispositions != 1 || tools != 1 || purpose != "worker" || action != "abandon_and_retry" || lookup || !lateResponse {
		t.Fatal("holds/disposition/capabilities/tool effects", pending, dispositions, tools, purpose, action, lookup, lateResponse)
	}
}
