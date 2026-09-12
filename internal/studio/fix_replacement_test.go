package studio

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
)

func TestFixReplacementAfterTerminalBeforeFlowSettlement(t *testing.T) {
	for _, mode := range []string{"original_implementer_resume"} {
		for _, resumed := range []bool{false, true} {
			t.Run(mode+map[bool]string{false: "/initial", true: "/resumed"}[resumed], func(t *testing.T) {
				s, c, _, _ := fixFixture(t, mode)
				ctx := context.Background()
				if resumed {
					parked := finishReplacementAttempt(t, s, c, "budget_exhausted")
					c.Request.ContinuationRun = c.Request.RunID
					c.Request.RunID = "resume"
					c.Request.Checkpoint, _ = json.Marshal(parked.Admission.Fix.Checkpoint)
				}
				prior := finishReplacementAttempt(t, s, c, "completed")
				c.Request.ReplacedRuns = []string{c.Request.RunID, "not-admitted"}
				c.Request.RunID = "replacement"
				reopened, err := OpenStore(ctx, s.db)
				if err != nil {
					t.Fatal(err)
				}
				next, err := reopened.AdmitFix(ctx, c)
				if err != nil {
					t.Fatal(err)
				}
				if next.Admission.Budget.PreviousRun != prior.ID {
					t.Fatal("stale accounting predecessor")
				}
				result, _, err := reopened.beginLoop(ctx, LoopCommand{Run: next.ID, Lane: next.Admission.Lane})
				if err != nil {
					t.Fatal(err)
				}
				if result.Budget.InputTokens != 130+map[bool]uint64{false: 0, true: 7}[resumed] {
					t.Fatal("consumption reset")
				}
				replay, err := reopened.AdmitFix(ctx, c)
				if err != nil || !reflect.DeepEqual(next, replay) {
					t.Fatal("replacement replay", err)
				}
				old, err := reopened.Manifest(ctx, prior.Admission.Lane, prior.ID)
				if err != nil || !reflect.DeepEqual(old, prior) {
					t.Fatal("terminal manifest mutated", err)
				}
			})
		}
	}
}

func finishReplacementAttempt(t *testing.T, s *Store, c FixCommand, outcome string) RunManifest {
	t.Helper()
	ctx := context.Background()
	m, err := s.AdmitFix(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	r, _, err := s.beginLoop(ctx, LoopCommand{Run: m.ID, Lane: m.Admission.Lane})
	if err != nil {
		t.Fatal(err)
	}
	r.Run, r.ManifestDigest, r.Outcome = m.ID, m.Digest, outcome
	r.Budget.InputTokens += 7
	if err = s.recordBudget(ctx, m.ID, *r.Budget); err != nil {
		t.Fatal(err)
	}
	if err = s.saveLoop(ctx, &r); err != nil {
		t.Fatal(err)
	}
	return m
}
