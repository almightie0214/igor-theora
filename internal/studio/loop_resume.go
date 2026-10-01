package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

func canonicalLoopOwner(owner *CallExecutionClaim) []byte { raw, _ := json.Marshal(owner); return raw }

func (s *Store) LoopCheckpoint(ctx context.Context, lane LaneRef, run AgentRunID) (raw []byte, err error) {
	err = s.loopTransaction(ctx, func(tx *sql.Tx) error {
		if err := checkRun(ctx, tx, lane, run); err != nil {
			return err
		}
		var receipt struct {
			Run               AgentRunID
			Cursor            int64
			Phase, Checkpoint string
			Digest            []byte
		}
		receipt.Run = run
		if err := tx.QueryRowContext(ctx, `SELECT cursor,phase,checkpoint,checkpoint_digest FROM studio_loops WHERE run_id=?`, run).Scan(&receipt.Cursor, &receipt.Phase, &receipt.Checkpoint, &receipt.Digest); err != nil {
			return err
		}
		var err error
		raw, err = json.Marshal(receipt)
		return err
	})
	return
}

func checkLoopFence(ctx context.Context, tx *sql.Tx, run AgentRunID, owner *CallExecutionClaim, cursors ...*int64) error {
	if owner == nil {
		return nil
	}
	var raw []byte
	var cursor int64
	if err := tx.QueryRowContext(ctx, `SELECT owner,cursor FROM studio_loops WHERE run_id=? AND result IS NULL AND state='executing'`, run).Scan(&raw, &cursor); err != nil {
		return err
	}
	if len(cursors) > 0 && cursors[0] != nil && cursor != *cursors[0] {
		return ErrConflict
	}
	if !bytes.Equal(raw, canonicalLoopOwner(owner)) {
		return ErrConflict
	}
	return nil
}

// Cursor records references to owner originals, not another transcript or meter.
// The state CAS excludes duplicate entries even under the same Flow token.
func (s *Store) acquireLoop(ctx context.Context, c LoopCommand) (found bool, err error) {
	var acquired int64
	err = s.loopTransaction(ctx, func(tx *sql.Tx) error {
		var request, result, owner []byte
		var state, checkpoint string
		var checkpointDigest []byte
		var cursor int64
		err := tx.QueryRowContext(ctx, `SELECT request,result,state,cursor,owner,checkpoint,checkpoint_digest FROM studio_loops WHERE run_id=?`, c.Run).Scan(&request, &result, &state, &cursor, &owner, &checkpoint, &checkpointDigest)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if len(result) != 0 {
			return nil
		}
		found = true
		if err := validateLoopCheckpoint(ctx, tx, c.Run, checkpoint, checkpointDigest); err != nil {
			return err
		}
		var old LoopCommand
		var claim CallExecutionClaim
		if json.Unmarshal(request, &old) != nil || json.Unmarshal(owner, &claim) != nil {
			return ErrConflict
		}
		if !validLoopTakeover(c, old, claim, state) {
			return ErrConflict
		}
		res, err := tx.ExecContext(ctx, `UPDATE studio_loops SET state='executing',owner=?,cursor=cursor+1 WHERE run_id=? AND cursor=? AND owner=? AND result IS NULL`, canonicalLoopOwner(c.Claim), c.Run, cursor, owner)
		if err != nil {
			return err
		}
		acquired = cursor + 1
		n, err := res.RowsAffected()
		if err == nil && n != 1 {
			return ErrConflict
		}
		return err
	})
	if err == nil && found && c.cursor != nil {
		*c.cursor = acquired
	}
	return
}

