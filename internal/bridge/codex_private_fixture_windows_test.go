//go:build theora_fixture && windows

package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/studio"
)

func productionPrivateStream(input string, compact bool) string {
	item := map[string]any{"type": "reasoning", "id": "private-item", "summary": []any{}, "encrypted_content": "fixture-private-cipher"}
	var out strings.Builder
	for _, line := range strings.Split(input, "\n\n") {
		if line == "" {
			continue
		}
		var event map[string]any
		if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &event) != nil {
			panic("invalid fixture")
		}
		if index, ok := event["output_index"].(float64); ok {
			event["output_index"] = index + 1
		}
		if event["type"] == "response.completed" {
			r := event["response"].(map[string]any)
			r["output"] = append([]any{item}, r["output"].([]any)...)
			if compact {
				delete(r, "status")
				delete(r, "output")
			}
		}
		raw, _ := json.Marshal(event)
		fmt.Fprintf(&out, "data: %s\n\n", raw)
		if event["type"] == "response.created" {
			for _, e := range []any{map[string]any{"type": "response.output_item.added", "output_index": 0, "item": map[string]any{"id": "private-item", "type": "reasoning"}}, map[string]any{"type": "response.output_item.done", "output_index": 0, "item": item}} {
				raw, _ := json.Marshal(e)
				fmt.Fprintf(&out, "data: %s\n\n", raw)
			}
		}
	}
	return out.String()
}

func TestProductionNodeRunCompactPrivateTerminal(t *testing.T) {
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	f := newProductionWireFixture(t)
	f.privateReplay, f.compactTerminal = true, true
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: f})
	one, oc := fixtureOperatorAccount(t, rt, "one", 1)
	two, tc := fixtureOperatorAccount(t, rt, "two", 1)
	rt.agents = newAgentRuntime(rt.root, rt.agents.store)
	c := productionExample(t, rt, one, two, oc, tc)

	if err = os.WriteFile(filepath.Join(c.Binding.Execution.Workspace, "x"), []byte("private-policy-read-marker"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := rt.runNodeRun(ctx, c)
	if err != nil || r.Artifacts["result"].ProducerRun == "" || len(f.bodies) != 2 {
		t.Fatal("compact terminal Flow result", r, err)
	}
	assertPrivateFlowEvidence(t, rt, r.RunID, f.bodies[1])
}

func TestProductionNodeRunPrivatePolicySettlement(t *testing.T) {
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	f := newProductionWireFixture(t)
	f.privateReplay = true
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: f})
	one, oc := fixtureOperatorAccount(t, rt, "one", 1)
	two, tc := fixtureOperatorAccount(t, rt, "two", 1)
	rt.agents = newAgentRuntime(rt.root, rt.agents.store)
	c := productionExample(t, rt, one, two, oc, tc)

	if err = os.WriteFile(filepath.Join(c.Binding.Execution.Workspace, "x"), []byte("private-policy-read-marker"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := rt.runNodeRun(ctx, c)
	if err != nil || r.Artifacts["result"].ProducerRun == "" || len(f.bodies) != 2 {
		t.Fatal("private Flow result", r, err)
	}
	assertPrivateFlowEvidence(t, rt, r.RunID, f.bodies[1])
}

func assertPrivateFlowEvidence(t *testing.T, rt *bridgeRuntime, run string, wire []byte) {
	t.Helper()
	var body struct{ Input []struct{ Type string } }
	if err := json.Unmarshal(wire, &body); err != nil {
		t.Fatal(err)
	}
	positions := map[string]int{}
	for i, item := range body.Input {
		positions[item.Type] = i
	}
	if positions["function_call"] >= positions["function_call_output"] || !strings.Contains(string(wire), "private-policy-read-marker") {
		t.Fatal("private/Tool order or actual read lost")
	}
	if _, present := positions["reasoning"]; present {
		t.Fatal("previous principal private continuation crossed accounts")
	}
	var principals int
	if err := rt.database.QueryRow(`SELECT count(DISTINCT json_extract(evidence,'$.OAuth.Grant.PrincipalRef')) FROM studio_http_responses`).Scan(&principals); err != nil || principals != 2 {
		t.Fatal("principal rotation missing", principals, err)
	}
	var released, held, partial int
	if err := rt.database.QueryRow(`SELECT count(*) FROM flow_call_reservations r JOIN flow_call_states s ON s.reservation_id=r.id WHERE r.run_id=? AND s.state='released'`, run).Scan(&released); err != nil {
		t.Fatal(err)
	}
	if err := rt.database.QueryRow(`SELECT count(*) FROM flow_call_holds h JOIN flow_call_reservations r ON r.id=h.reservation_id WHERE r.run_id=?`, run).Scan(&held); err != nil {
		t.Fatal(err)
	}
	if err := rt.database.QueryRow(`SELECT count(*) FROM studio_http_responses WHERE json_extract(evidence,'$.Context.PrivateContext')='unknown'`).Scan(&partial); err != nil {
		t.Fatal(err)
	}
	if released != 2 || held != 0 || partial != 0 {
		t.Fatal("durable private meter/settlement", released, held, partial)
	}
}
