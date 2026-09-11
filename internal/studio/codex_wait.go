package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

var ErrRunWaiting = errors.New("same Run awaits account capacity or effect settlement")

type codexWaitSnapshot struct {
	Owner   CallExecutionClaim
	Command LoopCommand
	Input   InvocationRequest
	Result  LoopResult
}

func (s *Store) isCallWait(ctx context.Context, c LoopCommand, dispatch string, cause error) bool {
	if errors.Is(cause, ErrAccountUnavailable) {
		return true
	}
	if dispatch == "" {
		return false
	}
	evidence, err := s.DispatchEvidence(ctx, c.Lane, c.Run, dispatch)
	return err == nil && quotaDispatch(evidence)
}
func quotaDispatch(e DispatchEvidence) bool {
	if e.OAuth == nil {
		return false
	}
	if e.Status == 429 {
		return true
	}
	h := e.OAuth.HTTPError
	return h != nil && (h.Code == "insufficient_quota" || h.Code == "rate_limit_exceeded")
}

// Waiting is not a terminal result. The last protected request and canonical
// receipts stay attached to the same budget head; no caller can replace them.
func (s *Store) saveCodexWait(ctx context.Context, c LoopCommand, input InvocationRequest, r *LoopResult, cause error) error {
	if c.Claim == nil {
		return ErrConflict
	}
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	r.Outcome, r.WaitReasons = "quota_wait", selectionFailureReasons(cause)
	if len(r.WaitReasons) == 0 {
		r.WaitReasons = []string{"quota_effect_reconciliation_required"}
	}
	if err := s.waitBudgetCheckpoint(persist, c.Run, r, true); err != nil {
		return err
	}
	snapshot := codexWaitSnapshot{Command: c, Input: input, Result: *r}
	if c.Claim != nil {
		snapshot.Owner = *c.Claim
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	if err := s.transaction(persist, func(tx *sql.Tx) error {
		var result []byte
		if err := tx.QueryRowContext(persist, `SELECT result FROM studio_loops WHERE run_id=?`, c.Run).Scan(&result); err != nil {
			return err
		}
		if len(result) != 0 {
			return ErrConflict
		}
		resultWrite, err := tx.ExecContext(persist, `INSERT INTO studio_codex_waits VALUES(?,'waiting',?) ON CONFLICT(run_id) DO UPDATE SET state='waiting',snapshot=excluded.snapshot WHERE studio_codex_waits.state='executing'`, c.Run, raw)
		if err != nil {
			return err
		}
		n, err := resultWrite.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrConflict
		}
		invocation := fmt.Sprintf("%s-inv-%d", c.Run, r.InvocationOrdinal)
		digest := sha256.Sum256(raw)
		_, err = appendEvidenceTx(persist, tx, EvidenceCommand{Run: c.Run, Command: fmt.Sprintf("runtime-wait/%s/%x", invocation, digest), Kind: "runtime_wait", Invocation: invocation, Reference: "quota_wait", Digest: digest})
		return err
	}); err != nil {
		return err
	}
	return ErrRunWaiting
}

// Only a saved waiting boundary is resumable. Missing records, executing owners,
// terminal loops and unresolved meters/intents remain closed across reopen.
func (e *AgentExecutor) resumeCodexWait(ctx context.Context, c LoopCommand, http *CodexExecutor, m RunManifest) (r LoopResult, found bool, err error) {
	saved, raw, found, err := e.store.acquireCodexWait(ctx, c)
	if err != nil || !found {
		return saved.Result, found, err
	}
	r = saved.Result
	if err := e.settleWaitingResponses(ctx, c, http); err != nil {
		return r, true, err
	}
	if err := e.store.recoverWaitingPreparation(ctx, c, &saved); err != nil {
		return r, true, err
	}
	r.ContextView = saved.Result.ContextView
	if err = e.store.refreshWaitingBudget(ctx, c, &r); err != nil {
		if errors.Is(err, ErrRunWaiting) {
			err = errors.Join(err, e.store.releaseCodexWait(ctx, c.Run, raw))
		}
		return r, true, err
	}
	if r.Outcome == "budget_exhausted" {
		return r, true, e.finishNativeLoop(ctx, saved.Command, &r)
	}
	if saved.Input.Version == "" {
		r, err = e.executeCodexPrepared(ctx, saved.Command, m, http, r)
		return r, true, err
	}

	view, err := e.store.ContextHead(ctx, c.Lane, c.Run)
	if err != nil {
		return r, true, err
	}
	composer := &codexCallComposer{agent: e, http: http, command: c, view: view, recovering: true}
	composer.mappings, err = e.store.waitingMappings(ctx, c, r.Dispatches)
	if err != nil {
		return r, true, err
	}
	r.Outcome, r.WaitReasons = "interrupted", nil
	r, err = e.executeNativeLoop(ctx, saved.Command, m, saved.Input, composer.dispatch, r, e.finishNativeLoop, composer.prepare)
	return r, true, err
}
func sameWaitingCommand(c, old LoopCommand) bool {
	c.NativeRequestDigest, old.NativeRequestDigest = "", ""
	a, _ := json.Marshal(c)
	b, _ := json.Marshal(old)
	return string(a) == string(b)
}
func (s *Store) refreshWaitingBudget(ctx context.Context, c LoopCommand, r *LoopResult) error {
	if err := s.waitBudgetCheckpoint(ctx, c.Run, r, false); err != nil {
		return err
	}
	stopped, err := s.nativeTurnAdmission(ctx, c, r)
	if errors.Is(err, ErrConflict) {
		return ErrRunWaiting
	}
	if err != nil || stopped {
		return err
	}
	return nil
}

