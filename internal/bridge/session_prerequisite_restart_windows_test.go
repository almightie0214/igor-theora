//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"context"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
	"testing"
	"time"
)

func TestPrerequisiteOwnerHandoffRestart(t *testing.T) {
	for _, phase := range []string{"before-block-record", "rejected-design"} {
		t.Run(phase, func(t *testing.T) { testPrerequisiteOwnerRestart(t, phase) })
	}
}

func testPrerequisiteOwnerRestart(t *testing.T, phase string) {
	t.Helper()
	var peer bytes.Buffer
	f := newProductPipelineFixture(t, false, nil, func(c *LocalAPIConfig) { c.MaestroSession = &peer })
	installConflictModel(t, f, flow.ConflictOriginalImplementer)
	bind := installPrerequisiteModel(t, f, phase == "rejected-design")
	trigger := `CREATE TRIGGER hold_restart BEFORE INSERT ON flow_prerequisites BEGIN SELECT RAISE(ABORT,'before block record'); END`
	if phase == "rejected-design" {
		trigger = `CREATE TRIGGER hold_restart BEFORE UPDATE OF state ON flow_nodes WHEN OLD.state='parked' AND NEW.state='pending' AND OLD.id LIKE '%/prerequisite-analysis' BEGIN SELECT RAISE(ABORT,'before redesign resume'); END`
	}
	if _, err := f.server.runtime.database.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	startProductMaestroPeer(t, peer.Bytes(), prerequisiteTestLog{t})
	registerConflictTask(t, f, flow.ConflictOriginalImplementer)
	original := waitPrerequisiteRestartBoundary(t, f, phase)
	retained := retainedPrerequisiteResult(t, f, original.ID)
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	var nextPeer bytes.Buffer
	api := f.session.API
	api.MaestroSession = &nextPeer
	var err error
	f.server, f.token, err = StartLocalAPI(context.Background(), f.config, api)
	if err != nil {
		t.Fatal(err)
	}
	bind()
	if _, err = f.server.runtime.database.Exec(`DROP TRIGGER hold_restart`); err != nil {
		t.Fatal(err)
	}
	startProductMaestroPeer(t, nextPeer.Bytes(), prerequisiteTestLog{t})
	waitPrerequisitePublication(t, f)
	if !bytes.Equal(retained, retainedPrerequisiteResult(t, f, original.ID)) {
		t.Fatal("original Studio result/effects/accounting changed on replay")
	}
	items, err := f.server.runtime.root.flow.QueryPrerequisites(context.Background(), "project")
	if err != nil || len(items) != 1 || items[0].Source.Run != original.Admission.Origin.NodeRun.RunID {
		t.Fatal("source B replaced", items, err)
	}
	if phase == "rejected-design" {
		var attempts int
		if err = f.server.runtime.database.QueryRow(`SELECT count(*) FROM flow_runs WHERE node_id=?`, items[0].Analysis.Node).Scan(&attempts); err != nil || attempts != 2 {
			t.Fatal("design was not retried once", attempts, err)
		}
	}
	t.Log("normal server restart recovered retained Studio result/Flow state; no manual resume, repeated B effects, new approval, or replacement B workspace")
}

func waitPrerequisiteRestartBoundary(t *testing.T, f *sessionFixture, phase string) studio.RunManifest {
	t.Helper()
	ctx := context.Background()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		state, err := f.server.runtime.root.flow.QueryRuntime(ctx, "project", f.bundle.ID)
		if err != nil {
			t.Fatal(err)
		}
		run := state.Nodes[flow.NodeID(string(f.bundle.Tasks[0].ID)+"-implement")].LatestRun
		if run == "" {
			time.Sleep(20 * time.Millisecond)
			continue
		}
		proof, err := f.server.runtime.agents.store.InspectRepairSource(ctx, "project", run, studio.BudgetSnapshot{})
		if err != nil || !proof.EffectsSettled {
			time.Sleep(20 * time.Millisecond)
			continue
		}
		items, err := f.server.runtime.root.flow.QueryPrerequisites(ctx, "project")
		if err != nil {
			t.Fatal(err)
		}
		ready := phase == "before-block-record" && len(items) == 0
		if phase == "rejected-design" {
			ready = len(items) == 1 && items[0].RedesignRun != ""
		}
		if ready {
			if proof.Budget.Steps == 0 {
				t.Fatal("B did not perform work")
			}
			return proof.Manifest
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("restart boundary not observed")
	return studio.RunManifest{}
}

func retainedPrerequisiteResult(t *testing.T, f *sessionFixture, id studio.AgentRunID) []byte {
	t.Helper()
	var raw []byte
	if err := f.server.runtime.database.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, id).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	return raw
}
