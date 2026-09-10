package bridge

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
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

func TestDevelopmentReviewOutputKeepsExactBinding(t *testing.T) {
	binding := flow.ReviewBinding{Head: "head", Commit: "commit", Tree: "tree"}
	out := &studio.LoopOutput{Contract: "findings_and_verdict", Summary: "reviewed", Verdict: "pass", Findings: []string{}}
	v, err := developmentVerdict(out, binding)
	if err != nil || v.Binding != binding || v.Verdict != flow.DevelopmentReviewPassed {
		t.Fatal(v, err)
	}
	out.Findings = []string{`{"ID":"f","Severity":"P1","Path":"x.go","StartLine":1,"EndLine":1,"Summary":"bug","Detail":"fix"}`}
	if _, err = developmentVerdict(out, binding); err == nil {
		t.Fatal("pass with unresolved findings accepted")
	}
	out.Verdict = "fail"
	v, err = developmentVerdict(out, binding)
	if err != nil || v.Verdict != flow.DevelopmentChangesRequested || len(v.Findings) != 1 {
		t.Fatal(v, err)
	}
	for _, raw := range []string{"unstructured finding", `{"ID":"f","ID":"g","Severity":"P1","Path":"x.go","StartLine":1,"EndLine":1,"Summary":"bug","Detail":"fix"}`, `{"ID":"f","Severity":"P1","Path":"../x.go","StartLine":1,"EndLine":1,"Summary":"bug","Detail":"fix"}`} {
		out.Findings = []string{raw}
		if _, err = developmentVerdict(out, binding); err == nil {
			t.Fatal("invalid finding gained assignment authority")
		}
	}
}
