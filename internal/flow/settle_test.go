package flow

import (
	"context"
	"crypto/sha256"
	"errors"
	"reflect"
	"testing"
	"time"
)

func settlementFixture(t *testing.T) (Root, ExecutionRequest) {
	t.Helper()
	ctx := context.Background()
	r, err := Open(ctx, fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	b := validBundle()
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(ctx, RuntimePolicy{LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	c, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "claim"})
	if err != nil {
		t.Fatal(err)
	}
	return r, *c.Request
}
func successResult(q ExecutionRequest) SettleCommand {
	p := []byte("accepted")
	return SettleCommand{Project: q.Project, CommandID: "settle", RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, ResultID: "result", Class: "success", Outcome: "left", EffectState: "settled", ReplayClass: ReplayUnknown, Outputs: []ArtifactOutput{{Port: "out", Type: "text", Payload: p, Digest: sha256.Sum256(p)}}}
}
func TestSettlementAdvancesInput(t *testing.T) {
	r, q := settlementFixture(t)
	c := successResult(q)
	receipt, err := r.Settle(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if receipt.RunID != q.RunID {
		t.Fatal(receipt)
	}
	next, err := r.Claim(context.Background(), ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "next"})
	if err != nil {
		t.Fatal(err)
	}
	if next.Request == nil || next.Request.WorkUnit != "n-b" || next.Request.Inputs["in"].ProducerRun != q.RunID {
		t.Fatal(next)
	}
}

func TestSettlementObservationPrecedesBusinessAcceptance(t *testing.T) {
	r, q := settlementFixture(t)
	c := successResult(q)
	c.Outputs[0].Digest = [32]byte{}

	observed, err := r.ObserveExecution(t.Context(), c)
	if err != nil || observed.RunID != q.RunID || observed.ResultID != c.ResultID {
		t.Fatal("terminal result was not observed", observed, err)
	}
	if _, err = r.AcceptExecution(t.Context(), c); !errors.Is(err, ErrInvalidResult) {
		t.Fatal("invalid business output was accepted", err)
	}
	var runState, dependentState string
	if err = r.store.db.QueryRow(`SELECT state FROM flow_execution_records WHERE project=? AND id=?`, q.Project, q.RunID).Scan(&runState); err != nil {
		t.Fatal(err)
	}
	if err = r.store.db.QueryRow(`SELECT state FROM flow_work_progress WHERE project=? AND id='n-b'`, q.Project).Scan(&dependentState); err != nil {
		t.Fatal(err)
	}
	if runState != "observed" || dependentState != string(WorkPending) {
		t.Fatal("observation advanced business state", runState, dependentState)
	}

	replayed, err := r.ObserveExecution(t.Context(), c)
	if err != nil || !reflect.DeepEqual(observed, replayed) {
		t.Fatal("identical observation did not replay", replayed, err)
	}
	changed := c
	changed.ResultID = "changed-result"
	if _, err = r.ObserveExecution(t.Context(), changed); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal("changed observation identity did not conflict", err)
	}
}

