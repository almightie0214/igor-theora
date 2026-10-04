package studio

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestProviderUnknownEffectStaysHeldWithKnownUsage(t *testing.T) {
	b := BudgetSummary{UnsettledEffects: []string{"original-provider-dispatch"}}
	before, _ := json.Marshal(b)
	if runBudgetSettled(b) {
		t.Fatal("known usage released unknown provider effect")
	}
	after, _ := json.Marshal(b)
	if !bytes.Equal(before, after) {
		t.Fatal("readiness rewrote provider uncertainty")
	}
}

func TestReopenedNativeIntentWithoutFinalReceiptCanContinueNewExecution(t *testing.T) {
	s, c, _, _ := admittedProgressFixture(t)
	first, err := s.AdmitFreshWork(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = s.beginLoop(t.Context(), LoopCommand{Run: first.ID, Lane: first.Admission.Lane})
	if err != nil {
		t.Fatal(err)
	}
	intent := processReceipt{Run: first.ID, Call: "interrupted-native", Invocation: "inv", Status: ToolEffectUnknown, Activated: true, Dispatch: "original-dispatch"}
	raw, _ := json.Marshal(intent)
	if _, err := s.db.Exec(`INSERT INTO studio_process_calls VALUES(?,?,?)`, first.ID, intent.Call, raw); err != nil {
		t.Fatal(err)
	}
	s, err = OpenStore(t.Context(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	next := admitReplacementOfFresh(t, s, c, first)
	command := LoopCommand{Run: next.ID, Lane: next.Admission.Lane}
	if _, _, err := s.beginLoop(t.Context(), command); err != nil {
		t.Fatal(err)
	}
	// This unit checks Studio accounting only. The production Flow/native host
	// boundary must independently prove retirement before admitting this E2.
	if err := s.invocationExecutionReady(t.Context(), command); err != nil {
		t.Errorf("historical native intent blocked new execution accounting: %v", err)
	}
	var retained []byte
	if err := s.db.QueryRow(`SELECT receipt FROM studio_process_calls WHERE run_id=? AND call_id=?`, first.ID, intent.Call).Scan(&retained); err != nil || !bytes.Equal(raw, retained) {
		t.Fatal("original native intent changed", err)
	}
}

func TestFreshRecoveryNativeUnknownWithoutFinalReceiptKeepsAccount(t *testing.T) {
	s, c, original, _ := admittedProgressFixture(t)
	if _, err := s.db.Exec(`UPDATE studio_loops SET result=NULL,state='executing' WHERE run_id=?`, original.ID); err != nil {
		t.Fatal(err)
	}
	intent := processReceipt{Run: original.ID, Call: "interrupted-native", Invocation: "inv", Status: ToolEffectUnknown, Activated: true, Dispatch: "original-dispatch"}
	raw, _ := json.Marshal(intent)
	if _, err := s.db.Exec(`INSERT INTO studio_process_calls VALUES(?,?,?)`, original.ID, intent.Call, raw); err != nil {
		t.Fatal(err)
	}
	s, err := OpenStore(t.Context(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	evidence, queryErr := s.QueryWorkRecovery(t.Context(), *c.Origin.WorkExecution.FreshRecovery)
	if queryErr != nil || !evidence.FreshEligible {
		t.Errorf("native ancestor hid accounting eligibility: %v", queryErr)
	}
	if _, err := s.AdmitFreshWork(t.Context(), c); err != nil {
		t.Errorf("native ancestor history blocked fresh recovery accounting: %v", err)
	}
	var retained, result []byte
	if err := s.db.QueryRow(`SELECT receipt FROM studio_process_calls WHERE run_id=? AND call_id=?`, original.ID, intent.Call).Scan(&retained); err != nil || !bytes.Equal(raw, retained) {
		t.Fatal("original native intent changed", err)
	}
	if err := s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, original.ID).Scan(&result); err != nil || len(result) != 0 {
		t.Fatal("original completion was manufactured", err)
	}
}
