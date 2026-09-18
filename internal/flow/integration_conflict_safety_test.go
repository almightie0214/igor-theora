package flow

import (
	"context"
	"crypto/sha256"
	"errors"
	"reflect"
	"testing"
)

func TestIntegrationConflictRollback(t *testing.T) {
	for _, phase := range []string{"notification", "conflict receipt", "receipt"} {
		t.Run(phase, func(t *testing.T) {
			r, c := conflictFixture(t, false)
			before := developmentCounts(t, r)
			trigger := "CREATE TRIGGER fail_conflict BEFORE INSERT ON flow_integration_conflicts BEGIN SELECT RAISE(ABORT,'notification crash'); END"
			if phase == "conflict receipt" {
				trigger = "CREATE TRIGGER fail_conflict BEFORE INSERT ON flow_integration_conflict_receipts BEGIN SELECT RAISE(ABORT,'conflict receipt crash'); END"
			} else if phase == "receipt" {
				trigger = "CREATE TRIGGER fail_conflict BEFORE INSERT ON flow_receipts WHEN NEW.command_id='conflict-result' BEGIN SELECT RAISE(ABORT,'commit crash'); END"
			}
			if _, err := r.store.db.Exec(trigger); err != nil {
				t.Fatal(err)
			}
			p, err := r.PlanDevelopment(context.Background(), c)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = r.SettleDevelopment(context.Background(), c, DevelopmentExpansionApplication{Plan: p}); err == nil {
				t.Fatal("partial commit accepted")
			}
			if !reflect.DeepEqual(before, developmentCounts(t, r)) {
				t.Fatal("partial settlement")
			}
			out, err := r.QueryIntegrationConflicts(context.Background(), "p", false)
			if err != nil || len(out) != 0 {
				t.Fatal(out, err)
			}
			if _, err = r.store.db.Exec("DROP TRIGGER fail_conflict"); err != nil {
				t.Fatal(err)
			}
			settleConflict(t, r, c)
		})
	}
}

func TestIntegrationConflictRejectsForgedEvidence(t *testing.T) {
	for _, name := range []string{"run", "head", "base", "reference", "sources", "candidate", "stage", "missing"} {
		t.Run(name, func(t *testing.T) {
			r, c := conflictFixture(t, true)
			var payload struct {
				Candidate        any
				Conflict         *ConflictReference
				ConflictEvidence *IntegrationConflictEvidence
			}
			if err := decodeReviewJSON(c.Outputs[0].Payload, &payload); err != nil {
				t.Fatal(err)
			}
			switch name {
			case "run":
				payload.ConflictEvidence.PreparationRun = "foreign"
			case "head":
				payload.ConflictEvidence.Head = "invalid"
			case "base":
				payload.ConflictEvidence.MergeBases = nil
			case "reference":
				payload.Conflict.Object = "other"
			case "sources":
				c.Outputs[0].Sources = nil
			case "candidate":
				payload.Candidate = "not-a-conflict"
			case "stage":
				c.Outputs[0].Port = "review"
			case "missing":
				payload.ConflictEvidence = nil
			}
			c.Outputs[0].Payload = canonicalJSON(payload)
			c.Outputs[0].Digest = sha256.Sum256(c.Outputs[0].Payload)
			before := developmentCounts(t, r)
			if _, err := r.Settle(context.Background(), c); !errors.Is(err, ErrInvalidResult) {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, developmentCounts(t, r)) {
				t.Fatal("invalid evidence wrote state")
			}
		})
	}
}

func TestIntegrationConflictCommonReceiptIsSealedWithSource(t *testing.T) {
	r, c := conflictFixture(t, true)
	settleConflict(t, r, c)
	ctx := context.Background()
	pending, err := r.QueryIntegrationConflicts(ctx, "p", true)
	if err != nil || len(pending) != 0 {
		t.Fatal("common Investigation source left a second conflict consumer", pending, err)
	}
	history, err := r.QueryIntegrationConflicts(ctx, "p", false)
	if err != nil || len(history) != 1 || history[0].Receipt == nil || history[0].Receipt.Identity != history[0].Identity || history[0].Receipt.Incident != history[0].Identity {
		t.Fatal("sealed conflict source receipt", history, err)
	}
	foreign, err := r.QueryIntegrationConflicts(ctx, "foreign", false)
	if err != nil || len(foreign) != 0 {
		t.Fatal(foreign, err)
	}
	assertConflictPark(t, r, c, true)
}
