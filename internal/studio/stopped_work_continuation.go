package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
)

// These are original owner observations, not a fresh execution grant. Flow must
// authenticate its current Start and exact local releases before calling apply.
type StoppedWorkEvidence struct {
	Run            AgentRunID
	ManifestDigest [32]byte
	Owner          CallExecutionClaim
	Cursor         int64
	Processes      []StoppedProcessEvidence
}

type StoppedProcessEvidence struct {
	Call          string
	ReceiptDigest [32]byte
}

// ReconcileStoppedWork consumes only already durable results and seals the old
// loop. It cannot dispatch a model, pending sibling Tool, or physical effect.
func (s *Store) ReconcileStoppedWork(ctx context.Context, b WorkRecoveryBinding, guard func(context.Context, StoppedWorkEvidence, func() error) error) (WorkRecoveryEvidence, error) {
	if guard == nil || validateWorkRecoveryBinding(b) != nil {
		return WorkRecoveryEvidence{}, ErrConflict
	}
	m, err := s.WorkExecutionManifest(ctx, b.Project, b.SourceRun)
	if err != nil {
		return WorkRecoveryEvidence{}, err
	}
	proof, command, terminal, err := s.stoppedWorkSource(ctx, m, b)
	if err != nil {
		return WorkRecoveryEvidence{}, fmt.Errorf("stopped source: %w", err)
	}
	err = guard(ctx, proof, func() error {
		if terminal {
			return nil
		}
		result, calls, err := s.stoppedWorkJournal(ctx, m, command)
		if err != nil {
			return fmt.Errorf("stopped journal: %w", err)
		}
		if err := s.sealStoppedWork(ctx, m, proof, result, calls, b); err != nil {
			return fmt.Errorf("stopped seal: %w", err)
		}
		return nil
	})
	if err != nil {
		return WorkRecoveryEvidence{}, err
	}
	out, found, err := s.stoppedWorkRecovery(ctx, b)
	if !found && err == nil {
		err = ErrConflict
	}
	if err != nil {
		return out, fmt.Errorf("stopped readback: %w", err)
	}
	return out, err
}

func (s *Store) stoppedWorkSource(ctx context.Context, m RunManifest, b WorkRecoveryBinding) (proof StoppedWorkEvidence, command LoopCommand, terminal bool, err error) {
	q := m.Admission.Origin.WorkExecution
	if q == nil || q.Project != b.Project || q.Goal != b.Goal || q.Task != b.Task || q.WorkUnit != b.SourceWorkUnit || q.RunID != b.SourceRun {
		return proof, command, false, ErrConflict
	}
	proof.Run, proof.ManifestDigest = m.ID, m.Digest
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var owner, request, raw, digest []byte
		var state, checkpoint string
		if err := tx.QueryRowContext(ctx, `SELECT owner,cursor,request,result,state,checkpoint,checkpoint_digest FROM studio_loops WHERE run_id=?`, m.ID).Scan(&owner, &proof.Cursor, &request, &raw, &state, &checkpoint, &digest); err != nil {
			return err
		}
		if json.Unmarshal(owner, &proof.Owner) != nil || json.Unmarshal(request, &command) != nil || proof.Owner != originExecutionClaim(q) || command.Run != m.ID || command.Lane != m.Admission.Lane {
			return ErrConflict
		}
		if len(raw) != 0 {
			var result LoopResult
			if json.Unmarshal(raw, &result) != nil || result.Stopped == nil {
				return ErrConflict
			}
			terminal = true
			proof = *result.Stopped
			return validateStoppedWorkResult(ctx, tx, m, result)
		}
		if state != "executing" && state != "waiting" {
			return ErrConflict
		}
		if err := validateLoopCheckpoint(ctx, tx, m.ID, checkpoint, digest); err != nil {
			return err
		}
		var err error
		proof.Processes, err = stoppedProcessEvidenceTx(ctx, tx, m.ID)
		return err
	})
	return
}

