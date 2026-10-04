package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
)

func stoppedWorkFixture(t *testing.T, prefix ...string) (*Store, LoopCommand, *stoppedProcessWire, WorkRecoveryBinding) {
	t.Helper()
	s, c, port := nativeToolsRuntime(t, []string{"process.run", "workspace.read"})
	recoveryClaimFixture(t, s, &c, &port)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	guard := port.Guard
	stopped := false
	port.Guard = func(ctx context.Context, claim CallExecutionClaim, apply func() error) error {
		var ready int
		if err := s.db.QueryRow(`SELECT count(*) FROM studio_budget_accounts WHERE head=? AND coalesce(json_array_length(summary,'$.Unsettled'),0)=0 AND EXISTS(SELECT 1 FROM studio_process_calls WHERE run_id=?) AND EXISTS(SELECT 1 FROM studio_http_responses WHERE kind='response')`, c.Run, c.Run).Scan(&ready); err != nil {
			return err
		}
		if ready != 0 {
			stopped = true
			cancel()
		}
		if stopped {
			return ErrConflict
		}
		return guard(ctx, claim, apply)
	}
	wire := &stoppedProcessWire{}
	_, err := NewAgentExecutor(s, port).ExecuteCodex(ctx, c, stoppedProcessExecutor(t, s, c, wire, prefix...))
	if err == nil || !stopped || wire.calls != len(prefix)+1 {
		t.Fatal("stop not reached", err, wire.calls)
	}
	assertStoppedLoopWait(t, s, c.Run)
	m, err := s.Manifest(t.Context(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	q := m.Admission.Origin.WorkExecution
	b := WorkRecoveryBinding{Project: q.Project, Goal: q.Goal, Task: q.Task, SourceWorkUnit: q.WorkUnit, SourceRun: q.RunID, Sources: []WorkRecoverySource{{WorkUnit: q.WorkUnit, Runs: []string{q.RunID}}}}
	b.Sources[0].Runs = stoppedFixtureSourceRuns(t, s, q.WorkUnit)
	return s, c, wire, b
}

func stoppedFixtureSourceRuns(t *testing.T, s *Store, work string) []string {
	t.Helper()
	rows, err := s.db.Query(`SELECT work_execution FROM studio_runs WHERE json_extract(admission,'$.Origin.WorkExecution.WorkUnit')=? ORDER BY work_execution`, work)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var runs []string
	for rows.Next() {
		var run string
		if err = rows.Scan(&run); err != nil {
			t.Fatal(err)
		}
		runs = append(runs, run)
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	return runs
}

func TestStoppedWorkContinuationKeepsStrictFreshAndSplitAccounting(t *testing.T) {
	s, c, _, b := stoppedWorkFixture(t)
	m, _ := s.Manifest(t.Context(), c.Lane, c.Run)
	proof, command, _, err := s.stoppedWorkSource(t.Context(), m, b)
	if err != nil {
		t.Fatal(err)
	}
	result, calls, err := s.stoppedWorkJournal(t.Context(), m, command)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.sealStoppedWork(t.Context(), m, proof, result, calls, b); err != nil {
		t.Fatal(err)
	}
	read := func(allow bool) error {
		return s.transaction(t.Context(), func(tx *sql.Tx) error {
			var err error
			if allow {
				_, _, err = readWorkRecoveryAccount(t.Context(), tx, b, &m)
			} else {
				_, _, err = readWorkRecoveryAccount(t.Context(), tx, b)
			}
			return err
		})
	}
	if err = read(true); err != nil {
		t.Fatal("exact continuation accounting", err)
	}
	if err = read(false); err == nil {
		t.Fatal("unknown source became fresh eligible")
	}
	b.Sources = append([]WorkRecoverySource{{WorkUnit: "separate-work", Runs: []string{"separate-run"}}}, b.Sources...)
	identity := recoveryWorkBudgetIdentity(b, "separate-work")
	if _, err = s.db.Exec(`INSERT INTO studio_budget_accounts(identity,head,summary) SELECT ?,head,summary FROM studio_budget_accounts WHERE head=?`, identity, c.Run); err != nil {
		t.Fatal(err)
	}
	if err = read(true); err == nil {
		t.Fatal("split account accepted")
	}
	assertStoppedRecoveryOrphanRejected(t, s, b, identity, read)
}

func assertStoppedRecoveryOrphanRejected(t *testing.T, s *Store, b WorkRecoveryBinding, identity string, read func(bool) error) {
	t.Helper()
	if _, err := s.db.Exec(`DELETE FROM studio_budget_accounts WHERE identity=?`, identity); err != nil {
		t.Fatal(err)
	}
	orphan, _ := json.Marshal(struct{ Binding CallBinding }{CallBinding{Project: b.Project, RunID: b.SourceRun, AgentRun: "orphan"}})
	if _, err := s.db.Exec(`INSERT INTO studio_selections VALUES('orphan','{"Kind":"studio","Studio":{"AgentRun":"orphan"}}','orphan','orphan','orphan',1,1,'{}',?,1)`, orphan); err != nil {
		t.Fatal(err)
	}
	if err := read(true); err == nil {
		t.Fatal("orphan source accepted")
	}
}

func TestStoppedWorkAccountingRequiresExactContinuation(t *testing.T) {
	s, c, _, b := stoppedWorkFixture(t)
	m, _ := s.Manifest(t.Context(), c.Lane, c.Run)
	proof, command, _, err := s.stoppedWorkSource(t.Context(), m, b)
	if err != nil {
		t.Fatal(err)
	}
	result, calls, err := s.stoppedWorkJournal(t.Context(), m, command)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.sealStoppedWork(t.Context(), m, proof, result, calls, b); err != nil {
		t.Fatal(err)
	}
	for _, damage := range []string{"exact", "context", "workspace", "session", "preparation", "fresh"} {
		t.Run(damage, func(t *testing.T) {
			a := m.Admission
			q := *a.Origin.WorkExecution
			q.ContextSourceRun, q.WorkspaceSourceRun, q.AccountingSourceRun = q.RunID, q.RunID, q.RunID
			q.RunID += "-next"
			q.SelectedSession = m.Admission.Session
			switch damage {
			case "context":
				q.ContextSourceRun = ""
			case "workspace":
				q.WorkspaceSourceRun = "other"
			case "session":
				q.SelectedSession = "other"
			case "preparation":
				q.SessionHandoffDigest[0] ^= 1
			case "fresh":
				q.FreshRecovery = &b
			}
			a.Origin.WorkExecution = &q
			err := s.transaction(t.Context(), func(tx *sql.Tx) error { _, _, err := readAccountingSource(t.Context(), tx, a); return err })
			if (err == nil) != (damage == "exact") {
				t.Fatal("continuation admission", damage, err)
			}
		})
	}
}

func TestStoppedWorkSealRollsBackInvalidAncestry(t *testing.T) {
	s, c, _, b := stoppedWorkFixture(t)
	m, _ := s.Manifest(t.Context(), c.Lane, c.Run)
	proof, command, _, err := s.stoppedWorkSource(t.Context(), m, b)
	if err != nil {
		t.Fatal(err)
	}
	result, calls, err := s.stoppedWorkJournal(t.Context(), m, command)
	if err != nil {
		t.Fatal(err)
	}
	b.Sources = append([]WorkRecoverySource{{WorkUnit: "separate-work", Runs: []string{"separate-run"}}}, b.Sources...)
	identity := recoveryWorkBudgetIdentity(b, "separate-work")
	if _, err = s.db.Exec(`INSERT INTO studio_budget_accounts(identity,head,summary) SELECT ?,head,summary FROM studio_budget_accounts WHERE head=?`, identity, c.Run); err != nil {
		t.Fatal(err)
	}
	if err = s.sealStoppedWork(t.Context(), m, proof, result, calls, b); err == nil {
		t.Fatal("split ancestry sealed")
	}
	var consumed, evidence int
	if err = s.db.QueryRow(`SELECT (SELECT count(*) FROM studio_tool_consumptions WHERE run_id=?),(SELECT count(*) FROM studio_run_evidence WHERE run_id=? AND reference='tool_interrupted')`, c.Run, c.Run).Scan(&consumed, &evidence); err != nil {
		t.Fatal(err)
	}
	if consumed != 0 || evidence != 0 {
		t.Fatal("failed accounting committed consumption", consumed, evidence)
	}
	assertStoppedLoopWait(t, s, c.Run)
}

func TestStoppedWorkSealPreservesReceiptBudgetAndSuffix(t *testing.T) {
	for _, state := range []string{"waiting", "executing"} {
		t.Run(state, func(t *testing.T) {
			s, c, wire, b := stoppedWorkFixture(t)
			if _, err := s.db.Exec(`UPDATE studio_loops SET state=? WHERE run_id=?`, state, c.Run); err != nil {
				t.Fatal(err)
			}
			m, err := s.Manifest(t.Context(), c.Lane, c.Run)
			if err != nil {
				t.Fatal(err)
			}
			proof, command, terminal, err := s.stoppedWorkSource(t.Context(), m, b)
			if err != nil || terminal {
				t.Fatal("source", terminal, err)
			}
			result, calls, err := s.stoppedWorkJournal(t.Context(), m, command)
			if err != nil {
				t.Fatal("journal", err)
			}
			var before, after []byte
			if err = s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, c.Run).Scan(&before); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err = s.sealStoppedWork(t.Context(), m, proof, result, calls, b); err != nil {
					t.Fatal("seal", err)
				}
			}
			if err = s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, c.Run).Scan(&after); err != nil || string(before) != string(after) {
				t.Fatal("budget changed", err)
			}
			assertStoppedSealHistory(t, s, c, m, wire)
		})
	}
}

