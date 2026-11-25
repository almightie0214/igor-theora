package engine

import (
	"strings"
	"testing"
)

func summaryOutputID(t *testing.T, text string) string {
	_, rest, ok := strings.Cut(text, `read_output "`)
	id, _, ended := strings.Cut(rest, `"`)
	if !ok || !ended {
		t.Fatalf("missing gate output id in summary")
	}
	return id
}

func TestGateFeedback(t *testing.T) {
	isolateGoDefaults(t)
	checkInputs(t, []contractInput{
		{"ReadOutputGateResult", caseReadOutputGateResult},
		{"GateSkipPlan", caseGateSkipPlan},
		{"GateSelectRounds", caseGateSelectRounds},
		{"GateJUnitRun", caseGateJUnitRun},
		{"RepositoryGateRounds", caseRepositoryGateRounds},
		{"RepositoryGateBoundaries", caseRepositoryGateBoundaries},
		{"AffectedAndProgress", caseAffectedAndProgress},
	})
}