func stoppedProcessEvidenceTx(ctx context.Context, tx *sql.Tx, run AgentRunID) ([]StoppedProcessEvidence, error) {
	var out []StoppedProcessEvidence
	for cursor := ""; ; {
		effects, err := toolEffectsTx(ctx, tx, run, cursor, 100)
		if err != nil {
			return nil, err
		}
		for _, effect := range effects {
			if effect.Status != ToolEffectUnknown {
				continue
			}
			if effect.Kind != "process" || !effect.LocalWriterEnded {
				return nil, ErrConflict
			}
			var raw []byte
			if err := tx.QueryRowContext(ctx, `SELECT receipt FROM studio_process_calls WHERE run_id=? AND call_id=?`, run, effect.Call).Scan(&raw); err != nil {
				return nil, err
			}
			var receipt processReceipt
			if json.Unmarshal(raw, &receipt) != nil || !receipt.DrainComplete || sha256.Sum256(raw) != effect.ReceiptDigest {
				return nil, ErrConflict
			}
			out = append(out, StoppedProcessEvidence{effect.Call, effect.ReceiptDigest})
		}
		if len(effects) < 100 {
			break
		}
		cursor = effects[len(effects)-1].Dispatch
	}
	if len(out) == 0 {
		return nil, ErrConflict
	}
	return out, nil
}

