package bridge

import (
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestStudioClaimRequestMapsSubmissionRecoveryEvidence(t *testing.T) {
	q, m := claimConversionFixture()
	m.Work.Output = "implementation_result"
	m.SubmissionRecovery = &flow.SubmissionRecoveryEvidence{SourceRun: "original", ResultDigest: [32]byte{1}, ContinuationReceipt: [32]byte{2}, NotStartedReceipt: [32]byte{3}}
	out, err := studioClaimRequest(q, m)
	if err != nil || out.SubmissionRecovery == nil {
		t.Fatal(out, err)
	}
	e := out.SubmissionRecovery
	if e.SourceRun != "original" || e.WorkUnit != string(q.WorkUnit) || e.WorkflowRun != q.WorkflowRun || e.OutputContract != m.Work.Output || e.ResultDigest != m.SubmissionRecovery.ResultDigest || e.NotStartedReceipt != m.SubmissionRecovery.NotStartedReceipt || e.ContinuationReceipt != m.SubmissionRecovery.ContinuationReceipt {
		t.Fatal("owner evidence changed during mapping", e)
	}
	m.SubmissionRecovery.SourceRun = "changed"
	if e.SourceRun != "original" {
		t.Fatal("admission aliases Flow evidence")
	}
}
