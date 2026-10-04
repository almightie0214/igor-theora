package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

// IntegrationConfirmationEvidence is supplied only by trusted ref observation,
// never by a model result. The binding includes reviewed H/M/tree and candidate.
// It proves the target effect, not workspace cleanup or provider termination.
type IntegrationConfirmationEvidence struct {
	Intent, Reservation, RunID                                  string
	Binding                                                     ReviewBinding
	IntegrationGitTargetKey, IntegrationBranchRef, ObservedHead string
}

type ConfirmIntegrationCommand struct {
	Project   ProjectKey
	CommandID string
	Evidence  IntegrationConfirmationEvidence
	// PublishJoined is trusted evidence from a reaped retry executor. Ref
	// observation alone must leave an unjoined operation protected.
	PublishJoined bool
}

type IntegrationConfirmationReceipt struct {
	Evidence  IntegrationConfirmationEvidence
	Task      TaskID
	Artifacts map[string]ArtifactBinding
}

// ConfirmIntegration reconciles the original intent even after owner recovery.
// It never grants mutation authority or rewrites a terminal Run result. Completion,
// dependent readiness, target release and receipt commit in the same transaction.
func (r Root) ConfirmIntegration(ctx context.Context, c ConfirmIntegrationCommand) (IntegrationConfirmationReceipt, error) {
	var out IntegrationConfirmationReceipt
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err := validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	digest := commandDigest("integration_confirmation", c)
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if err != nil || found {
			return err
		}
		i, err := confirmationIntent(ctx, tx, c)
		if err != nil {
			return err
		}
		found, err = loadIntegrationConfirmation(ctx, tx, i.Identity, c.Evidence, &out)
		if err != nil {
			return err
		}
		if !found {
			q, err := confirmationProjection(ctx, tx, i)
			if errors.Is(err, ErrStaleRun) {
				out = IntegrationConfirmationReceipt{Evidence: c.Evidence, Task: i.Request.Task}
				if c.PublishJoined {
					if err := settleJoinedPublication(ctx, tx, i); err != nil {
						return err
					}
				}
				if _, err := tx.ExecContext(ctx, "INSERT INTO flow_integration_settlements(intent,outcome,evidence) VALUES(?,'ref_confirmed',?)", i.Identity, canonicalJSON(out)); err != nil {
					return err
				}
				return persistCommand(ctx, tx, c.Project, c.CommandID, i.Identity, i.Request.RunID, digest, out)
			}
			if err != nil {
				return err
			}
			if c.PublishJoined {
				if err = settleJoinedPublication(ctx, tx, i); err != nil {
					return err
				}
			}
			out, err = persistIntegrationConfirmation(ctx, tx, &r.store.runtime, i, q, c.Evidence)
			if err != nil {
				return err
			}
			if err = projectCurrentIntegrationConfirmation(ctx, tx, q); err != nil {
				return err
			}
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, i.Identity, i.Request.RunID, digest, out)
	})
	if err != nil {
		return IntegrationConfirmationReceipt{}, err
	}
	return out, nil
}

func confirmationIntent(ctx context.Context, tx *sql.Tx, c ConfirmIntegrationCommand) (IntegrationIntent, error) {
	if c.Evidence.ObservedHead != c.Evidence.Binding.Commit {
		return IntegrationIntent{}, ErrInvalidResult
	}
	return integrationObservationIntent(ctx, tx, c)
}

func integrationObservationIntent(ctx context.Context, tx *sql.Tx, c ConfirmIntegrationCommand) (IntegrationIntent, error) {
	var i IntegrationIntent
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT evidence FROM flow_integration_intents WHERE project=? AND identity=?", c.Project, c.Evidence.Intent).Scan(&raw)
	if err != nil {
		return i, err
	}
	if err = json.Unmarshal(raw, &i); err != nil {
		return i, err
	}
	e, q := c.Evidence, i.Request
	if e.RunID != q.RunID {
		return i, ErrStaleRun
	}
	if e.Reservation != i.Reservation || e.Binding != i.Candidate.Binding || e.IntegrationGitTargetKey != i.Candidate.IntegrationGitTargetKey || e.IntegrationBranchRef != i.Candidate.IntegrationBranchRef {
		return i, ErrInvalidResult
	}
	return i, nil
}

func loadIntegrationConfirmation(ctx context.Context, tx *sql.Tx, intent string, e IntegrationConfirmationEvidence, out *IntegrationConfirmationReceipt) (bool, error) {
	var outcome string
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT outcome,evidence FROM flow_integration_settlements WHERE intent=?", intent).Scan(&outcome, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if outcome != "ref_confirmed" {
		return false, ErrIntegrationIntentExists
	}
	if err = json.Unmarshal(raw, out); err != nil {
		return false, err
	}
	if out.Evidence != e {
		return false, ErrIdempotencyConflict
	}
	return true, nil
}

func confirmationProjection(ctx context.Context, tx *sql.Tx, i IntegrationIntent) (ExecutionRequest, error) {
	q := i.Request
	s, err := integrationWorkflowSnapshot(ctx, tx, q)
	if err != nil {
		return q, err
	}
	task := lineageTask(s.Bundle, q.Task)
	if err = validateIntegrationReservation(ctx, tx, q, task); err != nil {
		return q, err
	}
	n := s.Units[q.WorkUnit]
	// Terminal failure may already have skipped dependents. This boundary cannot
	// undo that propagation; preserve it rather than commit partial success.
	if n.State == WorkFailed || n.State == WorkSkipped {
		return q, ErrStaleRun
	}
	// Even a terminal newer attempt is a different owner. Do not attach an old
	// success to its current leaf; retain the unknown intent for operator recovery.
	if n.retryRun != q.RunID || n.AcceptedRun != "" || !slices.Contains(task.Workflow.Required, q.WorkUnit) {
		return q, ErrStaleRun
	}
	q, _, err = authenticatedWorkLineage(ctx, tx, q, s)
	return q, err
}

func projectCurrentIntegrationConfirmation(ctx context.Context, tx *sql.Tx, q ExecutionRequest) error {
	current, err := readCurrentWorkflow(ctx, tx, q.Project, q.Task)
	if err != nil || current.ID != q.WorkflowRun {
		return err
	}
	if err = completeConfirmedConflictSources(ctx, tx, q); err != nil {
		return err
	}
	return settleProjections(ctx, tx, q)
}