// A waiting boundary moves the wall-clock baseline without resetting cumulative
// consumption. Repeated checks charge only time since the preceding checkpoint.
func (s *Store) waitBudgetCheckpoint(ctx context.Context, run AgentRunID, r *LoopResult, live bool) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT summary FROM studio_budget_accounts WHERE head=?`, run).Scan(&raw); err != nil {
			return err
		}
		var b BudgetSummary
		if err := json.Unmarshal(raw, &b); err != nil {
			return err
		}
		baseline := b
		if live && r.Budget != nil {
			baseline = *r.Budget
		}
		b.WallMilliseconds = max(b.WallMilliseconds, newLoopBudget(baseline).elapsed())
		b.StartedAt = time.Now().UTC()
		if err := saveBudget(ctx, tx, run, &b); err != nil {
			return err
		}
		r.Budget = &b
		return nil
	})
}
func (s *Store) waitingMappings(ctx context.Context, c LoopCommand, dispatches []string) ([]NativeCallMapping, error) {
	var mappings []NativeCallMapping
	for _, id := range dispatches {
		evidence, err := s.DispatchEvidence(ctx, c.Lane, c.Run, id)
		if err != nil {
			return nil, err
		}
		if evidence.OAuth == nil {
			return nil, ErrConflict
		}
		mappings = append(mappings, evidence.OAuth.Mappings...)
	}
	return mappings, nil
}

func (s *Store) releaseCodexWait(ctx context.Context, run AgentRunID, raw []byte) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE studio_codex_waits SET state='waiting' WHERE run_id=? AND state='executing' AND snapshot=? AND EXISTS(SELECT 1 FROM studio_loops WHERE run_id=? AND result IS NULL)`, run, raw, run)
		return err
	})
}

// Snapshot identity and owner transfer commit together before any recovery work.
func (s *Store) acquireCodexWait(ctx context.Context, c LoopCommand) (saved codexWaitSnapshot, raw []byte, found bool, err error) {
	var state string
	err = s.db.QueryRowContext(ctx, `SELECT w.state,w.snapshot FROM studio_codex_waits w JOIN studio_loops l ON l.run_id=w.run_id WHERE w.run_id=? AND l.result IS NULL`, c.Run).Scan(&state, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return saved, nil, false, nil
	}
	if err != nil {
		return saved, nil, false, err
	}
	found = true
	if err = json.Unmarshal(raw, &saved); err != nil {
		return
	}
	if !validWaitTakeover(c, saved, state) {
		return saved, nil, true, ErrConflict
	}
	oldRaw := raw
	saved.Owner = *c.Claim
	saved.Command.ProcessAuthority, saved.Command.Claim = c.ProcessAuthority, c.Claim
	raw, err = json.Marshal(saved)
	if err != nil {
		return
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE studio_codex_waits SET state='executing',snapshot=? WHERE run_id=? AND state=? AND snapshot=? AND EXISTS(SELECT 1 FROM studio_loops WHERE run_id=? AND result IS NULL)`, raw, c.Run, state, oldRaw, c.Run)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err == nil && n != 1 {
			return ErrConflict
		}
		return err
	})
	return
}
func validWaitTakeover(c LoopCommand, saved codexWaitSnapshot, state string) bool {
	if c.Claim == nil {
		return false
	}
	if saved.Owner.Epoch <= 0 || !validKey(saved.Owner.ClaimToken) || saved.Owner.Project != c.Claim.Project || saved.Owner.RunID != c.Claim.RunID {
		return false
	}
	if !sameWaitingCommand(c, saved.Command) {
		return false
	}
	switch state {
	case "waiting":
		return true
	case "executing":
		return c.Claim.Epoch > saved.Owner.Epoch
	default:
		return false
	}
}