func (s *Store) sealStoppedWork(ctx context.Context, m RunManifest, proof StoppedWorkEvidence, result LoopResult, calls []ToolCall, b WorkRecoveryBinding) error {
	var publication runLogCommit
	return s.transactionAfterCommit(ctx, func(tx *sql.Tx) error {
		sealed, err := stoppedSealCurrentTx(ctx, tx, m, proof)
		if err != nil {
			return err
		}
		if sealed {
			return validateStoppedRecoveryAccountTx(ctx, tx, b, m)
		}
		owner := canonicalLoopOwner(&proof.Owner)
		current, err := stoppedProcessEvidenceTx(ctx, tx, m.ID)
		if err != nil || !reflect.DeepEqual(current, proof.Processes) {
			return ErrConflict
		}
		budget, err := loadRunBudget(ctx, tx, m.ID)
		if err != nil || !runBudgetSettled(budget) {
			return ErrConflict
		}
		if err = stoppedWorkAccountTx(ctx, tx, m, budget); err != nil {
			return err
		}
		if err = consumeStoppedCallsTx(ctx, tx, calls, &publication); err != nil {
			return err
		}
		result.Stopped, result.Budget, result.Progress = &proof, &budget, budget.Checkpoint
		if err = validateStoppedWorkResult(ctx, tx, m, result); err != nil {
			return err
		}
		raw, err := json.Marshal(result)
		if err != nil {
			return err
		}
		updated, err := tx.ExecContext(ctx, `UPDATE studio_loops SET result=?,state='terminal',phase='terminal' WHERE run_id=? AND result IS NULL AND cursor=? AND owner=?`, raw, m.ID, proof.Cursor, owner)
		if err != nil {
			return err
		}
		n, err := updated.RowsAffected()
		if err != nil || n != 1 {
			return ErrConflict
		}
		if err = validateStoppedRecoveryAccountTx(ctx, tx, b, m); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE studio_lane_messages SET state='rejected',reason='run_closed' WHERE run_id=? AND state='waiting'`, m.ID)
		return err
	}, func() { publication.publishLocked(s) })
}

func validateStoppedRecoveryAccountTx(ctx context.Context, tx *sql.Tx, b WorkRecoveryBinding, m RunManifest) error {
	_, _, err := readWorkRecoveryAccount(ctx, tx, b, &m)
	return err
}

func stoppedWorkAccountTx(ctx context.Context, tx *sql.Tx, m RunManifest, budget BudgetSummary) error {
	var head AgentRunID
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT head,summary FROM studio_budget_accounts WHERE identity=?`, budget.Identity).Scan(&head, &raw); err != nil {
		return err
	}
	var account BudgetSummary
	if head != m.ID || json.Unmarshal(raw, &account) != nil || !reflect.DeepEqual(account, budget) || validateBudgetLineage(budget) != nil {
		return ErrConflict
	}
	var pending int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_http_intents i LEFT JOIN studio_http_responses r ON r.dispatch=i.dispatch AND r.kind='response' WHERE json_extract(i.owner,'$.Studio.AgentRun')=? AND `+unresolvedCallIntentPredicate, m.ID).Scan(&pending); err != nil {
		return err
	}
	if pending != 0 {
		return ErrConflict
	}
	return nil
}

func validateStoppedWorkResult(ctx context.Context, tx *sql.Tx, m RunManifest, r LoopResult) error {
	if !validStoppedResultBinding(m, r) {
		return ErrConflict
	}
	if m.Admission.Origin.WorkExecution == nil || r.Stopped.Owner != originExecutionClaim(m.Admission.Origin.WorkExecution) {
		return ErrConflict
	}
	var owner []byte
	var cursor int64
	if err := tx.QueryRowContext(ctx, `SELECT owner,cursor FROM studio_loops WHERE run_id=?`, m.ID).Scan(&owner, &cursor); err != nil {
		return err
	}
	if cursor != r.Stopped.Cursor || string(owner) != string(canonicalLoopOwner(&r.Stopped.Owner)) {
		return ErrConflict
	}
	effects, err := stoppedProcessEvidenceTx(ctx, tx, m.ID)
	if err != nil || !reflect.DeepEqual(effects, r.Stopped.Processes) {
		return ErrConflict
	}
	for _, effect := range effects {
		if err := validateStoppedConsumptionTx(ctx, tx, m.ID, effect); err != nil {
			return err
		}
	}
	return nil
}

func validStoppedResultBinding(m RunManifest, r LoopResult) bool {
	return r.Stopped != nil && r.Stopped.Run == m.ID && r.Stopped.ManifestDigest == m.Digest && r.Run == m.ID && r.ManifestDigest == m.Digest && r.Outcome == "waiting" && r.Output == nil && r.Budget != nil && runBudgetSettled(*r.Budget)
}

func validateStoppedConsumptionTx(ctx context.Context, tx *sql.Tx, run AgentRunID, effect StoppedProcessEvidence) error {
	var invocation string
	if err := tx.QueryRowContext(ctx, `SELECT json_extract(receipt,'$.Invocation') FROM studio_process_calls WHERE run_id=? AND call_id=?`, run, effect.Call).Scan(&invocation); err != nil {
		return err
	}
	consumed, err := toolConsumptionTx(ctx, tx, run, invocation, effect.Call)
	if err != nil {
		return err
	}
	var digest []byte
	if err = tx.QueryRowContext(ctx, `SELECT receipt_digest FROM studio_tool_consumptions WHERE run_id=? AND call_id=?`, run, effect.Call).Scan(&digest); err != nil {
		return err
	}
	if string(digest) != string(effect.ReceiptDigest[:]) || consumed.Response == "" {
		return ErrConflict
	}
	return nil
}

func consumeStoppedCallsTx(ctx context.Context, tx *sql.Tx, calls []ToolCall, publication *runLogCommit) error {
	for _, call := range calls {
		prepared, err := prepareRunLogUpdate(call.Run, call.dispatch, publicRunLogUpdate("call/"+call.ID+"/interrupted", call.Invocation, "call", call.ID, "call_receipt", call.Tool, string(ToolEffectUnknown)))
		if err != nil {
			return err
		}
		if _, err = consumeInterruptedToolTx(ctx, tx, call, call.dispatch, prepared, publication); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) stoppedWorkRecovery(ctx context.Context, b WorkRecoveryBinding) (out WorkRecoveryEvidence, found bool, err error) {
	m, err := s.WorkExecutionManifest(ctx, b.Project, b.SourceRun)
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrConflict) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	var result LoopResult
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT result FROM studio_loops WHERE run_id=?`, m.ID).Scan(&raw); err != nil {
			return err
		}
		if len(raw) == 0 {
			return nil
		}
		if json.Unmarshal(raw, &result) != nil {
			return ErrConflict
		}
		found = result.Stopped != nil
		if !found {
			return nil
		}
		if err := validateStoppedWorkResult(ctx, tx, m, result); err != nil {
			return err
		}
		_, _, err := readWorkRecoveryAccount(ctx, tx, b, &m)
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err != nil || !found {
		return out, found, err
	}
	q := m.Admission.Origin.WorkExecution
	if q == nil || q.Goal != b.Goal || q.Task != b.Task || q.WorkUnit != b.SourceWorkUnit {
		return out, true, ErrConflict
	}
	if _, err = s.recoverableWorkSessionWorkspace(ctx, m); err != nil {
		return out, true, err
	}
	out.Stopped, out.Continuation, out.Budget, out.AccountingObserved = result.Stopped, &m, &result.Budget.Limits, true
	return out, true, nil
}

func stoppedSealCurrentTx(ctx context.Context, tx *sql.Tx, m RunManifest, proof StoppedWorkEvidence) (bool, error) {
	var owner, raw []byte
	var cursor int64
	if err := tx.QueryRowContext(ctx, `SELECT owner,cursor,result FROM studio_loops WHERE run_id=?`, m.ID).Scan(&owner, &cursor, &raw); err != nil {
		return false, err
	}
	if cursor != proof.Cursor || string(owner) != string(canonicalLoopOwner(&proof.Owner)) {
		return false, ErrConflict
	}
	if len(raw) == 0 {
		return false, nil
	}
	var old LoopResult
	if json.Unmarshal(raw, &old) != nil || !reflect.DeepEqual(old.Stopped, &proof) {
		return false, ErrConflict
	}
	return true, validateStoppedWorkResult(ctx, tx, m, old)
}
