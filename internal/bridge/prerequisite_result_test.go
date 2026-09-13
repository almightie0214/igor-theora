package bridge

import (
	"crypto/sha256"
	"encoding/json"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
	"testing"
)

func TestPrerequisiteReportOutsideImplementRemainsSettledPark(t *testing.T) {
	output := &studio.LoopOutput{Contract: "implementation_result", Summary: "partial work retained", Blocked: &studio.MissingPrerequisiteReport{Reason: "missing work", Resume: "continue original work"}}
	raw, _ := json.Marshal(output)
	r := studio.LoopResult{Output: output, OutputDigest: sha256.Sum256(raw)}
	for _, stage := range []flow.DevelopmentStage{"", flow.DevelopmentFix, flow.DevelopmentImplement} {
		t.Run(string(stage), func(t *testing.T) {
			binding := AgentBinding{Output: flow.Port{Name: "implementation"}, Outcome: "implemented"}
			if stage != "" {
				binding.Development = &DevelopmentBinding{Stage: stage}
			}
			c, err := agentSuccessResult(flow.SettleCommand{Class: "parked", EffectState: "settled"}, flow.ExecutionRequest{}, r, binding)
			if err != nil || c.Class != "parked" || c.EffectState != "settled" || len(c.Outputs) != 0 {
				t.Fatal(c, err)
			}
			if (c.Prerequisite != nil) != (stage == flow.DevelopmentImplement) {
				t.Fatal("unsupported source requested graph mutation", c)
			}
		})
	}
}
