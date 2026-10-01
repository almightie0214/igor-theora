package flow

import "testing"

func TestSubmissionNoStartScopedStartKeepsRetainedSessionSource(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	approveClaimFixture(t, r, b.Project)
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "submission-source"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	q := *claim.Request
	stop := SettleCommand{Project: q.Project, CommandID: "submission-not-started", ResultID: "submission-not-started", RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, Class: "parked", EffectState: "settled", ReplayClass: ReplaySideEffectFree, Checkpoint: []byte(`{}`), Reason: "submission_not_started", RemainingWork: "correct submission scope before Git effects"}
	if _, err := r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	target := ExecutionTarget{Project: q.Project, Goal: q.Goal, Task: q.Task}
	preview := mustStartPreview(t, r, caller, target, StartExact)
	start := startCommand(preview, "continue-submission")
	start.SessionRecovery = map[string]SessionRecoveryEvidence{q.RunID: sessionRecoveryForTest(t, r, q.RunID)}
	if _, err := r.StartExecution(t.Context(), caller, start); err != nil {
		t.Fatal(err)
	}
	next, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "continued-submission"})
	if err != nil || next.Request == nil {
		t.Fatal(next, err)
	}
	p := *next.Request
	if p.Task != q.Task || p.WorkUnit != q.WorkUnit || p.WorkflowRun != q.WorkflowRun || p.ContinuationRun != q.RunID || p.FreshRecovery != nil || string(p.Checkpoint) != string(stop.Checkpoint) {
		t.Fatal("scope correction lost retained execution/session source", p)
	}
}