func (s *Store) recordLoopBoundary(ctx context.Context, c LoopCommand, r *LoopResult, phase string) (err error) {
	defer func() {
		if err == nil && c.cursor != nil {
			*c.cursor++
		}
	}()
	if c.Claim == nil {
		return nil
	}
	return s.loopTransaction(ctx, func(tx *sql.Tx) error {
		if err := checkLoopFence(ctx, tx, c.Run, c.Claim, c.cursor); err != nil {
			return err
		}
		var ref string
		var digest []byte
		if r.Progress.Step != 0 {
			raw, _ := json.Marshal(r.Progress)
			ref = fmt.Sprintf("progress/%s/%d", c.Run, r.Progress.Step)
			digest = responseDigest(raw)
		}
		if ref == "" {
			_, err := tx.ExecContext(ctx, `UPDATE studio_loops SET phase=?,cursor=cursor+1 WHERE run_id=?`, phase, c.Run)
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE studio_loops SET phase=?,cursor=cursor+1,checkpoint=?,checkpoint_digest=? WHERE run_id=?`, phase, ref, digest, c.Run)
		return err
	})
}

func (s *Store) suspendLoop(ctx context.Context, c LoopCommand, input InvocationRequest, r *LoopResult, cause error) error {
	var refusal *codexSelectionRefusal
	if errors.As(cause, &refusal) && refusal.command.Invocation == fmt.Sprintf("%s-inv-%d", c.Run, r.InvocationOrdinal) && ctx.Err() == nil {
		return s.stopUnsupportedSelection(ctx, c, input, r, refusal)
	}
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	r.Outcome, r.WaitReasons = "waiting", runtimeWaitReasons(cause)
	if len(r.WaitReasons) == 0 {
		r.WaitReasons = []string{runtimeInvestigationCode(cause)}
		var dispatchUnsettled *unsettledDispatchError
		if ctx.Err() == nil && !errors.Is(cause, context.Canceled) && !errors.Is(cause, context.DeadlineExceeded) && !errors.As(cause, &dispatchUnsettled) {
			r.Outcome, r.Output, r.OutputDigest = r.WaitReasons[0], nil, [32]byte{}
			if err := s.waitBudgetCheckpoint(persist, c.Run, r, true); err != nil {
				r.Outcome = "interrupted"
				return errors.Join(cause, err)
			}
			if err := s.saveLoop(persist, r); err != nil {
				r.Outcome = "interrupted"
				return errors.Join(cause, err)
			}
			return cause
		}
	}
	if err := s.waitBudgetCheckpoint(persist, c.Run, r, true); err != nil {
		return err
	}
	raw, _ := json.Marshal(r.WaitReasons)
	err := s.loopTransaction(persist, func(tx *sql.Tx) error {
		if err := checkLoopFence(persist, tx, c.Run, c.Claim, c.cursor); err != nil {
			return err
		}
		_, err := tx.ExecContext(persist, `UPDATE studio_loops SET state='waiting',reason=?,cursor=cursor+1 WHERE run_id=? AND result IS NULL`, raw, c.Run)
		if err != nil {
			return err
		}
		_, err = appendEvidenceTx(persist, tx, EvidenceCommand{Run: c.Run, Command: fmt.Sprintf("runtime-wait/%s/%d/%x", c.Run, r.InvocationOrdinal, sha256.Sum256(raw)), Kind: "runtime_wait", Reference: "loop:" + string(c.Run), Digest: sha256.Sum256(raw)})
		return err
	})
	if err != nil {
		return err
	}
	if c.cursor != nil {
		*c.cursor++
	}
	return ErrRunWaiting
}

func runtimeWaitReasons(cause error) []string {
	for _, reasons := range [][]string{selectionFailureReasons(cause), toolWaitReasons(cause), tokenWaitReasons(cause)} {
		if len(reasons) != 0 {
			return reasons
		}
	}
	return nil
}

func runtimeInvestigationCode(cause error) string {
	switch {
	case errors.Is(cause, ErrConflict):
		return "runtime_state_conflict"
	case errors.Is(cause, ErrUnavailable):
		return "runtime_capability_unavailable"
	case errors.Is(cause, sql.ErrNoRows):
		return "runtime_source_missing"
	default:
		return "execution_investigation_required"
	}
}

func (e *AgentExecutor) resumeLoop(ctx context.Context, c LoopCommand, http *CodexExecutor, m RunManifest) (r LoopResult, found bool, err error) {
	found, err = e.store.acquireLoop(ctx, c)
	if err != nil || !found {
		return
	}
	r.Run, r.ManifestDigest, r.owner, r.cursor = c.Run, m.Digest, c.Claim, c.cursor
	defer func() {
		if err != nil && !errors.Is(err, ErrRunWaiting) && !runtimeInvestigationOutcome(r.Outcome) {
			err = errors.Join(err, e.store.suspendLoop(ctx, c, InvocationRequest{}, &r, err))
		}
	}()
	if err = e.settleWaitingResponses(ctx, c, http); err != nil {
		return r, true, err
	}
	if err = e.store.waitBudgetCheckpoint(ctx, c.Run, &r, false); err != nil {
		return r, true, err
	}
	if err = e.store.refreshOwnerBriefing(ctx, &c, m); err != nil {
		return r, true, err
	}
	r, err = e.resumeCodexContext(ctx, c, http, m, r)
	return r, true, err
}

func (e *AgentExecutor) resumeCodexContext(ctx context.Context, c LoopCommand, http *CodexExecutor, m RunManifest, r LoopResult) (LoopResult, error) {
	view, err := e.store.replayLoopContext(ctx, c)
	if errors.Is(err, sql.ErrNoRows) {
		return e.executeCodexPrepared(ctx, c, m, http, r)
	}
	if err != nil {
		return r, err
	}
	if view.Rejected != nil {
		if view.Rejected.Selection {
			return e.CompleteContextPark(ctx, c.Lane, c.Run, view.ID)
		}
		if err = http.SettleContextPark(ctx, c.Lane, c.Run, view.ID); err != nil {
			return r, err
		}
		paged, pageErr := e.pageLatestContext(ctx, c)
		if pageErr == nil && paged.State == "ready" {
			view = paged
		} else if pageErr == nil || errors.Is(pageErr, ErrUnavailable) {
			return e.CompleteContextPark(ctx, c.Lane, c.Run, view.ID)
		} else {
			return r, pageErr
		}
	}
	if restored, turn, exists, restoreErr := e.store.restoreLoopCheckpoint(ctx, c, &r); restoreErr != nil {
		return r, restoreErr
	} else if exists {
		return e.resumeCheckpointLoop(ctx, c, http, m, restored, turn, r)
	}
	r.ContextView = view.ID
	composer := &codexCallComposer{agent: e, http: http, command: c, view: view, recovering: true, mappings: slices.Clone(view.Mappings)}
	return e.executeAgentLoop(ctx, c, m, *view.Invocation, composer.dispatch, r, e.finishAgentLoop, composer.prepare)
}

func (e *AgentExecutor) resumeCheckpointLoop(ctx context.Context, c LoopCommand, http *CodexExecutor, m RunManifest, view ContextView, turn InvocationTurn, r LoopResult) (LoopResult, error) {
	input := cloneInvocationRequest(*view.Invocation)
	finished, err := e.advanceInvocationInput(ctx, c, &input, turn, &r)
	if err != nil {
		return r, err
	}
	if finished {
		return r, e.finishAgentLoop(ctx, c, &r)
	}
	last, err := e.store.DispatchEvidence(ctx, c.Lane, c.Run, r.Dispatches[len(r.Dispatches)-1])
	if err != nil {
		return r, err
	}
	mappings := append(slices.Clone(view.Mappings), last.Invocation.Mappings...)
	composer := &codexCallComposer{agent: e, http: http, command: c, view: view, recovering: true, mappings: mappings}
	return e.executeAgentLoop(ctx, c, m, input, composer.dispatch, r, e.finishAgentLoop, composer.prepare)
}

func runtimeInvestigationOutcome(outcome string) bool {
	switch outcome {
	case "execution_investigation_required", "runtime_state_conflict", "runtime_capability_unavailable", "runtime_source_missing":
		return true
	default:
		return false
	}
}

func (s *Store) replayLoopContext(ctx context.Context, c LoopCommand) (v ContextView, err error) {
	err = s.loopTransaction(ctx, func(tx *sql.Tx) error {
		var id string
		if err := tx.QueryRowContext(ctx, `SELECT view_id FROM studio_context_heads WHERE run_id=?`, c.Run).Scan(&id); err != nil {
			return err
		}
		head, err := loadContextView(ctx, tx, c.Run, id)
		if err != nil {
			return err
		}
		if head.Rejected != nil {
			v = head
			return nil
		}
		if err := tx.QueryRowContext(ctx, `SELECT view_id FROM studio_context_views WHERE run_id=? ORDER BY rowid LIMIT 1`, c.Run).Scan(&id); err != nil {
			return err
		}
		v, err = loadContextView(ctx, tx, c.Run, id)
		if err == nil && (v.State != "ready" || v.Invocation == nil) {
			return ErrConflict
		}
		return err
	})
	return
}

func validateLoopCheckpoint(ctx context.Context, tx *sql.Tx, run AgentRunID, reference string, digest []byte) error {
	if reference == "" {
		if len(digest) != 0 {
			return ErrConflict
		}
		return nil
	}
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT checkpoint FROM studio_progress WHERE run_id=? AND ('progress/'||run_id||'/'||step)=?`, run, reference).Scan(&raw)
	if err != nil {
		return err
	}
	if !bytes.Equal(responseDigest(raw), digest) {
		return ErrConflict
	}
	return nil
}

func validLoopTakeover(c, old LoopCommand, claim CallExecutionClaim, state string) bool {
	if c.Claim == nil || !sameWaitingCommand(c, old) {
		return false
	}
	if claim.Project != c.Claim.Project || claim.RunID != c.Claim.RunID || c.Claim.Epoch < claim.Epoch {
		return false
	}
	return state != "executing" || claim != *c.Claim
}
