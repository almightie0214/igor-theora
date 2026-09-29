package studio

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"
)

// Issued only by the Store before selection/reservation. A generic provider error
// or an absent response cannot manufacture this pre-dispatch boundary.
type codexSelectionRefusal struct {
	command  SelectionCommand
	cause    error
	mappings []NativeCallMapping
}

func (e *codexSelectionRefusal) Error() string { return e.cause.Error() }
func (e *codexSelectionRefusal) Unwrap() error { return e.cause }

func (s *Store) stopUnsupportedSelection(ctx context.Context, c LoopCommand, input InvocationRequest, r *LoopResult, refusal *codexSelectionRefusal) error {
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	v, err := s.recordSelectionRefusal(persist, c, input, refusal)
	if err == nil {
		err = s.completeSelectionRefusal(ctx, c, r, v)
	}
	if err != nil {
		r.Outcome, r.Output, r.OutputDigest = "interrupted", nil, [32]byte{}
	}
	return err
}

// Reuse the immutable rejected Context View; there is no account reservation,
// HTTP intent, fabricated call meter, or second recovery journal for this stop.
func (s *Store) recordSelectionRefusal(ctx context.Context, c LoopCommand, input InvocationRequest, refusal *codexSelectionRefusal) (v ContextView, err error) {
	selection := refusal.command
	supervisor := strings.HasPrefix(selection.Invocation, "supervisor-")
	if selection.Run != c.Run || selection.Lane != c.Lane || selection.Dispatch != selection.Invocation+"-http" || (!supervisor && !strings.HasPrefix(selection.Invocation, string(c.Run)+"-inv-")) {
		return v, ErrConflict
	}
	if (!supervisor && input.ID != "" && input.ID != selection.Invocation) || (input.ID == "" && c.NativeRequestDigest != "") {
		return v, ErrConflict
	}
	m, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		return v, err
	}
	v = ContextView{Run: c.Run, ManifestDigest: m.Digest, Checkpoint: "Model selection refused before reservation", RemainingWork: "review account blockers and explicitly request Task execution"}
	err = s.loopTransaction(ctx, func(tx *sql.Tx) error {
		if err := checkLoopFence(ctx, tx, c.Run, c.Claim, c.cursor); err != nil {
			return err
		}
		if err := validateSelectionAttempt(ctx, tx, selection); err != nil {
			return err
		}
		var started int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_http_intents WHERE dispatch=?`, selection.Dispatch).Scan(&started); err != nil {
			return err
		}
		if started != 0 {
			return ErrConflict
		}
		if supervisor {
			var bound string
			if err := tx.QueryRowContext(ctx, `SELECT invocation FROM studio_token_invocations WHERE run_id=? AND invocation=?`, c.Run, selection.Invocation).Scan(&bound); err != nil {
				return err
			}
		}
		var head string
		err := tx.QueryRowContext(ctx, `SELECT view_id FROM studio_context_heads WHERE run_id=?`, c.Run).Scan(&head)
		if err == nil {
			v, err = loadContextView(ctx, tx, c.Run, head)
			if err != nil {
				return err
			}
			v.Previous, v.ID = v.ID, ""
		} else if err != sql.ErrNoRows {
			return err
		}
		if input.ID != "" {
			request := cloneInvocationRequest(input)
			_, digest, err := CanonicalInvocationRequest(request)
			if err != nil {
				return err
			}
			v.Invocation, v.CommonDigest = &request, &digest
			v.Mappings = slices.Clone(refusal.mappings)
		}
		v.EnvelopeDigest, v.Observation = [32]byte{}, ContextObservation{}
		v.Rejected = &ContextRejection{Selection: true, Dispatch: selection.Dispatch}
		v.PreparationReasons = selectionFailureReasons(refusal.cause)
		parkContext(&v, "account_unavailable", "review account blockers and explicitly request Task execution")
		if err := saveContextView(ctx, tx, &v); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO studio_context_heads VALUES(?,?) ON CONFLICT(run_id) DO UPDATE SET view_id=excluded.view_id`, c.Run, v.ID)
		return err
	})
	return
}

// A same-route turn need not replace the Context View. Recover every response's
// call identities, plus inherited mappings, before preserving the full input.
func (s *Store) selectionRefusalMappings(ctx context.Context, c LoopCommand, r *LoopResult) ([]NativeCallMapping, error) {
	head, err := s.ContextHead(ctx, c.Lane, c.Run)
	if err != nil {
		return nil, err
	}
	all := slices.Clone(head.Mappings)
	for _, dispatch := range r.Dispatches {
		evidence, err := s.DispatchEvidence(ctx, c.Lane, c.Run, dispatch)
		if err != nil {
			return nil, err
		}
		if evidence.OAuth == nil {
			return nil, ErrConflict
		}
		all = append(all, evidence.Invocation.Mappings...)
	}
	var mappings []NativeCallMapping
	seen := make(map[string]NativeCallMapping)
	for _, mapping := range all {
		if old, found := seen[mapping.StudioCall]; found {
			if old != mapping {
				return nil, ErrConflict
			}
			continue
		}
		seen[mapping.StudioCall] = mapping
		mappings = append(mappings, mapping)
	}
	return mappings, nil
}

func (s *Store) completeSelectionRefusal(ctx context.Context, c LoopCommand, r *LoopResult, v ContextView) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	head, err := s.ContextHead(ctx, c.Lane, c.Run)
	if err != nil || head.ID != v.ID || v.Rejected == nil || !v.Rejected.Selection {
		return ErrConflict
	}
	if err := s.invocationExecutionReady(ctx, c); err != nil {
		return err
	}
	if err := s.waitBudgetCheckpoint(ctx, c.Run, r, true); err != nil {
		return err
	}
	r.Outcome, r.ContextView, r.Output, r.OutputDigest = v.Reason, v.ID, nil, [32]byte{}
	if r.Progress.Step != 0 {
		r.Budget.Checkpoint, r.Budget.CheckpointRun = r.Progress, c.Run
	}
	// The empty initial history is itself a Store-proven selection boundary.
	// Later-turn history includes the completed Tool results in this exact view.
	r.WaitReasons = []string{v.Reason}
	return s.saveLoop(ctx, r)
}
