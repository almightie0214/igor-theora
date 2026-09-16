package bridge

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestDevelopmentBindingCannotMasqueradeAsGenericAgent(t *testing.T) {
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	bundle := harnessBundle()
	if _, err = rt.root.flow.Publish(ctx, flow.PublishCommand{Project: bundle.Project, CommandID: "publish", Bundle: bundle}); err != nil {
		t.Fatal(err)
	}
	approveFlowFixture(t, rt.root.flow, bundle.Project)
	q := harnessClaim(t, rt.root.flow, "claim")
	binding := AgentBinding{ExecutorKey: q.ExecutorKey, Development: &DevelopmentBinding{Stage: flow.DevelopmentImplement}}
	_, err = rt.agents.developmentMaterial(ctx, q, binding)
	if err == nil {
		t.Fatal("generic node accepted development authority")
	}
}
