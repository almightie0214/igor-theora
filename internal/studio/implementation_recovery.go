package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"time"
)

type ImplementationRecoveryCommand struct {
	Worktree     WorktreeReceipt
	Submission   ImplementationSubmission
	Finalization ImplementationFinalization
}

type ImplementationRecoveryObservation struct {
	Commit         string
	Reference      ImplementationReference
	Finalization   *ImplementationFinalizationReceipt
	Digest         [32]byte
	EffectsSettled bool
	Remaining      string
}

// ObserveImplementationRecovery reads the original finalization/submission and
// Git owner receipts. A complete receipt remains readable after authority or
// workspace state changes; observation never stages, captures or starts a child.
func (s *Store) ObserveImplementationRecovery(ctx context.Context, c ImplementationRecoveryCommand) (ImplementationRecoveryObservation, error) {
	out, active, err := s.readImplementationRecoveryState(ctx, c)
	if err != nil || !active {
		return out, err
	}
	if _, err = s.implementationRecoverySource(ctx, c); err != nil {
		return out, err
	}
	commit, err := ObserveImplementationCommit(ctx, c.Worktree, c.Submission)
	if err != nil {
		return out, err
	}
	out.Commit, out.Remaining = commit.Commit, "commit"
	if commit.Commit == "" || !commit.EffectsSettled {
		if commit.Remaining != "" {
			out.Remaining = commit.Remaining
		}
		return out, nil
	}
	command := ImplementationCommand{Worktree: c.Worktree, Commit: commit.Commit, SourceAgentRun: c.Submission.AgentRun, Finalization: c.Finalization, ExcludedInventory: c.Submission.ExcludedInventory}
	capture, err := ObserveImplementationCapture(ctx, command)
	if err != nil {
		return out, err
	}
	out.Reference, out.Remaining = capture.Reference, capture.Remaining
	if capture.EffectsSettled {
		out.Remaining = "finalization_receipt"
	} else if out.Remaining == "" {
		out.Remaining = "capture"
	}
	// Only the complete finalization receipt settles the enclosing operation.
	return out, nil
}

func (s *Store) readImplementationRecoveryState(ctx context.Context, c ImplementationRecoveryCommand) (out ImplementationRecoveryObservation, active bool, err error) {
	out.Remaining = "finalization_not_started"
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var source, sourceExecution, node, state string
		var raw []byte
		e := tx.QueryRowContext(ctx, `SELECT source_agent_run,source_work_execution,finalization_work_unit,state,receipt FROM studio_implementation_finalizations WHERE finalization_run=?`, c.Finalization.RunID).Scan(&source, &sourceExecution, &node, &state, &raw)
		if errors.Is(e, sql.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		if source != string(c.Submission.AgentRun) || sourceExecution != c.Submission.WorkExecution || node != c.Finalization.WorkUnit {
			return ErrConflict
		}
		if state == "active" {
			active = true
			return nil
		}
		var receipt ImplementationFinalizationReceipt
		if state != "completed" || json.Unmarshal(raw, &receipt) != nil || receipt.FinalizationRun != c.Finalization.RunID || receipt.SourceAgentRun != c.Submission.AgentRun || receipt.SourceExecution != c.Submission.WorkExecution || receipt.FinalizationWorkUnit != c.Finalization.WorkUnit || receipt.Reference == (ImplementationReference{}) {
			return ErrConflict
		}
		out.Reference, out.Digest, out.EffectsSettled, out.Remaining = receipt.Reference, sha256.Sum256(raw), true, ""
		receipt.Replayed = true
		out.Finalization = &receipt
		return nil
	})
	return out, active, err
}

func (s *Store) implementationRecoverySource(ctx context.Context, c ImplementationRecoveryCommand) (RunManifest, error) {
	m, err := s.WorkExecutionManifest(ctx, c.Submission.Project, c.Submission.WorkExecution)
	if err != nil {
		return m, err
	}
	if m.Admission.Origin.WorkExecution == nil || !validIdentityText(c.Finalization.WorkUnit) || !validKey(c.Finalization.RunID) || c.Finalization.Epoch <= 0 {
		return m, ErrConflict
	}
	sealed, _, found, err := s.ReplayImplementationSubmission(ctx, m, c.Worktree)
	if err != nil || !found || sealed != c.Submission {
		return m, errors.Join(ErrConflict, err)
	}
	if err = s.validateSubmissionEffects(ctx, m); err != nil {
		return m, err
	}
	w, err := s.WorkSessionWorkspace(ctx, m)
	if err != nil || w != c.Worktree {
		return m, errors.Join(ErrConflict, err)
	}
	return m, nil
}

