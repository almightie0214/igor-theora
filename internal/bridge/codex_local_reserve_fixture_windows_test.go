//go:build theora_fixture && windows

package bridge

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestProductionNodeRunLocalReserveCorrection(t *testing.T) {
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	f := newProductionWireFixture(t)
	f.omitPercent = true
	f.nativeNames = true
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: f})
	one, oc := fixtureOperatorAccount(t, rt, "one", 1)
	two, tc := fixtureOperatorAccount(t, rt, "two", 1)
	if oc.Catalog.Models[0].Context.EffectiveInputPercent != nil || tc.Catalog.Models[0].Context.EffectiveInputPercent != nil {
		t.Fatal("missing provider metadata filled")
	}
	rt.agents = newAgentRuntime(rt.root, rt.agents.store)
	c := productionExample(t, one, two, oc, tc)
	if err = os.WriteFile(filepath.Join(c.Binding.Execution.Workspace, "x"), []byte("local reserve fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	parked, err := rt.runNodeRun(ctx, c)
	if err != nil || len(parked.Artifacts) != 0 || len(f.bodies) != 0 {
		t.Fatal("old percent policy did not park", parked, err)
	}
	c.Crew.Command, c.Crew.ExpectedRevision = "local-reserve-correction", 1
	c.Crew.Routes[0].ContextPolicy = studio.CodexLocalReserveContextPolicy
	c.Crew.Routes[0].LocalReserveTokens = 16000
	c.Resume = &flow.ResumeParkedCommand{Project: c.Claim.Project, CommandID: "correct-original-park", ExpectedRun: parked.RunID}
	c.Claim.CommandID = "corrected-claim"
	r, err := rt.runNodeRun(ctx, c)
	if err != nil || r.Artifacts["result"].ProducerRun == "" || len(f.bodies) != 2 {
		t.Fatal("explicit correction failed", r, err)
	}
	assertLocalReserveEvidence(t, rt, r.RunID, parked.RunID)
	if _, err = rt.runNodeRun(ctx, c); err == nil || len(f.bodies) != 2 {
		t.Fatal("replay dispatched")
	}
}

func assertLocalReserveEvidence(t *testing.T, rt *bridgeRuntime, run, parked string) {
	t.Helper()
	var raw []byte
	if err := rt.database.QueryRow(`SELECT result FROM flow_runs WHERE id=?`, run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var settled flow.SettleCommand
	if err := json.Unmarshal(raw, &settled); err != nil {
		t.Fatal(err)
	}
	if settled.Class != "success" || settled.EffectState != "settled" {
		t.Fatal("settlement", settled.Class)
	}
	var count int
	if err := rt.database.QueryRow(`SELECT count(*) FROM studio_http_responses WHERE json_extract(evidence,'$.OAuth.Request.local_reserve_tokens')=16000 AND json_extract(evidence,'$.Context.ReserveSource')='local_crew_policy'`).Scan(&count); err != nil || count != 2 {
		t.Fatal("durable policy provenance", count, err)
	}
	if err := rt.database.QueryRow(`SELECT result FROM flow_runs WHERE id=?`, parked).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &settled); err != nil || settled.Class != "parked" {
		t.Fatal("original park overwritten", err)
	}
}
