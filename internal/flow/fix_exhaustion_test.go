package flow

import "testing"

func TestFixCorrectionBeyondFormerLimitStillRejectsUnknownEffect(t *testing.T) {
	r := expansionFixture(t)
	for i := range r.Graph.Nodes {
		r.Graph.Nodes[i].Round = 16
	}
	r.Graph.Nodes[1].EffectState = "unknown"
	if _, err := planAcceptedDevelopmentCorrection(r); err == nil {
		t.Fatal("unknown descendant effect accepted")
	}
}
