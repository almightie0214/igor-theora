package flow

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestTaskCompletionRestartRejectsStaleOrUntrustedEvidence(t *testing.T) {
	for name, change := range map[string]func(*TaskCompletionRecoveryCommand){
		"graph":  func(c *TaskCompletionRecoveryCommand) { c.ExpectedWorkflowRun += "-foreign" },
		"intent": func(c *TaskCompletionRecoveryCommand) { c.IntentDigest[0]++ },
		"path":   func(c *TaskCompletionRecoveryCommand) { c.PathReference += "stale" },
		"scope":  func(c *TaskCompletionRecoveryCommand) { c.ScopeRevision++ },
		"hold":   func(c *TaskCompletionRecoveryCommand) { c.HoldGeneration++ },
		"source": func(c *TaskCompletionRecoveryCommand) { c.ResultDigest[0]++ },
		"owner":  func(c *TaskCompletionRecoveryCommand) { c.OwnerEvidence = nil },
		"runs": func(c *TaskCompletionRecoveryCommand) {
			c.OwnerEvidence.Sources = []WorkRecoverySource{{WorkUnit: string(c.SourceWork), Runs: []string{"foreign-run"}}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, c, _ := taskCompletionRestartFixture(t)
			before := developmentCounts(t, r)
			change(&c)
			if _, err := r.RecoverTaskCompletion(t.Context(), c); err == nil {
				t.Fatal("invalid recovery admitted")
			}
			if !reflect.DeepEqual(before, developmentCounts(t, r)) {
				t.Fatal("rejected recovery changed history")
			}
		})
	}
	r, c, _ := taskCompletionRestartFixture(t)
	raw, _ := json.Marshal(c)
	var wire TaskCompletionRecoveryCommand
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RecoverTaskCompletion(t.Context(), wire); !errors.Is(err, ErrExecutionResumeBlocked) {
		t.Fatal("wire input acquired owner authority", err)
	}
}

