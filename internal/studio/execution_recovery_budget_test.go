package studio

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestExecutionRecoveryBudgetHistory(t *testing.T) {
	s, fix, old, terminal := fixFixture(t, "original_implementer_resume")
	var before []byte
	if err := s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, old.ID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	fresh, err := s.AdmitFreshWork(t.Context(), recoveryCommand(t, old, fix.Crew))
	if err != nil {
		t.Fatal(err)
	}
	current, _, err := s.beginLoop(t.Context(), LoopCommand{Run: fresh.ID, Lane: fresh.Admission.Lane})
	if err != nil {
		t.Fatal(err)
	}
	current.Budget.InputTokens += 10
	if err := s.recordBudget(t.Context(), fresh.ID, *current.Budget); err != nil {
		t.Fatal(err)
	}
	query, err := s.QueryExecutionRuns(t.Context(), "p", []string{old.Admission.Origin.NodeRun.RunID, fresh.Admission.Origin.NodeRun.RunID}, 0, 100)
	if err != nil || len(query.Runs) != 2 {
		t.Fatal("historical source aborted recovery projection", query, err)
	}
	for _, run := range query.Runs {
		want := terminal.Budget.InputTokens
		if run.ID == fresh.ID {
			want = current.Budget.InputTokens
		}
		if run.Budget == nil || run.Budget.Identity != terminal.Budget.Identity || run.Budget.InputTokens != want {
			t.Fatalf("Run %s budget = %+v, want usage %d", run.ID, run.Budget, want)
		}
	}
	var after []byte
	if err := s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, old.ID).Scan(&after); err != nil || !bytes.Equal(before, after) {
		t.Fatal("query rewrote closed source history", err)
	}
	assertMissingHistoricalBudgetRejected(t, s, old, terminal)
}

func assertMissingHistoricalBudgetRejected(t *testing.T, s *Store, old RunManifest, terminal LoopResult) {
	t.Helper()
	terminal.Budget = nil
	raw, _ := json.Marshal(terminal)
	if _, err := s.db.Exec(`UPDATE studio_loops SET result=? WHERE run_id=?`, raw, old.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.QueryExecutionRuns(t.Context(), "p", []string{old.Admission.Origin.NodeRun.RunID}, 0, 100); err == nil {
		t.Fatal("missing historical budget became zero usage")
	}
}