func TestSettlementObservationWaitsForExactCallEvidence(t *testing.T) {
	r, q := settlementFixture(t)
	c := successResult(q)
	c.AgentRun, c.AssignedAgent, c.CrewRevision = "agent-run", "agent", 1
	c.ManifestDigest, c.CrewDigest = sha256.Sum256([]byte("manifest")), sha256.Sum256([]byte("crew"))
	call := ExecutionCallObservation{AgentRun: c.AgentRun, Invocation: "invocation", Dispatch: "dispatch", Provider: "provider", Group: "group", Account: "account", Model: "model", Purpose: "worker", State: "effect_unknown", Reference: "studio/intent", EvidenceDigest: sha256.Sum256([]byte("unknown"))}
	c.Calls = []ExecutionCallObservation{call}
	if _, err := r.ObserveExecution(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	withoutEvidence := c
	withoutEvidence.Calls = nil
	if _, err := r.AcceptExecution(t.Context(), withoutEvidence); !errors.Is(err, ErrInvalidResult) {
		t.Fatal("acceptance ignored unresolved call", err)
	}
	var nodeState string
	if err := r.store.db.QueryRow(`SELECT state FROM flow_work_progress WHERE project=? AND id=?`, q.Project, q.WorkUnit).Scan(&nodeState); err != nil || nodeState != string(WorkRunning) {
		t.Fatal("failed acceptance advanced node", nodeState, err)
	}
	c.Calls[0].State = "not_dispatched"
	c.Calls[0].Reference = "studio/call/not-sent"
	c.Calls[0].EvidenceDigest = sha256.Sum256([]byte("not-sent"))
	if _, err := r.AcceptExecution(t.Context(), c); err != nil {
		t.Fatal("exact no-send evidence did not unblock acceptance", err)
	}
}

func TestSettlementUnknownObservationKeepsExactCallQuarantined(t *testing.T) {
	r, q := settlementFixture(t)
	c := successResult(q)
	c.AgentRun, c.AssignedAgent, c.CrewRevision = "agent-run", "agent", 1
	c.ManifestDigest, c.CrewDigest = sha256.Sum256([]byte("manifest")), sha256.Sum256([]byte("crew"))
	c.Calls = []ExecutionCallObservation{{AgentRun: c.AgentRun, Invocation: "invocation", Dispatch: "dispatch", Provider: "provider", Account: "account", Model: "model", Purpose: "worker", State: "effect_unknown", Reference: "studio/intent", EvidenceDigest: sha256.Sum256([]byte("unknown"))}}
	c.Class, c.Outcome, c.EffectState, c.Outputs = "effect_unknown", "", "unknown", nil
	c.RemainingWork = "reconcile exact Studio operation"
	if _, err := r.ObserveExecution(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	var slot string
	if err := r.store.db.QueryRow(`SELECT state FROM flow_claims WHERE project=? AND run_id=?`, q.Project, q.RunID).Scan(&slot); err != nil || slot != "quarantined" {
		t.Fatal("unknown execution was not quarantined", slot, err)
	}
	if _, err := r.AcceptExecution(t.Context(), c); err != nil {
		t.Fatal(err)
	}
}

func TestSettlementObservationAndAcceptanceFaultsRemainRetryable(t *testing.T) {
	r, q := settlementFixture(t)
	c := successResult(q)
	if _, err := r.store.db.Exec(`CREATE TRIGGER fail_observation BEFORE INSERT ON flow_execution_observations BEGIN SELECT RAISE(ABORT,'observation fault'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ObserveExecution(t.Context(), c); err == nil {
		t.Fatal("observation fault succeeded")
	}
	var runState, slotState string
	if err := r.store.db.QueryRow(`SELECT r.state,s.state FROM flow_execution_records r JOIN flow_claims s ON s.project=r.project AND s.run_id=r.id WHERE r.project=? AND r.id=?`, q.Project, q.RunID).Scan(&runState, &slotState); err != nil || runState != "running" || slotState != "active" {
		t.Fatal("failed observation changed occupancy", runState, slotState, err)
	}
	if _, err := r.store.db.Exec(`DROP TRIGGER fail_observation`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ObserveExecution(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.db.Exec(`CREATE TRIGGER fail_acceptance BEFORE INSERT ON flow_receipts WHEN NEW.command_id='settle' BEGIN SELECT RAISE(ABORT,'acceptance fault'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.AcceptExecution(t.Context(), c); err == nil {
		t.Fatal("acceptance fault succeeded")
	}
	var artifacts int
	if err := r.store.db.QueryRow(`SELECT state,(SELECT count(*) FROM flow_artifacts WHERE project=? AND producer_run_id=?) FROM flow_execution_records WHERE project=? AND id=?`, q.Project, q.RunID, q.Project, q.RunID).Scan(&runState, &artifacts); err != nil || runState != "observed" || artifacts != 0 {
		t.Fatal("failed acceptance changed business state", runState, artifacts, err)
	}
	if _, err := r.store.db.Exec(`DROP TRIGGER fail_acceptance`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.AcceptExecution(t.Context(), c); err != nil {
		t.Fatal("acceptance retry failed", err)
	}
}

func TestSettlementObservationSurvivesRestartBeforeAcceptance(t *testing.T) {
	r, q := settlementFixture(t)
	c := successResult(q)
	observed, err := r.ObserveExecution(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	var seq int
	var name, path string
	if err = r.store.db.QueryRow(`PRAGMA database_list`).Scan(&seq, &name, &path); err != nil {
		t.Fatal(err)
	}
	if err = r.store.db.Close(); err != nil {
		t.Fatal(err)
	}
	r, err = Open(t.Context(), fileDatabase(t, path))
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(t.Context(), RuntimePolicy{LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	replayed, err := r.ObserveExecution(t.Context(), c)
	if err != nil || !reflect.DeepEqual(replayed, observed) {
		t.Fatal("restart did not replay observation", replayed, err)
	}
	if _, err = r.AcceptExecution(t.Context(), c); err != nil {
		t.Fatal("restart did not accept stored observation", err)
	}
}

func TestSettlementObservationRejectsChangedStudioIdentity(t *testing.T) {
	r, q := settlementFixture(t)
	c := successResult(q)
	c.AgentRun, c.AssignedAgent, c.CrewRevision = "agent-run", "agent", 7
	c.ManifestDigest, c.CrewDigest = sha256.Sum256([]byte("manifest")), sha256.Sum256([]byte("crew"))
	if _, err := r.ObserveExecution(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	changes := []struct {
		name   string
		change func(*SettleCommand)
	}{
		{"result", func(v *SettleCommand) { v.ResultID = "changed" }},
		{"manifest", func(v *SettleCommand) { v.ManifestDigest[0]++ }},
		{"crew", func(v *SettleCommand) { v.CrewDigest[0]++ }},
		{"epoch", func(v *SettleCommand) { v.Epoch++ }},
		{"claim", func(v *SettleCommand) { v.ClaimToken += "-changed" }},
		{"project", func(v *SettleCommand) { v.Project = "foreign" }},
		{"agent_run", func(v *SettleCommand) { v.AgentRun = "foreign" }},
	}
	for _, test := range changes {
		t.Run(test.name, func(t *testing.T) {
			changed := c
			test.change(&changed)
			if _, err := r.ObserveExecution(t.Context(), changed); !errors.Is(err, ErrIdempotencyConflict) {
				t.Fatal(err)
			}
		})
	}
}

func TestTaskCancellationSettlesAndStopsAtomically(t *testing.T) {
	r, q := settlementFixture(t)
	c := successResult(q)
	c.Class, c.Outcome, c.Reason, c.Outputs = "parked", "", "cancelled", nil
	c.Checkpoint = []byte(`{}`)
	c.RemainingWork = "review account blockers and explicitly request Task execution"

	settled, stopped, err := r.SettleTaskCancellation(t.Context(), c, "account unavailable")
	if err != nil || settled.RunID != q.RunID || !stopped.Active || stopped.Target != (ExecutionTarget{Kind: TargetTask, Project: q.Project, Goal: q.Goal, Task: q.Task}) {
		t.Fatal(settled, stopped, err)
	}
	replayed, replayedStop, err := r.SettleTaskCancellation(t.Context(), c, "account unavailable")
	if err != nil || !reflect.DeepEqual(settled, replayed) || !reflect.DeepEqual(stopped, replayedStop) {
		t.Fatal("cancellation replay changed", replayed, replayedStop, err)
	}
	detail, err := r.QueryRunDetail(t.Context(), q.Project, q.Goal, q.RunID)
	if err != nil || detail.Reason != "cancelled" || detail.Class != "parked" {
		t.Fatal("cancelled result missing", detail, err)
	}

	caller := ExecutionControlCaller{Project: q.Project, Principal: "operator", Operator: true, AuthorityRevision: "test"}
	preview, err := r.PreviewExecutionStart(t.Context(), caller, ExecutionStartPreviewRequest{Target: stopped.Target})
	if err != nil {
		t.Fatal(err)
	}
	start := startCommand(preview, "explicit-account-resume")
	start.SessionRecovery = map[string]SessionRecoveryEvidence{q.RunID: sessionRecoveryForTest(t, r, q.RunID)}
	receipt, err := r.StartExecution(t.Context(), caller, start)
	assertFreshStartWithoutStudioIdentity(t, receipt, err)
}

func assertFreshStartWithoutStudioIdentity(t *testing.T, receipt ExecutionStartReceipt, err error) {
	t.Helper()
	if err != nil || len(receipt.Sources) != 0 || len(receipt.SourceBlockers) != 0 || receipt.Disposition != StartAccepted {
		t.Fatal("source without Studio identity blocked fresh Start", receipt, err)
	}
}

func TestExplicitStartFallsBackFreshForSettledRuntimeFailure(t *testing.T) {
	for _, reason := range []string{"runtime_source_missing", "waiting"} {
		t.Run(reason, func(t *testing.T) {
			r, q := settlementFixture(t)
			c := successResult(q)
			c.Class, c.Outcome, c.Reason, c.Outputs = "parked", "", reason, nil
			c.Checkpoint = []byte(`{}`)
			c.RemainingWork = "execute admitted NodeRun"
			if _, err := r.Settle(t.Context(), c); err != nil {
				t.Fatal(err)
			}
			scope := mustExecutionScope(t, r, q.Project)
			if err := r.AbortExecutionStart(t.Context(), q.Project, scope.CommandID, nil); err != nil {
				t.Fatal(err)
			}

			caller := ExecutionControlCaller{Project: q.Project, Principal: "operator", Operator: true, AuthorityRevision: "test"}
			preview, err := r.PreviewExecutionStart(t.Context(), caller, ExecutionStartPreviewRequest{Target: ExecutionTarget{Kind: TargetTask, Project: q.Project, Goal: q.Goal, Task: q.Task}})
			if err != nil {
				t.Fatal(err)
			}
			start := startCommand(preview, "explicit-runtime-resume")
			start.SessionRecovery = map[string]SessionRecoveryEvidence{q.RunID: sessionRecoveryForTest(t, r, q.RunID)}
			receipt, err := r.StartExecution(t.Context(), caller, start)
			assertFreshStartWithoutStudioIdentity(t, receipt, err)
		})
	}
}

func TestTaskCancellationRejectsStaleClaimWithoutHold(t *testing.T) {
	r, q := settlementFixture(t)
	c := successResult(q)
	c.Class, c.Outcome, c.Reason, c.Outputs = "parked", "", "cancelled", nil
	c.ClaimToken = "stale"
	c.RemainingWork = "review account blockers"
	if _, _, err := r.SettleTaskCancellation(t.Context(), c, "account unavailable"); !errors.Is(err, ErrStaleRun) {
		t.Fatal(err)
	}
	target := ExecutionTarget{Kind: TargetTask, Project: q.Project, Goal: q.Goal, Task: q.Task}
	hold, err := r.queryExecutionTarget(t.Context(), target)
	if err != nil || hold.Hold.Active {
		t.Fatal("stale cancellation installed a hold", hold, err)
	}
}

func TestTaskCancellationFailureRollsBackResultAndHold(t *testing.T) {
	r, q := settlementFixture(t)
	if _, err := r.store.db.Exec(`CREATE TRIGGER reject_task_cancel BEFORE INSERT ON flow_receipts WHEN NEW.command_id LIKE 'task-cancel-%' BEGIN SELECT RAISE(ABORT,'injected'); END`); err != nil {
		t.Fatal(err)
	}
	c := successResult(q)
	c.Class, c.Outcome, c.Reason, c.Outputs = "parked", "", "cancelled", nil
	c.RemainingWork = "review account blockers"
	if _, _, err := r.SettleTaskCancellation(t.Context(), c, "account unavailable"); err == nil {
		t.Fatal("injected cancellation write succeeded")
	}
	target := ExecutionTarget{Kind: TargetTask, Project: q.Project, Goal: q.Goal, Task: q.Task}
	query, err := r.queryExecutionTarget(t.Context(), target)
	if err != nil || query.Hold.Active {
		t.Fatal("failed cancellation left a hold", query, err)
	}
	var result []byte
	if err = r.store.db.QueryRow(`SELECT result FROM flow_execution_records WHERE project=? AND id=?`, q.Project, q.RunID).Scan(&result); err != nil || len(result) != 0 {
		t.Fatal("failed cancellation settled the run", err)
	}
}

func TestSettlementRejectsDivergentWorkStopProjection(t *testing.T) {
	r, q := settlementFixture(t)
	c := successResult(q)
	c.Class, c.Outcome, c.Reason, c.Outputs = "parked", "", "work_blocked", nil
	c.RemainingWork = "different continuation"
	c.Stop = &WorkStop{Reason: "input unavailable", Completed: []string{}, Remaining: []string{"finish work"}, Evidence: []string{"source:input"}, ResumeCondition: "input is supplied", NextAction: "supply input"}
	if _, err := r.Settle(t.Context(), c); !errors.Is(err, ErrInvalidResult) {
		t.Fatal("divergent stop accepted", err)
	}
}

func TestSettlementRejectsParkReasonWithoutWorkStop(t *testing.T) {
	for _, reason := range []string{"work_blocked", "missing_prerequisite"} {
		t.Run(reason, func(t *testing.T) {
			r, q := settlementFixture(t)
			c := successResult(q)
			c.Class, c.Outcome, c.Reason, c.Outputs = "parked", "", reason, nil
			if _, err := r.Settle(t.Context(), c); !errors.Is(err, ErrInvalidResult) {
				t.Fatal("park reason without stop accepted", err)
			}
		})
	}
}

func TestCanonicalResultPreservesEmptyWorkStopCompleted(t *testing.T) {
	c := canonicalResult(SettleCommand{Stop: &WorkStop{Completed: []string{}}})
	if c.Stop.Completed == nil {
		t.Fatal("explicit empty completed list became nil")
	}
}
