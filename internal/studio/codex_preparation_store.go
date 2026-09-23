package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// Pre-existing selections/context/intents belong to their original execution.
// A missing loop row never authorizes reuse of an existing execution.
func freshCodexPreparation(ctx context.Context, tx *sql.Tx, run AgentRunID) error {
	var count int
	err := tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM studio_selections WHERE run_id=?) + (SELECT count(*) FROM studio_http_intents WHERE run_id=?) + (SELECT count(*) FROM studio_context_heads WHERE run_id=?)`, run, run, run).Scan(&count)
	if err == nil && count != 0 {
		return ErrConflict
	}
	return err
}

func (s *Store) bindCodexLoop(ctx context.Context, c LoopCommand, v ContextView) (LoopCommand, error) {
	old, _ := json.Marshal(c)
	next := c
	if v.State != "ready" || v.Invocation == nil || v.CommonDigest == nil || c.NativeRequestDigest != "" {
		return c, ErrConflict
	}
	if err := s.authorizeInvocationRequest(ctx, c.Lane, c.Run, *v.Invocation); err != nil {
		return c, err
	}
	next.NativeRequestDigest = fmt.Sprintf("%x", *v.CommonDigest)
	raw, _ := json.Marshal(next)
	err := s.loopTransaction(ctx, func(tx *sql.Tx) error {
		if err := checkContextLoopFence(ctx, tx, c.Run); err != nil {
			return err
		}
		var head string
		if err := tx.QueryRowContext(ctx, `SELECT view_id FROM studio_context_heads WHERE run_id=?`, c.Run).Scan(&head); err != nil {
			return err
		}
		if head != v.ID {
			return ErrConflict
		}
		result, err := tx.ExecContext(ctx, `UPDATE studio_loops SET request=? WHERE run_id=? AND request=? AND result IS NULL`, raw, c.Run, old)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err == nil && n != 1 {
			return ErrConflict
		}
		return err
	})
	return next, err
}

// Resolve only the original selection's Flow command. A crash on either side of
// Reserve is reconciled idempotently; a missing reply remains fenced.
func (s *Store) preparationReservation(ctx context.Context, c LoopCommand, port ReservationPort) (ReservationResult, error) {
	var raw []byte
	err := s.db.QueryRowContext(ctx, `SELECT receipt FROM studio_selections WHERE run_id=? ORDER BY rowid DESC LIMIT 1`, c.Run).Scan(&raw)
	if err == sql.ErrNoRows {
		return ReservationResult{}, nil
	}
	if err != nil {
		return ReservationResult{}, err
	}
	var selected SelectionReceipt
	if err = json.Unmarshal(raw, &selected); err != nil {
		return ReservationResult{}, err
	}
	r, err := port.Reserve(ctx, selected.Binding, selectedExecutionClaim(selected.Binding, c.Claim))
	if err != nil {
		return r, err
	}
	if r.Binding != selected.Binding || (r.ReservationID == "" && r.Reason != "capacity_wait") {
		return ReservationResult{}, ErrConflict
	}
	return r, s.recordReservation(ctx, selected.ID, r)
}

func (s *Store) refuseCodexPreparation(ctx context.Context, c LoopCommand, port ReservationPort, reasons []string) (v ContextView, err error) {
	reservation, err := s.preparationReservation(ctx, c, port)
	if err != nil {
		return v, fmt.Errorf("recover terminal reservation: %w", err)
	}
	m, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		return v, fmt.Errorf("recover terminal manifest: %w", err)
	}
	v = ContextView{Run: c.Run, ManifestDigest: m.Digest, Checkpoint: "Codex preparation refused before HTTP", RemainingWork: "repair preparation or context and admit a new Run"}
	err = s.loopTransaction(ctx, func(tx *sql.Tx) error {
		if err := checkCodexPreparation(ctx, tx, c); err != nil {
			return err
		}
		var head string
		err := tx.QueryRowContext(ctx, `SELECT view_id FROM studio_context_heads WHERE run_id=?`, c.Run).Scan(&head)
		if err == nil {
			v, err = loadContextView(ctx, tx, c.Run, head)
			if err != nil {
				return err
			}
			if v.Rejected != nil {
				return ErrConflict
			}
			v.Previous, v.ID = v.ID, ""
		} else if err != sql.ErrNoRows {
			return err
		}
		if v.State != "parked" {
			parkContext(&v, "preparation_unavailable", "repair configuration or capacity and admit a new Run")
		}
		v.PreparationReasons = append([]string(nil), reasons...)
		v.Rejected = &ContextRejection{Dispatch: reservation.Binding.Dispatch, Reservation: reservation, Preparation: true}
		if err = saveContextView(ctx, tx, &v); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO studio_context_heads VALUES(?,?) ON CONFLICT(run_id) DO UPDATE SET view_id=excluded.view_id`, c.Run, v.ID); err != nil {
			return err
		}
		if reservation.ReservationID != "" {
			return saveOAuthMeter(ctx, tx, contextRejectionEvidence(v), "context/"+v.ID, "studio-context:"+v.ID)
		}
		return nil
	})
	return
}

