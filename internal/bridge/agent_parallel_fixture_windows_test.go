//go:build theora_fixture && windows

package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/almightie0214/igor-theora/internal/crew"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Adapt only the terminal fixture contract; the real Studio dispatch, route
// reservation, context compilation, Tool loop and settlement remain in use.
type implementWireFixture struct{ *productionWireFixture }

func (f implementWireFixture) RoundTrip(r *http.Request) (*http.Response, error) {
	response, err := f.productionWireFixture.RoundTrip(r)
	if err != nil || r.URL.String() != studio.CodexProfile().Endpoint {
		return response, err
	}
	raw, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		return nil, err
	}
	body := strings.ReplaceAll(string(raw), `findings_and_verdict`, `implementation_result`)
	body = strings.ReplaceAll(body, `\"verdict\":\"pass\",\"findings\":[]`, `\"reference\":\"artifact:implementation\",\"dispositions\":[{\"finding\":\"f\",\"status\":\"applied\",\"evidence\":\"verified fixture correction\"}]`)
	response.Body = io.NopCloser(strings.NewReader(body))
	return response, nil
}

func TestParallelStudioDispatchCancellationIsolation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	config := resolvedTestConfig(t, t.TempDir())
	config.ExecutionCapacity = 2
	rt, err := openRuntime(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	f := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: implementWireFixture{f}})
	account, catalog := fixtureOperatorAccount(t, rt, "parallel")
	binding := fixtureProductionBinding(t, rt, []studio.AccountSnapshot{account}, []studio.CodexObservations{catalog})
	binding.Crew.Agent = crew.AgentID(crew.RoleImplementer)
	rt.agents = newAgentRuntime(rt.root, rt.agents.store)
	publishProductionNodes(t, rt)
	bindings, resources := parallelWorkspaceBindings(t, binding)
	f.block, f.entered = make(chan struct{}), make(chan struct{}, 8)
	batch, err := rt.agents.DispatchReady(ctx, flow.DispatchCommand{Claim: flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "parallel", Resources: resources}, Concurrency: 2}, bindings)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { batch.Cancel(); batch.Wait() }()
	if len(batch.Runs) != 2 {
		t.Fatalf("runs: %d", len(batch.Runs))
	}
	for range 2 {
		select {
		case <-f.entered:
		case <-ctx.Done():
			t.Fatal("Studio HTTP execution did not overlap")
		}
	}
	assertParallelManifests(t, rt, bindings)
	batch.Runs[0].Cancel()
	first := <-batch.Runs[0].Done
	if !errors.Is(first.Err, studio.ErrRunWaiting) {
		t.Fatalf("cancel settlement: %+v", first)
	}
	select {
	case <-batch.Runs[1].Done:
		t.Fatal("sibling cancelled")
	default:
	}
	close(f.block)
	second := <-batch.Runs[1].Done
	if second.Err != nil || second.Receipt.RunID != batch.Runs[1].Request.RunID {
		t.Fatalf("sibling settlement: %+v", second)
	}
	batch.Wait()
	if len(second.Receipt.Artifacts) != 1 {
		t.Fatalf("sibling did not succeed: %+v", second)
	}
	if second.Receipt.Artifacts["out"].ProducerRun != batch.Runs[1].Request.RunID {
		t.Fatal("mixed output receipt")
	}
}

func parallelWorkspaceBindings(t *testing.T, binding AgentBinding) (map[flow.NodeID]AgentBinding, map[flow.NodeID]flow.ExecutionResources) {
	t.Helper()
	bindings := map[flow.NodeID]AgentBinding{}
	resources := map[flow.NodeID]flow.ExecutionResources{}
	for _, id := range []flow.NodeID{"produce-0", "produce-1"} {
		b := binding
		b.Execution.Workspace, b.ContextView = t.TempDir(), "context-"+string(id)
		if err := os.WriteFile(filepath.Join(b.Execution.Workspace, "x"), []byte(id), 0600); err != nil {
			t.Fatal(err)
		}
		bindings[id] = b
		resources[id] = flow.ExecutionResources{WritePaths: []string{b.Execution.Workspace}}
	}
	return bindings, resources
}

func assertParallelManifests(t *testing.T, rt *bridgeRuntime, bindings map[flow.NodeID]AgentBinding) {
	t.Helper()
	rows, err := rt.database.Query("SELECT admission FROM studio_runs")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	lanes, runs := map[string]bool{}, map[string]bool{}
	for rows.Next() {
		var raw []byte
		var a studio.AdmissionSnapshot
		if err := rows.Scan(&raw); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			t.Fatal(err)
		}
		q := a.Origin.NodeRun
		b := bindings[flow.NodeID(q.Node)]
		if a.Execution.Workspace != b.Execution.Workspace || a.ContextView != b.ContextView {
			t.Fatal("mixed workspace/context")
		}
		key := string(a.Lane.ID)
		if lanes[key] || runs[q.RunID] {
			t.Fatal("mixed lane/run identity")
		}
		lanes[key], runs[q.RunID] = true, true
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 {
		t.Fatalf("manifest count %d", len(runs))
	}
}