func TestStoppedWorkSealRejectsChangedOriginalEvidence(t *testing.T) {
	for _, change := range []string{"cursor", "owner", "receipt"} {
		t.Run(change, func(t *testing.T) {
			s, c, _, b := stoppedWorkFixture(t)
			m, _ := s.Manifest(t.Context(), c.Lane, c.Run)
			proof, command, _, err := s.stoppedWorkSource(t.Context(), m, b)
			if err != nil {
				t.Fatal(err)
			}
			result, calls, err := s.stoppedWorkJournal(t.Context(), m, command)
			if err != nil {
				t.Fatal(err)
			}
			switch change {
			case "cursor":
				_, err = s.db.Exec(`UPDATE studio_loops SET cursor=cursor+1 WHERE run_id=?`, c.Run)
			case "owner":
				_, err = s.db.Exec(`UPDATE studio_loops SET owner=json_set(owner,'$.ClaimToken','changed') WHERE run_id=?`, c.Run)
			case "receipt":
				_, err = s.db.Exec(`UPDATE studio_process_calls SET receipt=json_set(receipt,'$.DrainComplete',json('false')) WHERE run_id=?`, c.Run)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err = s.sealStoppedWork(t.Context(), m, proof, result, calls, b); err == nil {
				t.Fatal("changed evidence accepted")
			}
			var consumed int
			if err = s.db.QueryRow(`SELECT count(*) FROM studio_tool_consumptions WHERE run_id=?`, c.Run).Scan(&consumed); err != nil || consumed != 0 {
				t.Fatal("failed CAS wrote consumption", consumed, err)
			}
		})
	}
}

func assertStoppedSealHistory(t *testing.T, s *Store, c LoopCommand, m RunManifest, wire *stoppedProcessWire) {
	sealed, err := s.workSessionResult(t.Context(), m)
	if err != nil || len(sealed.Dispatches) != 1 || len(sealed.Calls) != 1 || sealed.Stopped == nil {
		t.Fatal("sealed history", sealed, err)
	}
	_, _, response, err := s.invocationTurnEvidence(t.Context(), c.Lane, c.Run, sealed.Dispatches[0])
	if err != nil {
		t.Fatal(err)
	}
	history, err := s.privateReplayOwned(t.Context(), c.Run, sealed.Dispatches[0], response)
	if err != nil {
		t.Fatal("suffix", err)
	}
	raw, _ := json.Marshal(history)
	if !strings.Contains(string(raw), "tool_interrupted") {
		t.Fatal("lost interruption", string(raw))
	}
	wire.nextBody = string(raw)
	assertStoppedProcessConsumption(t, s, c, wire)
	if wire.calls != 1 {
		t.Fatal("model redispatched", wire.calls)
	}

}
