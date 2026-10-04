package studio

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

func TestWorkRecoveryUnavailableExecutionRetainsAccountAndFreshProgress(t *testing.T) {
	s, c, old, prior := admittedProgressFixture(t)
	raw := retainUnavailableExecution(t, s, old)
	before := recoveryOriginalEvidence(t, s, old.ID)
	if _, err := s.WorkExecutionManifest(t.Context(), c.Origin.WorkExecution.Project, old.Admission.Origin.WorkExecution.RunID); !errors.Is(err, ErrConflict) {
		t.Fatal("unavailable execution became executable", err)
	}
	evidence, err := s.QueryWorkRecovery(t.Context(), *c.Origin.WorkExecution.FreshRecovery)
	if err != nil || !evidence.FreshEligible || !evidence.AccountingObserved || evidence.Continuation != nil {
		t.Fatal("authenticated accounting requires old executable packet", evidence, err)
	}
	fresh, err := s.AdmitFreshWork(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	command := LoopCommand{Run: fresh.ID, Lane: fresh.Admission.Lane}
	result, started, err := s.beginLoop(t.Context(), command)
	if err != nil || !started {
		t.Fatal(started, err)
	}
	assertFreshRecoveryAccounting(t, result, prior)
	result = recordAndReplayFreshRecoveryProgress(t, s, c, fresh, result)
	var after []byte
	if err = s.db.QueryRow(`SELECT admission FROM studio_runs WHERE run_id=?`, old.ID).Scan(&after); err != nil || !bytes.Equal(after, raw) {
		t.Fatal("recovery rewrote original admission", err)
	}
	if !reflect.DeepEqual(before, recoveryOriginalEvidence(t, s, old.ID)) {
		t.Fatal("recovery changed original binding or terminal evidence")
	}
	assertAdmittedProgressContinuation(t, s, c, fresh, result)
}

func assertFreshRecoveryAccounting(t *testing.T, result, prior LoopResult) {
	t.Helper()
	if result.Budget.Identity != prior.Budget.Identity || result.Budget.InputTokens != 123 || !reflect.DeepEqual(result.Budget.InvocationMeters, prior.Budget.InvocationMeters) {
		t.Fatal("fresh lost cumulative account", result.Budget)
	}
	if result.Budget.CheckpointRun != "" || result.Budget.Checkpoint != (ProgressCheckpoint{}) || result.Budget.RemainingWork != "execute admitted WorkExecution" {
		t.Fatal("fresh inherited old work", result.Budget)
	}
}

func recordAndReplayFreshRecoveryProgress(t *testing.T, s *Store, c AdmissionCommand, fresh RunManifest, result LoopResult) LoopResult {
	t.Helper()
	command := LoopCommand{Run: fresh.ID, Lane: fresh.Admission.Lane}
	replay, err := s.AdmitFreshWork(t.Context(), c)
	if err != nil || !reflect.DeepEqual(replay, fresh) {
		t.Fatal("fresh admission replay changed", err)
	}
	result.Run, result.ManifestDigest, result.Outcome = fresh.ID, fresh.Digest, "parked"
	result.Progress = ProgressCheckpoint{Step: 2, Report: "new work reached validation"}
	result.Budget.Checkpoint, result.Budget.CheckpointRun = result.Progress, fresh.ID
	result.Budget.RemainingWork = "validate new work"
	if err = s.recordBudget(t.Context(), fresh.ID, *result.Budget); err != nil {
		t.Fatal(err)
	}
	if err = s.saveLoop(t.Context(), &result); err != nil {
		t.Fatal(err)
	}
	saved, started, err := s.beginLoop(t.Context(), command)
	if err != nil || started || saved.Budget.Checkpoint != result.Progress || saved.Budget.RemainingWork != result.Budget.RemainingWork {
		t.Fatal("same Start erased new progress", saved, started, err)
	}
	return result
}

func TestWorkRecoveryUnavailableExecutionRejectsUnsafeSources(t *testing.T) {
	for _, damage := range []string{"tamper", "missing-binding", "wrong-owner-execution", "wrong-owner-scope", "cross-task", "omitted-run", "unknown-effect", "unknown-meter", "pending-dispatch", "orphan-account", "missing-account"} {
		t.Run(damage, func(t *testing.T) {
			s, c, old, terminal := admittedProgressFixture(t)
			raw := retainUnavailableExecution(t, s, old)
			terminal.ManifestDigest = sha256.Sum256(raw)
			var err error
			switch damage {
			case "tamper":
				if _, err = s.db.Exec(`DROP TRIGGER studio_runs_no_update`); err != nil {
					t.Fatal(err)
				}
				_, err = s.db.Exec(`UPDATE studio_runs SET admission=? WHERE run_id=?`, append(raw, ' '), old.ID)
			case "missing-binding":
				_, err = s.db.Exec(`DELETE FROM studio_execution_summaries WHERE run_id=?`, old.ID)
			case "wrong-owner-execution":
				if _, err = s.db.Exec(`DROP TRIGGER studio_runs_no_update`); err != nil {
					t.Fatal(err)
				}
				_, err = s.db.Exec(`UPDATE studio_runs SET work_execution='other-run' WHERE run_id=?`, old.ID)
			case "wrong-owner-scope":
				_, err = s.db.Exec(`UPDATE studio_execution_summaries SET binding=json_set(binding,'$.Task','other-task') WHERE run_id=?`, old.ID)
			default:
				err = damageRecoverySource(s, c, old, terminal, damage)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.AdmitFreshWork(t.Context(), c); !errors.Is(err, ErrConflict) {
				t.Fatal("unsafe source accepted", err)
			}
			evidence, err := s.QueryWorkRecovery(t.Context(), *c.Origin.WorkExecution.FreshRecovery)
			if err == nil && evidence.FreshEligible {
				t.Fatal("unsafe source eligible", evidence)
			}
		})
	}
}

func TestUnavailableExecutionNativeHistoryKeepsFreshEligibility(t *testing.T) {
	for _, history := range []string{"unfinished", "native-effect"} {
		t.Run(history, func(t *testing.T) {
			s, c, old, terminal := admittedProgressFixture(t)
			retainUnavailableExecution(t, s, old)
			if err := damageRecoverySource(s, c, old, terminal, history); err != nil {
				t.Fatal(err)
			}
			before := recoveryOriginalEvidence(t, s, old.ID)
			evidence, err := s.QueryWorkRecovery(t.Context(), *c.Origin.WorkExecution.FreshRecovery)
			if err != nil || !evidence.FreshEligible || evidence.Continuation != nil {
				t.Fatal("history became execution authority or hid fresh eligibility", evidence, err)
			}
			if _, err := s.AdmitFreshWork(t.Context(), c); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, recoveryOriginalEvidence(t, s, old.ID)) {
				t.Fatal("fresh admission changed original history")
			}
		})
	}
}

// This builds retained historical evidence before recovery: the stored execution
// packet is unavailable to the current strict reader, while its owner digest and
// terminal receipt still authenticate the exact original bytes.
func retainUnavailableExecution(t *testing.T, s *Store, m RunManifest) []byte {
	t.Helper()
	// Only this disposable fixture is populated with retained historical bytes.
	if _, err := s.db.Exec(`DROP TRIGGER studio_runs_no_update`); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err := s.db.QueryRow(`SELECT admission FROM studio_runs WHERE run_id=?`, m.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var admission map[string]json.RawMessage
	if err := json.Unmarshal(raw, &admission); err != nil {
		t.Fatal(err)
	}
	admission["Review"] = json.RawMessage(`{"RetiredExecutionPacket":{"source":"preserved"}}`)
	raw, err := json.Marshal(admission)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(raw)
	if _, err = s.db.Exec(`UPDATE studio_runs SET admission=? WHERE run_id=?`, raw, m.ID); err != nil {
		t.Fatal(err)
	}
	var bindingRaw []byte
	if err = s.db.QueryRow(`SELECT binding FROM studio_execution_summaries WHERE run_id=?`, m.ID).Scan(&bindingRaw); err != nil {
		t.Fatal(err)
	}
	var binding ExecutionRun
	if err = json.Unmarshal(bindingRaw, &binding); err != nil {
		t.Fatal(err)
	}
	binding.ManifestDigest = digest
	bindingRaw, _ = json.Marshal(binding)
	if _, err = s.db.Exec(`UPDATE studio_execution_summaries SET binding=? WHERE run_id=?`, bindingRaw, m.ID); err != nil {
		t.Fatal(err)
	}
	var resultRaw []byte
	if err = s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, m.ID).Scan(&resultRaw); err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if len(resultRaw) != 0 {
		var result LoopResult
		if err = json.Unmarshal(resultRaw, &result); err != nil {
			t.Fatal(err)
		}
		result.ManifestDigest = digest
		resultRaw, _ = json.Marshal(result)
		if _, err = s.db.Exec(`UPDATE studio_loops SET result=? WHERE run_id=?`, resultRaw, m.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.db.Exec(`CREATE TRIGGER studio_runs_no_update BEFORE UPDATE ON studio_runs BEGIN SELECT RAISE(ABORT,'immutable admission'); END`); err != nil {
		t.Fatal(err)
	}
	return raw
}

func recoveryOriginalEvidence(t *testing.T, s *Store, run AgentRunID) [2][]byte {
	t.Helper()
	var result [2][]byte
	if err := s.db.QueryRow(`SELECT s.binding,l.result FROM studio_execution_summaries s JOIN studio_loops l ON l.run_id=s.run_id WHERE s.run_id=?`, run).Scan(&result[0], &result[1]); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestWorkRecoveryUnavailableUnstartedExecutionAuthenticatesAdmission(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "unstarted.sqlite"))
	initial := manifestFixture(t, s)
	old, err := admitSessionFixture(s, t.Context(), initial)
	if err != nil {
		t.Fatal(err)
	}
	retainUnavailableExecution(t, s, old)
	c := recoveryCommand(t, old, initial.Crew)
	evidence, err := s.QueryWorkRecovery(t.Context(), *c.Origin.WorkExecution.FreshRecovery)
	if err != nil || !evidence.FreshEligible || evidence.AccountingObserved || evidence.Continuation != nil {
		t.Fatal(evidence, err)
	}
	fresh, err := s.AdmitFreshWork(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	result, started, err := s.beginLoop(t.Context(), LoopCommand{Run: fresh.ID, Lane: fresh.Admission.Lane})
	if err != nil || !started || result.Budget.InputTokens != 0 {
		t.Fatal(result, started, err)
	}
	if _, err = s.db.Exec(`DELETE FROM studio_execution_summaries WHERE run_id=?`, old.ID); err != nil {
		t.Fatal(err)
	}
	evidence, err = s.QueryWorkRecovery(t.Context(), *c.Origin.WorkExecution.FreshRecovery)
	if err == nil && evidence.FreshEligible {
		t.Fatal("missing identity became absent execution", evidence)
	}
}

func TestWorkRecoveryRetainedLaneReadFailureDoesNotAllowFresh(t *testing.T) {
	s, c, old, _ := admittedProgressFixture(t)
	if _, err := s.WorkExecutionManifest(t.Context(), c.Origin.WorkExecution.Project, old.Admission.Origin.WorkExecution.RunID); err != nil {
		t.Fatal(err)
	}
	// Break only this disposable fixture's Lane reader after authentic admission.
	if _, err := s.db.Exec(`ALTER TABLE studio_lanes RENAME COLUMN agent TO unavailable_agent`); err != nil {
		t.Fatal(err)
	}
	evidence, err := s.QueryWorkRecovery(t.Context(), *c.Origin.WorkExecution.FreshRecovery)
	if err == nil || evidence.FreshEligible {
		t.Fatal("Lane storage failure became fresh eligibility", evidence, err)
	}
	if errors.Is(err, ErrConflict) || errors.Is(err, sql.ErrNoRows) {
		t.Fatal("Lane storage failure lost operational provenance", err)
	}
}

func TestWorkRecoveryMissingRetainedLaneIsNotMissingAdmission(t *testing.T) {
	s, c, old, _ := admittedProgressFixture(t)
	// Keep the original admission and binding while removing its exact Lane match.
	if _, err := s.db.Exec(`DROP TRIGGER studio_lanes_no_update; UPDATE studio_lanes SET agent='unrelated-agent' WHERE id=?`, old.Admission.Lane.ID); err != nil {
		t.Fatal(err)
	}
	_, err := s.WorkExecutionManifest(t.Context(), c.Origin.WorkExecution.Project, old.Admission.Origin.WorkExecution.RunID)
	if !errors.Is(err, ErrConflict) || errors.Is(err, sql.ErrNoRows) {
		t.Fatal("retained Lane absence became absent admission", err)
	}
	evidence, err := s.QueryWorkRecovery(t.Context(), *c.Origin.WorkExecution.FreshRecovery)
	if err != nil || !evidence.FreshEligible || !evidence.AccountingObserved || evidence.Continuation != nil {
		t.Fatal("missing exact Lane lost authenticated account", evidence, err)
	}
}
