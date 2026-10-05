//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestSessionConflictUnrecoverableInvestigationTerminates(t *testing.T) {
	var peer bytes.Buffer
	f := newProductPipelineFixture(t, true, nil, func(c *LocalAPIConfig) { c.MaestroSession = &peer })
	installConflictModel(t, f, flow.ConflictAbandon)
	registerConflictTask(t, f, flow.ConflictAbandon)
	defer logAbandonFailure(t, f)
	startProductMaestroPeer(t, peer.Bytes(), prerequisiteTestLog{t})
	n := waitSessionConflict(t, f)
	waitReleasedConflict(t, f, n)
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), n.Project, n.Goal)
		if err != nil {
			t.Fatal(err)
		}
		if state.Tasks[n.Task] == flow.TaskFailed {
			items, err := f.server.runtime.root.flow.QueryInvestigations(t.Context(), n.Project)
			if err != nil || len(items) != 1 || items[0].Decision == nil || items[0].Decision.Action != "abandon" || items[0].Decision.Resumed {
				t.Fatal(items, err)
			}
			var count int
			if err = f.server.runtime.database.QueryRow(`SELECT count(*) FROM flow_integration_intents WHERE project='project'`).Scan(&count); err != nil || count != 0 {
				t.Fatal("unrecoverable conflict published", count, err)
			}
			if head := developmentGit(t, f.target.GitRepository, "rev-parse", f.target.BranchRef); head != n.Evidence.Head {
				t.Fatal("target moved", head)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	items, _ := f.server.runtime.root.flow.QueryInvestigations(t.Context(), n.Project)
	t.Fatal("unrecoverable common Investigation did not terminate", items)
}

func logAbandonFailure(t *testing.T, f *sessionFixture) {
	if !t.Failed() {
		return
	}
	state, _ := f.server.runtime.root.flow.QueryRuntime(t.Context(), f.bundle.Project, f.bundle.ID)
	for id, node := range state.Units {
		if node.LatestRun == "" {
			continue
		}
		detail, _ := f.server.runtime.root.flow.QueryRunDetail(t.Context(), f.bundle.Project, f.bundle.ID, node.LatestRun)
		t.Logf("unit %s state=%s detail=%+v", id, node.RunState, detail)
	}
	t.Logf("bridge=%+v", f.server.development.observe())
}
