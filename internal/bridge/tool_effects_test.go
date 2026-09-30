package bridge

import (
	"context"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestToolQuarantinePort(t *testing.T) {
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	root := rt.root.flow
	harnessPublish(t, root)
	q := harnessClaim(t, root, "claim")
	port := toolQuarantinePort(root)
	c := studio.ToolQuarantine{Project: string(q.Project), RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, CommandID: "tool-unknown", ResultID: "tool-unknown", AgentRun: "agent-run", Class: "effect_unknown", EffectState: "unknown", ReplayClass: "unknown"}
	stale := c
	stale.ClaimToken = "wrong-token"
	if err = port(ctx, stale); !errors.Is(err, flow.ErrStaleRun) {
		t.Fatalf("stale claim accepted: %v", err)
	}
	for i := 0; i < 2; i++ {
		if err = port(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	observed, err := root.QueryRuntime(ctx, q.Project, q.Goal)
	if err != nil {
		t.Fatal(err)
	}
	evidence := observed.Units[q.WorkUnit]
	if evidence.RunState != "suspended" || evidence.SlotState != "quarantined" {
		t.Fatalf("not quarantined: %+v", evidence)
	}
}
