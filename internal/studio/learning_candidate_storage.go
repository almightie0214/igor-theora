package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

const learningCandidateSchemaSQL = `
CREATE TABLE IF NOT EXISTS studio_learning_candidates(
 candidate_id TEXT PRIMARY KEY,
 source_agent_run TEXT NOT NULL REFERENCES studio_runs(run_id),
 ordinal INTEGER NOT NULL CHECK(ordinal>=0),
 receipt BLOB NOT NULL,
 UNIQUE(source_agent_run,ordinal));
CREATE TABLE IF NOT EXISTS studio_learning_use_reports(
 report_id TEXT PRIMARY KEY,
 source_agent_run TEXT NOT NULL REFERENCES studio_runs(run_id),
 ordinal INTEGER NOT NULL CHECK(ordinal>=0),
 receipt BLOB NOT NULL,
 UNIQUE(source_agent_run,ordinal));
CREATE TRIGGER IF NOT EXISTS studio_learning_candidates_no_update BEFORE UPDATE ON studio_learning_candidates BEGIN SELECT RAISE(ABORT,'immutable learning candidate'); END;
CREATE TRIGGER IF NOT EXISTS studio_learning_candidates_no_delete BEFORE DELETE ON studio_learning_candidates BEGIN SELECT RAISE(ABORT,'immutable learning candidate'); END;
CREATE TRIGGER IF NOT EXISTS studio_learning_use_reports_no_update BEFORE UPDATE ON studio_learning_use_reports BEGIN SELECT RAISE(ABORT,'immutable learning use report'); END;
CREATE TRIGGER IF NOT EXISTS studio_learning_use_reports_no_delete BEFORE DELETE ON studio_learning_use_reports BEGIN SELECT RAISE(ABORT,'immutable learning use report'); END;
`

func persistLearningReceiptsTx(ctx context.Context, tx *sql.Tx, submission ImplementationSubmission, candidates []LearningCandidateReceipt, uses []LearningUseReceipt) error {
	for i, candidate := range candidates {
		if !validateLearningReceiptIdentity(candidate) {
			return ErrConflict
		}
		raw, err := json.Marshal(candidate)
		if err != nil {
			return err
		}
		if err = insertLearningReceipt(ctx, tx, "studio_learning_candidates", "candidate_id", candidate.ID, submission.AgentRun, i, raw); err != nil {
			return err
		}
	}
	for i, use := range uses {
		raw, err := json.Marshal(use)
		if err != nil {
			return err
		}
		if err = insertLearningReceipt(ctx, tx, "studio_learning_use_reports", "report_id", use.ID, submission.AgentRun, i, raw); err != nil {
			return err
		}
		if err = recordLearningUseObservationsTx(ctx, tx, submission, use); err != nil {
			return err
		}
	}
	return recordRetrievalOutcomeLinksTx(ctx, tx, submission)
}

