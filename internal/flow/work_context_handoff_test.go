package flow

import (
	"crypto/sha256"
	"errors"
	"reflect"
	"testing"
)

func TestWorkContextFreshChoiceAndOldReceiptReplayCannotOverwriteWinner(t *testing.T) {
	r, source, q, a, digest := sessionChoiceSuccessorFixture(t)
	b := SelectWorkContextCommand{Project: q.Project, CommandID: "select-B", Request: q, Expected: a, Session: "B", Preparation: "prepared-B", HandoffDigest: sha256.Sum256([]byte("handoff-B")), SourceResultDigest: digest, WriterEnded: true, WorkspaceSourceRun: source.RunID, AccountingSourceRun: source.RunID, WorkspaceEvidence: sha256.Sum256([]byte("retained-native-work")), Fresh: true, Reason: "accepted correction requires another perspective"}
	selected, err := r.SelectWorkContext(t.Context(), b)
	if err != nil || selected.Revision != 2 || selected.ContextSourceRun != "" || selected.WorkspaceSourceRun != source.RunID {
		t.Fatal("fresh perspective did not separate transcript/code/accounting", selected, err)
	}
	loser := b
	loser.CommandID, loser.Session = "select-C", "C"
	if _, err = r.SelectWorkContext(t.Context(), loser); !errors.Is(err, ErrStaleRun) {
		t.Fatal("CAS loser overwrote B", err)
	}
	original := SelectWorkContextCommand{Project: source.Project, CommandID: "select-source-A", Request: source, Session: "A", Preparation: "prepared-A", HandoffDigest: sha256.Sum256([]byte("handoff-A"))}
	replay, err := r.SelectWorkContext(t.Context(), original)
	if err != nil || replay.Session != "A" {
		t.Fatal("old exact receipt did not replay", replay, err)
	}
	current, err := r.QueryWorkContextSelection(t.Context(), q.Project, q.WorkflowRun, q.SessionPurpose, q.ContextKey)
	if err != nil || !reflect.DeepEqual(current, selected) {
		t.Fatal("old replay changed B", current, err)
	}
	if _, err = r.Settle(t.Context(), successResult(source)); err != nil {
		t.Fatal("late original acceptance did not reconcile", err)
	}
	current, err = r.QueryWorkContextSelection(t.Context(), q.Project, q.WorkflowRun, q.SessionPurpose, q.ContextKey)
	if err != nil || !reflect.DeepEqual(current, selected) {
		t.Fatal("late A receipt changed B", current, err)
	}
}

func sessionChoiceSuccessorFixture(t *testing.T) (Root, ExecutionRequest, ExecutionRequest, WorkContextSelection, [32]byte) {
	t.Helper()
	r, source := settlementFixture(t)
	command := SelectWorkContextCommand{Project: source.Project, CommandID: "select-source-A", Request: source, Session: "A", Preparation: "prepared-A", HandoffDigest: sha256.Sum256([]byte("handoff-A"))}
	if _, err := r.SelectWorkContext(t.Context(), command); err != nil {
		t.Fatal(err)
	}
	if _, err := r.BindWorkContext(t.Context(), BindWorkContextCommand{Project: source.Project, CommandID: "bind-source-A", Request: source, Session: "A", WorkspaceSourceRun: source.RunID, AccountingSourceRun: source.RunID}); err != nil {
		t.Fatal(err)
	}
	unit := WorkUnit{ID: "a-perspective", Key: "a-perspective", Parent: source.WorkUnit, SourceWork: source.WorkUnit, WorkflowRun: source.WorkflowRun, Meaning: "continue this work with another perspective", ExecutorKey: source.ExecutorKey, Policy: new(source.Policy), SessionPurpose: source.SessionPurpose, ContextKey: source.ContextKey, Outcomes: []string{"done"}}
	if _, err := r.RegisterWorkUnit(t.Context(), RegisterWorkUnitCommand{Project: source.Project, CommandID: "register-perspective-work", RunID: source.RunID, Unit: unit, Requirements: []WorkDependency{{From: source.WorkUnit, To: unit.ID, Kind: RequiresSuccess}}}); err != nil {
		t.Fatal(err)
	}
	joinExecutionFixture(t, r, source.Project, source.RunID)
	if _, err := r.Settle(t.Context(), successResult(source)); err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: source.Project, Goal: source.Goal, CommandID: "claim-perspective-work"})
	if err != nil || claim.Request == nil || claim.Request.WorkUnit != unit.ID {
		t.Fatal(claim, err)
	}
	q := *claim.Request
	a, err := r.QueryWorkContextSelection(t.Context(), q.Project, q.WorkflowRun, q.SessionPurpose, q.ContextKey)
	if err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err = r.store.db.QueryRow(`SELECT result_digest FROM flow_execution_observations WHERE project=? AND run_id=?`, q.Project, source.RunID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var digest [32]byte
	copy(digest[:], raw)
	return r, source, q, a, digest
}

func TestWorkContextSelectionRejectsStopAndPreservesPriorReceipt(t *testing.T) {
	r, q := settlementFixture(t)
	c := SelectWorkContextCommand{Project: q.Project, CommandID: "select-before-stop", Request: q, Session: "A", Preparation: "prepared-A", HandoffDigest: sha256.Sum256([]byte("handoff"))}
	first, err := r.SelectWorkContext(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.StopExecution(t.Context(), ExecutionControlCaller{Project: q.Project, Principal: "operator", AuthorityRevision: "fixture", Operator: true}, StopExecutionCommand{Target: ExecutionTarget{Kind: TargetTask, Project: q.Project, Goal: q.Goal, Task: q.Task}, CommandID: "stop-selected-work", Reason: "explicit Stop"}); err != nil {
		t.Fatal(err)
	}
	replay, err := r.SelectWorkContext(t.Context(), c)
	if err != nil || replay != first {
		t.Fatal("Stop prevented receipt-only replay", replay, err)
	}
	next := c
	next.CommandID = "selection-after-stop"
	if _, err = r.SelectWorkContext(t.Context(), next); err == nil {
		t.Fatal("selection minted authority after Stop")
	}
}