func TestTaskCompletionRestartReplayAndCompetingDecision(t *testing.T) {
	r, c, _ := taskCompletionRestartFixture(t)
	first, err := r.RecoverTaskCompletion(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	before := developmentCounts(t, r)
	other := c
	other.CommandID += "-competing"
	if _, err = r.RecoverTaskCompletion(t.Context(), other); !errors.Is(err, ErrRevisionConflict) {
		t.Fatal(err)
	}
	r = reopenDevelopmentDatabase(t, r)
	lookup, found, err := r.LookupTaskCompletionRecovery(t.Context(), c)
	if err != nil || !found || !reflect.DeepEqual(first, lookup) {
		t.Fatal("replay lookup required live owner observation", lookup, found, err)
	}
	replay, err := r.RecoverTaskCompletion(t.Context(), c)
	if err != nil || !reflect.DeepEqual(first, replay) || !reflect.DeepEqual(before, developmentCounts(t, r)) {
		t.Fatal("lost-response replay changed attempt", replay, err)
	}
}

func TestTaskCompletionRestartRejectsHeldOrUsedClosure(t *testing.T) {
	for _, name := range []string{"hold", "active", "accepted", "publication", "analysis-active"} {
		t.Run(name, func(t *testing.T) {
			r, c, analysis := taskCompletionRestartFixture(t)
			if name == "hold" {
				_, err := r.StopExecution(t.Context(), ownerWakeCaller(ExecutionRequest{Project: c.Project}), StopExecutionCommand{Target: ExecutionTarget{Project: c.Project, Goal: c.Goal, Task: c.Task}, CommandID: "hold-recovery", Reason: "stop"})
				if err != nil {
					t.Fatal(err)
				}
			} else {
				node, state := WorkID("B-finalize"), WorkRunning
				if name == "accepted" {
					state = WorkSucceeded
				}
				if name == "publication" {
					node, state = WorkID(DevelopmentPublish), WorkSucceeded
				}
				if name == "analysis-active" {
					node = analysis
				}
				if _, err := r.store.db.Exec(`UPDATE flow_work_progress SET state=? WHERE project=? AND workflow_id=? AND id=?`, state, c.Project, c.ExpectedWorkflowRun, node); err != nil {
					t.Fatal(err)
				}
			}
			before := developmentCounts(t, r)
			if _, err := r.RecoverTaskCompletion(t.Context(), c); err == nil {
				t.Fatal("unsafe closure retired")
			}
			if !reflect.DeepEqual(before, developmentCounts(t, r)) {
				t.Fatal("unsafe retirement wrote partial evidence")
			}
		})
	}
}

func TestTaskCompletionRestartKeepsExhaustedRetryAllowance(t *testing.T) {
	r, c, _ := taskCompletionRestartFixture(t)
	if _, err := r.store.db.Exec(`UPDATE flow_work_progress SET retry_count=2 WHERE project=? AND workflow_id=? AND id=?`, c.Project, c.ExpectedWorkflowRun, c.SourceWork); err != nil {
		t.Fatal(err)
	}
	out, err := r.RecoverTaskCompletion(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	var used int
	if err = r.store.db.QueryRow(`SELECT retry_count FROM flow_work_progress WHERE project=? AND workflow_id=? AND id=?`, c.Project, out.WorkflowRun, out.WorkUnit).Scan(&used); err != nil || used != 2 {
		t.Fatal("retry allowance reset", used, err)
	}
}

func TestTaskCompletionRecoveryReceiptFailureRollsBackRevision(t *testing.T) {
	r, c, _ := taskCompletionRestartFixture(t)
	if _, err := r.store.db.Exec(`CREATE TRIGGER fail_fresh_receipt BEFORE INSERT ON flow_receipts WHEN NEW.command_id='fresh-recovery' BEGIN SELECT RAISE(ABORT,'receipt fault'); END`); err != nil {
		t.Fatal(err)
	}
	before := developmentCounts(t, r)
	if _, err := r.RecoverTaskCompletion(t.Context(), c); err == nil {
		t.Fatal("receipt fault accepted")
	}
	if !reflect.DeepEqual(before, developmentCounts(t, r)) {
		t.Fatal("fresh graph escaped receipt rollback")
	}
	b := mustQueryBundle(t, r, c.Project, c.Goal)
	if lineageTask(b, c.Task).Workflow.WorkflowRun != c.ExpectedWorkflowRun {
		t.Fatal("current revision advanced on failed commit")
	}
}

func TestStartReplayStateTracksExactRecoveryReceipts(t *testing.T) {
	for _, continuation := range []bool{false, true} {
		t.Run(map[bool]string{false: "fresh", true: "continued"}[continuation], func(t *testing.T) {
			r, c, _ := taskCompletionRestartFixture(t)
			c.OwnerEvidence.ContinuationReady = continuation
			before, err := r.QueryExecutionStartReplayState(t.Context(), c.Project, "fresh-start")
			if err != nil || len(before.PendingRecoveryPaths) != 1 || before.PendingRecoveryPaths[0].Reference != c.PathReference {
				t.Fatal("lost response before recovery lost its pending obligation", before, err)
			}
			if _, err = r.RecoverTaskCompletion(t.Context(), c); err != nil {
				t.Fatal(err)
			}
			after, err := r.QueryExecutionStartReplayState(t.Context(), c.Project, "fresh-start")
			if err != nil || len(after.PendingRecoveryPaths) != 0 || !after.Scope.Active || after.Aborted {
				t.Fatal("completed recovery remained pending", after, err)
			}
		})
	}
}

func TestStartReplayStateRejectsPriorEpochRecoveryAuthority(t *testing.T) {
	r, c, _ := taskCompletionRestartFixture(t)
	r = reopenDevelopmentDatabase(t, r)
	if err := r.Initialize(t.Context(), RuntimePolicy{LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	state, err := r.QueryExecutionStartReplayState(t.Context(), c.Project, "fresh-start")
	if err != nil || state.Scope.Active || len(state.PendingRecoveryPaths) != 0 {
		t.Fatal("old epoch authorized replay recovery", state, err)
	}
}

func TestStartReplayStateDoesNotReuseDifferentCommand(t *testing.T) {
	r, c, _ := taskCompletionRestartFixture(t)
	if _, err := r.RecoverTaskCompletion(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "next-source"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	stop := successResult(*claim.Request)
	stop.CommandID, stop.ResultID = "next-source-stop", "next-source-result"
	stop.Class, stop.Reason, stop.Outcome, stop.Outputs = "fatal_failure", "portable_source_unavailable", "", nil
	if _, err = r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	caller := ownerWakeCaller(*claim.Request)
	p := mustStartPreview(t, r, caller, ExecutionTarget{Project: c.Project, Goal: c.Goal, Task: c.Task}, StartExact)
	startFromPreview(t, r, caller, p, "different-start")
	current, err := r.QueryExecutionStartReplayState(t.Context(), c.Project, "different-start")
	if err != nil || len(current.PendingRecoveryPaths) != 1 || current.PendingRecoveryPaths[0].Reference == c.PathReference {
		t.Fatal("prior recovery satisfied a different Start", current, err)
	}
	old, err := r.QueryExecutionStartReplayState(t.Context(), c.Project, "fresh-start")
	if err != nil || len(old.PendingRecoveryPaths) != 0 {
		t.Fatal("old Start selected replacement recovery", old, err)
	}
}