// CompleteImplementationRecovery finishes the original owner operation. A
// missing Studio intent requires the sealed source, absent Git intent domains,
// and the original Flow operation's fresh lease before Begin. The trusted lease
// combines current Flow reservation and Crew authority. Receipt replay is inert.
func (s *Store) CompleteImplementationRecovery(ctx context.Context, c ImplementationRecoveryCommand, lease WorktreeLeasePort) (ImplementationFinalizationReceipt, error) {
	observed, active, err := s.readImplementationRecoveryState(ctx, c)
	if err != nil {
		return ImplementationFinalizationReceipt{}, err
	}
	if observed.Finalization != nil {
		return *observed.Finalization, nil
	}
	if lease.Validate == nil {
		return ImplementationFinalizationReceipt{}, ErrConflict
	}
	m, err := s.implementationRecoverySource(ctx, c)
	if err != nil {
		return ImplementationFinalizationReceipt{}, err
	}
	if err = lease.Validate(ctx, c.Worktree.Origin, c.Worktree.Path); err != nil {
		return ImplementationFinalizationReceipt{}, err
	}
	if !active {
		if err = noFinalizationGitIntent(c); err != nil {
			return ImplementationFinalizationReceipt{}, err
		}
		if _, err = s.BeginImplementationFinalization(ctx, c.Submission, c.Finalization); err != nil {
			return ImplementationFinalizationReceipt{}, err
		}
	}
	started := time.Now()
	commit, err := CommitImplementation(ctx, c.Worktree, c.Submission, lease)
	if err != nil {
		return ImplementationFinalizationReceipt{}, err
	}
	command := ImplementationCommand{Worktree: c.Worktree, Commit: commit, SourceAgentRun: c.Submission.AgentRun, Finalization: c.Finalization, ExcludedInventory: c.Submission.ExcludedInventory}
	ref, err := s.completeRecoveryCapture(ctx, m, c.Submission, command, lease)
	if err != nil {
		return ImplementationFinalizationReceipt{}, err
	}
	if err = lease.Validate(ctx, c.Worktree.Origin, c.Worktree.Path); err != nil {
		return ImplementationFinalizationReceipt{}, err
	}
	if active {
		// Unknown/refused remainders do not mutate accounting. A recovered success
		// records its continuation once before the existing atomic budget receipt.
		if _, err = s.BeginImplementationFinalization(ctx, c.Submission, c.Finalization); err != nil {
			return ImplementationFinalizationReceipt{}, err
		}
	}
	return s.CompleteImplementationFinalization(ctx, c.Submission, c.Finalization, uint64(time.Since(started)/time.Millisecond), ref)
}

func noFinalizationGitIntent(c ImplementationRecoveryCommand) error {
	capture := ImplementationCommand{Worktree: c.Worktree, Finalization: c.Finalization}
	for _, slot := range []string{implementationCommitSlot(c.Worktree, c.Submission), implementationCaptureSlot(capture)} {
		if _, err := os.Lstat(slot); !errors.Is(err, os.ErrNotExist) {
			return errors.Join(ErrGitOwnerUnknown, err)
		}
	}
	return nil
}

func (s *Store) completeRecoveryCapture(ctx context.Context, m RunManifest, submission ImplementationSubmission, c ImplementationCommand, lease WorktreeLeasePort) (ImplementationReference, error) {
	intent, _, found, err := readImplementationCaptureIntent(c)
	if err != nil {
		return ImplementationReference{}, err
	}
	if found {
		return retainCapturedImplementation(ctx, c, intent.Artifact, lease)
	}
	if submission.WorkKind == "fix" {
		return s.CaptureFixImplementation(ctx, m, c.Worktree, c, lease)
	}
	if submission.WorkKind != "implement" {
		return ImplementationReference{}, ErrConflict
	}
	q := m.Admission.Origin.WorkExecution
	if q.ContinuationRun != "" || len(q.ReplacedRuns) != 0 || c.Worktree.Origin.RunID != q.RunID {
		return s.CaptureContinuedImplementation(ctx, m, c.Worktree, c, lease)
	}
	return CaptureImplementation(ctx, c, lease)
}
