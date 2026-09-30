package flow

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestInvestigationApplyStorageFailureAndReopenReplay(t *testing.T) {
	for _, boundary := range []string{"decision", "receipt"} {
		t.Run(boundary, func(t *testing.T) {
			r, c, source := acceptedInvestigationFixture(t, nil)
			before := developmentCounts(t, r)
			trigger := `CREATE TRIGGER fail_investigation BEFORE UPDATE OF decision ON flow_investigations BEGIN SELECT RAISE(ABORT,'decision write failed'); END`
			if boundary == "receipt" {
				trigger = `CREATE TRIGGER fail_investigation BEFORE INSERT ON flow_events WHEN NEW.command_id='apply' BEGIN SELECT RAISE(ABORT,'receipt write failed'); END`
			}
			if _, err := r.store.db.Exec(trigger); err != nil {
				t.Fatal(err)
			}
			if _, err := r.ApplyInvestigation(t.Context(), c); err == nil {
				t.Fatal("failed storage accepted")
			}
			if !reflect.DeepEqual(before, developmentCounts(t, r)) {
				t.Fatal("partial Graph survived rollback")
			}
			if _, err := r.store.db.Exec(`DROP TRIGGER fail_investigation`); err != nil {
				t.Fatal(err)
			}
			applied, err := r.ApplyInvestigation(t.Context(), c)
			if err != nil || !applied.Resumed {
				t.Fatal(applied, err)
			}
			assertInvestigationReopenReplay(t, r, c, source, applied)
		})
	}
}

func TestInvestigationPauseDoesNotGrantContinuation(t *testing.T) {
	r, c, source := acceptedInvestigationFixture(t, nil)
	caller := ExecutionControlCaller{Project: c.Project, Principal: "operator", Operator: true, AuthorityRevision: "current"}
	control, err := r.QueryExecutionControl(t.Context(), caller, c.Project)
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.SetExecutionPaused(t.Context(), caller, SetExecutionPausedCommand{Project: c.Project, CommandID: "pause-investigation", ExpectedRevision: control.Control.Revision, ExpectedScopeRevision: control.ScopeRevision, Paused: true, Reason: "operator pause"})
	if err != nil {
		t.Fatal(err)
	}
	decision, err := r.ApplyInvestigation(t.Context(), c)
	if err != nil || decision.Resumed {
		t.Fatal("pause bypass", decision, err)
	}
	state, err := r.QueryRuntime(t.Context(), c.Project, source.Goal)
	if err != nil || state.Snapshot.Units[source.WorkUnit].State != WorkParked {
		t.Fatal("source not protected", err)
	}
}

func assertInvestigationReopenReplay(t *testing.T, r Root, c InvestigationCommand, source InvestigationSource, applied InvestigationDecision) {
	var err error
	counts := developmentCounts(t, r)
	db := r.store.db
	r.Shutdown()
	r, err = Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(t.Context(), RuntimePolicy{LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	replayed, err := r.ApplyInvestigation(t.Context(), c)
	if err != nil || replayed != applied || !reflect.DeepEqual(counts, developmentCounts(t, r)) {
		t.Fatal("lost response duplicated graph", replayed, err)
	}
	changed := c
	changed.Digest[0]++
	if _, err = r.ApplyInvestigation(t.Context(), changed); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal("changed payload replay", err)
	}
	state, err := r.QueryRuntime(t.Context(), c.Project, source.Goal)
	if err != nil || state.Snapshot.Units[source.WorkUnit].State != WorkSkipped {
		t.Fatal("original work was rewritten or not retired", state, err)
	}
	var successors int
	for _, unit := range state.Snapshot.Bundle.Tasks[0].Workflow.Units {
		if unit.SourceWork == source.WorkUnit && unit.InvestigationContinuation != nil && state.Snapshot.Units[unit.ID].State == WorkPending {
			successors++
		}
	}
	if successors != 1 {
		t.Fatal("exact source-linked continuation missing or duplicated", successors)
	}
}
