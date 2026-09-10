package flow

import "encoding/json"

const GateRepairRequired = "structural_gate_violation_requires_operator_repair"

// A drained deterministic policy failure is neither an unknown effect nor a
// fabricated Review verdict. This checkpoint retains the actual Gate reference
// while an explicitly authorized repair/reentry decision remains with operators.
type GateRepairCheckpoint struct {
	Reason string
	Gate   ReviewGateEvidence
}

func parkedGateReport(stage DevelopmentStage, c SettleCommand) *ReviewGateEvidence {
	if stage != DevelopmentGate || c.Class != "parked" || c.EffectState != "settled" {
		return nil
	}
	var p GateRepairCheckpoint
	if json.Unmarshal(c.Checkpoint, &p) != nil || p.Reason != GateRepairRequired || p.Gate.Outcome != "hard_violation" || !validReviewBinding(p.Gate.Binding) {
		return nil
	}
	return &p.Gate
}