func insertLearningReceipt(ctx context.Context, tx *sql.Tx, table, idColumn, id string, run AgentRunID, ordinal int, raw []byte) error {
	query := `SELECT receipt FROM ` + table + ` WHERE ` + idColumn + `=? AND source_agent_run=? AND ordinal=?`
	var old []byte
	err := tx.QueryRowContext(ctx, query, id, run, ordinal).Scan(&old)
	if err == nil {
		if string(old) != string(raw) {
			return ErrConflict
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO `+table+` VALUES(?,?,?,?)`, id, run, ordinal, raw)
	return err
}

func (s *Store) validateStoredLearningReceipts(ctx context.Context, submission ImplementationSubmission) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		return validateStoredLearningReceiptsTx(ctx, tx, submission)
	})
}

func validateStoredLearningReceiptsTx(ctx context.Context, tx *sql.Tx, submission ImplementationSubmission) error {
	if submission.LearningCandidateCount > MaxLearningCandidates || submission.LearningUseCount > MaxLearningUseRefs || submission.LearningDiagnosticCount > MaxLearningDiagnostics {
		return ErrConflict
	}
	for i := range int(submission.LearningCandidateCount) {
		binding := submission.LearningCandidates[i]
		var raw []byte
		err := tx.QueryRowContext(ctx, `SELECT receipt FROM studio_learning_candidates WHERE candidate_id=? AND source_agent_run=? AND ordinal=?`, binding.ID, submission.AgentRun, i).Scan(&raw)
		var candidate LearningCandidateReceipt
		if err != nil || json.Unmarshal(raw, &candidate) != nil || learningCandidateBinding(candidate) != binding || !validateLearningReceiptIdentity(candidate) {
			return errors.Join(ErrConflict, err)
		}
	}
	for i := range int(submission.LearningUseCount) {
		binding := submission.LearningUses[i]
		var raw []byte
		err := tx.QueryRowContext(ctx, `SELECT receipt FROM studio_learning_use_reports WHERE report_id=? AND source_agent_run=? AND ordinal=?`, binding.ID, submission.AgentRun, i).Scan(&raw)
		var use LearningUseReceipt
		if err != nil || json.Unmarshal(raw, &use) != nil || learningUseBinding(use) != binding {
			return errors.Join(ErrConflict, err)
		}
	}
	return nil
}

func setLearningSubmissionBindings(submission *ImplementationSubmission, candidates []LearningCandidateReceipt, uses []LearningUseReceipt, diagnostics []LearningSidecarDiagnostic) {
	submission.LearningCandidateCount = uint8(copy(submission.LearningCandidates[:], candidateBindings(candidates)))
	submission.LearningUseCount = uint8(copy(submission.LearningUses[:], useBindings(uses)))
	submission.LearningDiagnosticCount = uint8(copy(submission.LearningDiagnostics[:], diagnostics))
}

func candidateBindings(candidates []LearningCandidateReceipt) []LearningCandidateBinding {
	out := make([]LearningCandidateBinding, len(candidates))
	for i, candidate := range candidates {
		out[i] = learningCandidateBinding(candidate)
	}
	return out
}

func useBindings(uses []LearningUseReceipt) []LearningUseBinding {
	out := make([]LearningUseBinding, len(uses))
	for i, use := range uses {
		out[i] = learningUseBinding(use)
	}
	return out
}

func learningCandidateBinding(candidate LearningCandidateReceipt) LearningCandidateBinding {
	return LearningCandidateBinding{ID: candidate.ID, Digest: candidate.Digest, SourceResponseDigest: candidate.SourceResponseDigest, Visibility: candidate.Visibility}
}

func learningUseBinding(use LearningUseReceipt) LearningUseBinding {
	return LearningUseBinding{ID: use.ID, SourceResponseDigest: use.SourceResponseDigest, SourceReference: use.Source.Reference}
}

func (s *Store) LearningCandidatesForImplementation(ctx context.Context, implementation ImplementationArtifact) ([]LearningCandidateReceipt, error) {
	submission, _, _, found, err := s.readImplementationSubmissionResult(ctx, string(implementation.Provenance.SourceAgentRun), true)
	if err != nil || !found || submission.AgentRun != implementation.Provenance.SourceAgentRun {
		return nil, errors.Join(ErrConflict, err)
	}
	out := make([]LearningCandidateReceipt, 0, submission.LearningCandidateCount)
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		for i := range int(submission.LearningCandidateCount) {
			binding := submission.LearningCandidates[i]
			var raw []byte
			if err := tx.QueryRowContext(ctx, `SELECT receipt FROM studio_learning_candidates WHERE candidate_id=? AND source_agent_run=? AND ordinal=?`, binding.ID, submission.AgentRun, i).Scan(&raw); err != nil {
				return err
			}
			var receipt LearningCandidateReceipt
			if json.Unmarshal(raw, &receipt) != nil || learningCandidateBinding(receipt) != binding || !validateLearningReceiptIdentity(receipt) {
				return ErrConflict
			}
			current, err := learningCandidateCurrentTx(ctx, tx, receipt)
			if err != nil {
				return err
			}
			if !current {
				continue
			}
			out = append(out, receipt)
		}
		return nil
	})
	return out, err
}

func (s *Store) LearningCandidatePublicationAuthorized(ctx context.Context, candidate string) (bool, error) {
	if !validKey(candidate) {
		return false, ErrConflict
	}
	current := false
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT receipt FROM studio_learning_candidates WHERE candidate_id=?`, candidate).Scan(&raw); errors.Is(err, sql.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		var receipt LearningCandidateReceipt
		if json.Unmarshal(raw, &receipt) != nil || receipt.ID != candidate || !validateLearningReceiptIdentity(receipt) {
			return ErrConflict
		}
		var err error
		current, err = learningCandidateCurrentTx(ctx, tx, receipt)
		return err
	})
	return current, err
}

func learningCandidateCurrentTx(ctx context.Context, tx *sql.Tx, receipt LearningCandidateReceipt) (bool, error) {
	if receipt.Visibility != Shared || len(receipt.Evidence) == 0 {
		return false, nil
	}
	shared, err := learningScopeReadableTx(ctx, tx, receipt.Evidence[0].Run)
	if err != nil || !shared {
		return false, err
	}
	for _, source := range append(slices.Clone(receipt.Evidence), receipt.Counterevidence...) {
		if source.Visibility != Shared {
			return false, nil
		}
		var current bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM studio_retrieval_observations o JOIN studio_runs r ON r.run_id=o.run_id JOIN studio_project_sources s ON s.source_id=o.source AND s.project=r.project JOIN studio_project_source_heads h ON h.project=s.project AND h.kind=s.kind AND h.lineage=s.lineage AND h.source_id=s.source_id AND h.revision=s.revision AND h.state='available' WHERE o.observation_id=? AND o.run_id=? AND o.revision=s.revision AND o.projection_digest=s.projection_digest AND s.project_readable=1)`, source.Reference, source.Run).Scan(&current)
		if err != nil || !current {
			return false, err
		}
	}
	return true, nil
}
