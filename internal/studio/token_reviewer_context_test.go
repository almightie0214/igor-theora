package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

func TestTokenReviewerBindingsFitCatalog(t *testing.T) {
	packet := &ReviewerPacket{Specification: "Review the exact candidate", Head: "base", Commit: "candidate", Tree: "tree", Report: ReviewerGateReport{Outcome: "pass"}}
	before, _ := json.Marshal(packet)
	admission := AdmissionSnapshot{Review: packet, Origin: ExecutionOrigin{WorkExecution: &WorkExecutionRequest{Material: &TaskMaterial{GoalObjective: "goal", TaskObjective: "review task"}}}}
	evidence, err := tokenWorkContext(context.Background(), nil, admission, nil, &tokenWorkEvidence{})
	if err != nil {
		t.Fatal(err)
	}
	request := budgetplan.Request{Observation: budgetplan.Observation{Evidence: evidence}}
	raw, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	invocation, model := capacityFixture()
	window := int64(272000)
	model.Context.Window = &window
	invocation.Content = []InvocationContent{{ID: "assessment", Kind: "text", Role: "user", Text: string(raw)}}
	wire, err := EncodeCodexInvocation(invocation, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	observation, err := measureCodexCapacity(invocation, wire, model)
	if err != nil {
		t.Fatal("supervisor evidence exceeds observed catalog window", observation, err)
	}
	var decoded struct{ Review ReviewerPacket }
	if err := json.Unmarshal(evidence, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Review.Commit != packet.Commit || decoded.Review.Report.Outcome != packet.Report.Outcome {
		t.Fatal("supervisor lost review bindings")
	}
	after, _ := json.Marshal(packet)
	if !bytes.Equal(before, after) {
		t.Fatal("supervisor projection changed sealed reviewer evidence")
	}
	t.Logf("supervisor envelope %d bytes, estimate %d / usable %d", len(wire.Body), observation.EstimatedInputTokens, observation.ContextTokens-observation.ReserveTokens)
}