// A terminal preparation failure can survive a process restart after Flow
// reserved the call but before Studio admitted an HTTP intent. The immutable
// selection plus absence of an intent is exact no-send evidence; recover only
// that narrow state and leave every dispatched or nonterminal attempt fenced.
func (s *Store) recoverTerminalCodexPreparation(ctx context.Context, c LoopCommand, port ReservationPort) (v ContextView, err error) {
	persist, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ctx = persist
	reservation, err := s.preparationReservation(ctx, c, port)
	if err != nil {
		return v, err
	}
	if reservation.ReservationID == "" {
		return v, ErrConflict
	}
	m, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		return v, err
	}
	v = ContextView{Run: c.Run, ManifestDigest: m.Digest, Checkpoint: "Codex terminal preparation recovered before HTTP", RemainingWork: "resume from the preserved work checkpoint"}
	err = s.loopTransaction(ctx, func(tx *sql.Tx) error {
		var raw, terminal []byte
		var state, phase string
		if err := tx.QueryRowContext(ctx, `SELECT request,result,state,phase FROM studio_loops WHERE run_id=?`, c.Run).Scan(&raw, &terminal, &state, &phase); err != nil {
			return fmt.Errorf("recover terminal loop: %w", err)
		}
		var saved LoopResult
		if !sameLoopCaller(raw, mustJSON(c), true) || json.Unmarshal(terminal, &saved) != nil || state != "terminal" || phase != "prepare" || !runtimeInvestigationOutcome(saved.Outcome) {
			return ErrConflict
		}
		var intents int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_http_intents WHERE run_id=? OR dispatch=?`, c.Run, reservation.Binding.Dispatch).Scan(&intents); err != nil {
			return fmt.Errorf("recover terminal intents: %w", err)
		}
		if intents != 0 {
			return ErrConflict
		}
		v.PreparationReasons = []string{saved.Outcome}
		v.Rejected = &ContextRejection{Dispatch: reservation.Binding.Dispatch, Reservation: reservation, Preparation: true}
		parkContext(&v, "preparation_unavailable", "resume from the preserved work checkpoint after no-send settlement")
		if err := saveContextView(ctx, tx, &v); err != nil {
			return fmt.Errorf("recover terminal context: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO studio_context_heads VALUES(?,?) ON CONFLICT(run_id) DO UPDATE SET view_id=excluded.view_id`, c.Run, v.ID); err != nil {
			return fmt.Errorf("recover terminal context head: %w", err)
		}
		if err := saveOAuthMeter(ctx, tx, contextRejectionEvidence(v), "terminal-preparation/"+v.ID, "studio-context:"+v.ID); err != nil {
			return fmt.Errorf("recover terminal settlement: %w", err)
		}
		return nil
	})
	return v, err
}

func mustJSON(value any) []byte {
	raw, _ := json.Marshal(value)
	return raw
}

func checkCodexPreparation(ctx context.Context, tx *sql.Tx, c LoopCommand) error {
	var raw, terminal []byte
	if err := tx.QueryRowContext(ctx, `SELECT request,result FROM studio_loops WHERE run_id=?`, c.Run).Scan(&raw, &terminal); err != nil {
		return err
	}
	expected, _ := json.Marshal(c)
	if !c.CodexComposition || string(raw) != string(expected) || len(terminal) != 0 {
		return ErrConflict
	}
	var intents int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_http_intents WHERE run_id=?`, c.Run).Scan(&intents); err != nil {
		return err
	}
	if intents != 0 {
		return ErrConflict
	}
	return nil
}
