package bridge

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func assertClaimScope(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest) {
	t.Helper()
	for _, mutate := range []func(*flow.ExecutionRequest){
		func(r *flow.ExecutionRequest) { r.Project = "foreign" },
		func(r *flow.ExecutionRequest) { r.ClaimToken = "stale" },
		func(r *flow.ExecutionRequest) { r.TaskGraph.Revision++ },
		func(r *flow.ExecutionRequest) { r.Inputs = nil },
	} {
		bad := q
		mutate(&bad)
		if _, err := rt.root.flow.ReadClaimMaterial(context.Background(), bad); err == nil {
			t.Fatal("altered claim accepted")
		}
	}
}

func assertClaimHTTP(t *testing.T, rt *bridgeRuntime, m studio.RunManifest) {
	t.Helper()
	received := make(chan []byte, 1)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		received <- raw
		output := `{"kind":"terminal","output":{"contract":"findings_and_verdict","summary":"reviewed","verdict":"pass","findings":[]}}`
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "local", "object": "chat.completion", "model": "gpt-4.1-2025-04-14", "choices": []any{map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": output}}}, "usage": map[string]int{"prompt_tokens": 100, "completion_tokens": 10, "total_tokens": 110}})
	}))
	defer server.Close()
	transport := server.Client().Transport.(*http.Transport).Clone()
	transport.TLSClientConfig.ServerName = "example.com"
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	previous := http.DefaultTransport
	http.DefaultTransport = transport
	defer func() { http.DefaultTransport = previous; transport.CloseIdleConnections() }()
	executor := studio.NewAgentExecutor(rt.agents.store, studio.NewHTTPExecutor(rt.agents.store, agentDispatchPort(rt.root.flow)), selectionReservationPort(rt.root.flow))
	_, err := executor.Execute(context.Background(), studio.LoopCommand{Lane: m.Admission.Lane, Run: m.ID, MaxOutputTokens: 1024, Progress: studio.ProgressPolicy{Revision: "fixture", WindowSteps: 10}})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case raw := <-received:
		assertClaimEnvelope(t, raw)
	default:
		t.Fatal("no local HTTP request")
	}
}
