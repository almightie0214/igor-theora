package flow

import (
	"bytes"
	"strings"
	"testing"
)

func TestInvestigationConflictAbandonTerminatesWithoutChangingHistory(t *testing.T) {
	r, c, n, b := acceptedCommonConflictInvestigation(t, ConflictAbandon, []ConflictRepairAction{ConflictAbandon})
	var before, after []byte
	if err := r.store.db.QueryRow(`SELECT result FROM flow_execution_records WHERE project=? AND id=?`, c.Project, c.Source).Scan(&before); err != nil {
		t.Fatal(err)
	}
	decision, err := r.ApplyInvestigation(t.Context(), c)
	if err != nil || decision.Action != "abandon" || decision.Resumed {
		t.Fatal(decision, err)
	}
	state, err := r.QueryRuntime(t.Context(), c.Project, n.Goal)
	if err != nil || state.Tasks[n.Task] != TaskFailed {
		t.Fatal(state.Tasks, err)
	}
	if err = r.store.db.QueryRow(`SELECT result FROM flow_execution_records WHERE project=? AND id=?`, c.Project, c.Source).Scan(&after); err != nil || !bytes.Equal(before, after) {
		t.Fatal("source history changed", err)
	}
	afterBundle, err := r.QueryBundle(t.Context(), c.Project, n.Goal, 0)
	if err != nil || !sameWorkflowSpecification(b.Tasks[0].Workflow, afterBundle.Tasks[0].Workflow) {
		t.Fatal("abandon rewrote graph", err)
	}
	if replay, err := r.ApplyInvestigation(t.Context(), c); err != nil || replay != decision {
		t.Fatal(replay, err)
	}
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: n.Goal, CommandID: "after-abandon"})
	if err != nil || claim.Request != nil {
		t.Fatal("failed execution readmitted", claim, err)
	}
}

func TestInvestigationConflictAbandonRejectsUnsafeAuthority(t *testing.T) {
	for _, name := range []string{"policy", "head", "proof", "effect", "scope"} {
		t.Run(name, func(t *testing.T) {
			allowed := []ConflictRepairAction{ConflictAbandon}
			if name == "policy" {
				allowed = []ConflictRepairAction{ConflictReprepare}
			}
			r, c, n, _ := acceptedCommonConflictInvestigation(t, ConflictAbandon, allowed, commonConflictInvestigationOptions{unknown: name == "effect"})
			if name == "head" {
				c.Conflict.CurrentHead = strings.Repeat("d", 40)
			}
			if name == "proof" {
				c.Conflict = nil
			}
			if name == "scope" {
				if _, err := r.store.db.Exec(`UPDATE flow_execution_scopes SET approval=json_set(approval,'$.Members',json('[]')) WHERE project=?`, c.Project); err != nil {
					t.Fatal(err)
				}
			}
			d, err := r.ApplyInvestigation(t.Context(), c)
			if err != nil || d.Action != "revise_plan" || d.Resumed {
				t.Fatal(d, err)
			}
			state, err := r.QueryRuntime(t.Context(), c.Project, n.Goal)
			if err != nil || state.Tasks[n.Task] == TaskFailed {
				t.Fatal("unsafe abandonment", state.Tasks, err)
			}
		})
	}
}

func TestInvestigationConflictAbandonPreservesUnknownOperation(t *testing.T) {
	r, c, n, _ := acceptedCommonConflictInvestigation(t, ConflictAbandon, []ConflictRepairAction{ConflictAbandon})
	if _, err := r.store.db.Exec(`INSERT INTO flow_execution_operations VALUES(?,?,?,?,?,?)`, c.Project, c.Source, "external", "repo", []byte(`{}`), "unknown"); err != nil {
		t.Fatal(err)
	}
	d, err := r.ApplyInvestigation(t.Context(), c)
	if err != nil || d.Action != "revise_plan" {
		t.Fatal(d, err)
	}
	var state string
	if err = r.store.db.QueryRow(`SELECT state FROM flow_execution_operations WHERE project=? AND run_id=?`, c.Project, c.Source).Scan(&state); err != nil || state != "unknown" {
		t.Fatal(state, err)
	}
	runtime, err := r.QueryRuntime(t.Context(), c.Project, n.Goal)
	if err != nil || runtime.Tasks[n.Task] == TaskFailed {
		t.Fatal(runtime.Tasks, err)
	}
}

func TestInvestigationConflictAbandonRollsBackWithDecision(t *testing.T) {
	r, c, n, _ := acceptedCommonConflictInvestigation(t, ConflictAbandon, []ConflictRepairAction{ConflictAbandon})
	if _, err := r.store.db.Exec(`CREATE TRIGGER reject_abandon BEFORE UPDATE OF decision ON flow_investigations BEGIN SELECT RAISE(ABORT,'decision unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ApplyInvestigation(t.Context(), c); err == nil {
		t.Fatal("missing decision accepted")
	}
	state, err := r.QueryRuntime(t.Context(), c.Project, n.Goal)
	if err != nil || state.Tasks[n.Task] == TaskFailed {
		t.Fatal("terminal state escaped rollback", state.Tasks, err)
	}
}
