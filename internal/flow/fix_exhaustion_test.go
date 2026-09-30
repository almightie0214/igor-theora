package flow

import "testing"

func TestFixCorrectionBeyondFormerLimitStillRejectsUnknownEffect(t *testing.T) {
	r := expansionFixture(t)
	for i := range r.Workflow.Units {
		r.Workflow.Units[i].Round = 16
	}
	r.Workflow.Units[1].EffectState = "unknown"
	if _, err := planAcceptedDevelopmentCorrection(r); err == nil {
		t.Fatal("unknown descendant effect accepted")
	}
}
