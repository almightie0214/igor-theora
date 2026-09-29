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
	query, err := s.QueryExecutionRuns(t.Context(), "p", []string{old.Admission.Origin.WorkExecution.RunID, fresh.Admission.Origin.WorkExecution.RunID}, 0, 100)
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

func TestExecutionRecoveryBudgetOmitsWaitingPredecessor(t *testing.T) {
	s, fix, old, terminal := fixFixture(t, "original_implementer_resume")
	fresh, err := s.AdmitFreshWork(t.Context(), recoveryCommand(t, old, fix.Crew))
	if err != nil {
		t.Fatal(err)
	}
	current, _, err := s.beginLoop(t.Context(), LoopCommand{Run: fresh.ID, Lane: fresh.Admission.Lane})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`UPDATE studio_loops SET result=NULL,state='waiting',reason='["execution_investigation_required"]' WHERE run_id=?`, old.ID); err != nil {
		t.Fatal(err)
	}
	query, err := s.QueryExecutionRuns(t.Context(), "p", []string{old.Admission.Origin.WorkExecution.RunID, fresh.Admission.Origin.WorkExecution.RunID}, 0, 100)
	if err != nil || len(query.Runs) != 2 {
		t.Fatal("waiting predecessor hid execution status", query, err)
	}
	for _, run := range query.Runs {
		if run.ID == old.ID && run.Budget != nil {
			t.Fatal("waiting predecessor borrowed successor budget", run.Budget)
		}
		if run.ID == fresh.ID && (run.Budget == nil || run.Budget.Identity != terminal.Budget.Identity || run.Budget.InputTokens != current.Budget.InputTokens) {
			t.Fatal("successor budget missing", run.Budget)
		}
	}
}

func TestExecutionRecoveryBudgetRejectsBrokenSuccessorHead(t *testing.T) {
	s, fix, old, terminal := fixFixture(t, "original_implementer_resume")
	command := recoveryCommand(t, old, fix.Crew)
	fresh, err := s.AdmitFreshWork(t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	request := *command.Origin.WorkExecution
	request.RunID = "unstarted-recovery"
	command.Origin.WorkExecution = &request
	unstarted, err := s.AdmitFreshWork(t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.beginLoop(t.Context(), LoopCommand{Run: fresh.ID, Lane: fresh.Admission.Lane}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`UPDATE studio_loops SET result=NULL,state='waiting',reason='["execution_investigation_required"]' WHERE run_id=?`, old.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`UPDATE studio_budget_accounts SET head=? WHERE identity=?`, unstarted.ID, terminal.Budget.Identity); err != nil {
		t.Fatal(err)
	}
	if _, err = s.QueryExecutionRuns(t.Context(), "p", []string{old.Admission.Origin.WorkExecution.RunID}, 0, 100); err == nil {
		t.Fatal("unstarted recovery head hid missing accounting claim")
	}
	if _, err = s.db.Exec(`UPDATE studio_budget_accounts SET head='missing-successor' WHERE identity=?`, terminal.Budget.Identity); err != nil {
		t.Fatal(err)
	}
	if _, err = s.QueryExecutionRuns(t.Context(), "p", []string{old.Admission.Origin.WorkExecution.RunID}, 0, 100); err == nil {
		t.Fatal("broken recovery head hid missing accounting lineage")
	}
	if _, err = s.db.Exec(`UPDATE studio_budget_accounts SET head=? WHERE identity=?`, fresh.ID, terminal.Budget.Identity); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`DROP TRIGGER studio_runs_no_update`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`UPDATE studio_runs SET admission='{}' WHERE run_id=?`, fresh.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.QueryExecutionRuns(t.Context(), "p", []string{old.Admission.Origin.WorkExecution.RunID}, 0, 100); err == nil {
		t.Fatal("corrupt recovery admission hid broken accounting lineage")
	}
	corrupt := fresh.Admission
	seal := *corrupt.Recovery
	seal.BindingDigest = [32]byte{}
	corrupt.Recovery = &seal
	raw, _ := json.Marshal(corrupt)
	if _, err = s.db.Exec(`UPDATE studio_runs SET admission=? WHERE run_id=?`, raw, fresh.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.QueryExecutionRuns(t.Context(), "p", []string{old.Admission.Origin.WorkExecution.RunID}, 0, 100); err == nil {
		t.Fatal("corrupt recovery seal hid broken accounting lineage")
	}
}

func assertMissingHistoricalBudgetRejected(t *testing.T, s *Store, old RunManifest, terminal LoopResult) {
	t.Helper()
	terminal.Budget = nil
	raw, _ := json.Marshal(terminal)
	if _, err := s.db.Exec(`UPDATE studio_loops SET result=? WHERE run_id=?`, raw, old.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.QueryExecutionRuns(t.Context(), "p", []string{old.Admission.Origin.WorkExecution.RunID}, 0, 100); err == nil {
		t.Fatal("missing historical budget became zero usage")
	}
}
