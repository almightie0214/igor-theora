package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
)

const knowledgeSchema = `
CREATE TABLE IF NOT EXISTS flow_knowledge_reconcile_pending(
 project TEXT NOT NULL,
 identity TEXT NOT NULL,
 candidate_id TEXT NOT NULL,
 decision_generation INTEGER NOT NULL CHECK(decision_generation>0),
 candidate_digest BLOB NOT NULL CHECK(length(candidate_digest)=32),
 evidence_digest BLOB NOT NULL CHECK(length(evidence_digest)=32),
 review_decision TEXT NOT NULL CHECK(review_decision IN ('accept','reject','needs_evidence')),
 policy_digest TEXT NOT NULL,
 candidate BLOB NOT NULL,
 visibility TEXT NOT NULL CHECK(visibility IN ('private','shared')),
 review_run TEXT NOT NULL,
 review_result_digest BLOB NOT NULL CHECK(length(review_result_digest)=32),
 state TEXT NOT NULL CHECK(state IN ('pending','reconciled')),
 PRIMARY KEY(project,identity),
 FOREIGN KEY(project,review_run) REFERENCES flow_executions(project,id));
CREATE TABLE IF NOT EXISTS flow_project_knowledge(
 project TEXT NOT NULL,
 candidate_id TEXT NOT NULL,
 decision_generation INTEGER NOT NULL CHECK(decision_generation>0),
 candidate_digest BLOB NOT NULL CHECK(length(candidate_digest)=32),
 evidence_digest BLOB NOT NULL CHECK(length(evidence_digest)=32),
 policy_digest TEXT NOT NULL,
 candidate BLOB NOT NULL,
 visibility TEXT NOT NULL CHECK(visibility IN ('private','shared')),
 state TEXT NOT NULL CHECK(state IN ('published','revoked')),
 decision_identity TEXT NOT NULL,
 PRIMARY KEY(project,candidate_id));
CREATE TABLE IF NOT EXISTS flow_knowledge_reconcile_receipts(
 project TEXT NOT NULL,
 command_id TEXT NOT NULL,
 payload_digest BLOB NOT NULL CHECK(length(payload_digest)=32),
 result BLOB NOT NULL,
 PRIMARY KEY(project,command_id));
CREATE TRIGGER IF NOT EXISTS flow_knowledge_reconcile_receipts_no_update BEFORE UPDATE ON flow_knowledge_reconcile_receipts BEGIN SELECT RAISE(ABORT,'immutable knowledge receipt'); END;
CREATE TRIGGER IF NOT EXISTS flow_knowledge_reconcile_receipts_no_delete BEFORE DELETE ON flow_knowledge_reconcile_receipts BEGIN SELECT RAISE(ABORT,'immutable knowledge receipt'); END;
`

type KnowledgeReconcilePending struct {
	Project            ProjectKey
	Identity           string
	CandidateID        string
	Generation         int64
	CandidateDigest    [32]byte
	EvidenceDigest     [32]byte
	Decision           LearningDecision
	PolicyDigest       string
	Candidate          []byte
	Visibility         string
	ReviewRun          string
	ReviewResultDigest [32]byte
}

type KnowledgePublishCommand struct {
	Project   ProjectKey
	CommandID string
	Pending   KnowledgeReconcilePending
}

type KnowledgeRevokeCommand struct {
	Project   ProjectKey
	CommandID string
	Pending   KnowledgeReconcilePending
}

type KnowledgeReconcileReceipt struct {
	Identity string
	State    string
}

type ProjectKnowledge struct {
	CandidateID     string
	Generation      int64
	CandidateDigest [32]byte
	EvidenceDigest  [32]byte
	Candidate       []byte
	State           string
}

type KnowledgeEvidenceRevokeCommand struct {
	Project            ProjectKey
	CommandID          string
	CandidateID        string
	ExpectedGeneration int64
	EvidenceDigest     [32]byte
}

func persistKnowledgeReconcilePending(ctx context.Context, tx *sql.Tx, q ExecutionRequest, c SettleCommand) error {
	if c.Outcome != string(DevelopmentReviewPassed) && c.Outcome != string(DevelopmentChangesRequested) {
		return nil
	}
	if len(c.Outputs) != 1 {
		return ErrInvalidResult
	}
	var verdict ReviewVerdict
	if err := decodeReviewJSON(c.Outputs[0].Payload, &verdict); err != nil {
		return err
	}
	for _, decision := range verdict.LearningDecisions {
		generation, err := nextKnowledgeGeneration(ctx, tx, q.Project, decision.ID)
		if err != nil {
			return err
		}
		pending := newKnowledgePending(q, c, decision, generation)
		result, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO flow_knowledge_reconcile_pending VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, pending.Project, pending.Identity, pending.CandidateID, pending.Generation, pending.CandidateDigest[:], pending.EvidenceDigest[:], pending.Decision, pending.PolicyDigest, pending.Candidate, pending.Visibility, pending.ReviewRun, pending.ReviewResultDigest[:], "pending")
		if err != nil {
			return err
		}
		if rows, _ := result.RowsAffected(); rows == 0 {
			var count int
			if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_knowledge_reconcile_pending WHERE project=? AND identity=?`, pending.Project, pending.Identity).Scan(&count); err != nil || count != 1 {
				return errors.Join(ErrIdempotencyConflict, err)
			}
		}
	}
	return nil
}

func nextKnowledgeGeneration(ctx context.Context, tx *sql.Tx, project ProjectKey, candidate string) (int64, error) {
	var generation int64
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(generation),0)+1 FROM (
 SELECT decision_generation AS generation FROM flow_knowledge_reconcile_pending WHERE project=? AND candidate_id=?
 UNION ALL
 SELECT decision_generation AS generation FROM flow_project_knowledge WHERE project=? AND candidate_id=?)`, project, candidate, project, candidate).Scan(&generation)
	return generation, err
}

func newKnowledgePending(q ExecutionRequest, c SettleCommand, decision LearningCandidateDecision, generation int64) KnowledgeReconcilePending {
	key := struct {
		Project            ProjectKey
		CandidateID        string
		CandidateDigest    [32]byte
		EvidenceDigest     [32]byte
		ReviewDecision     LearningDecision
		PolicyDigest       string
		Visibility         string
		ReviewResultDigest [32]byte
		Generation         int64
	}{q.Project, decision.ID, decision.CandidateDigest, decision.EvidenceDigest, decision.Decision, decision.PolicyDigest, decision.Visibility, c.Outputs[0].Digest, generation}
	digest := sha256.Sum256(canonicalJSON(key))
	return KnowledgeReconcilePending{Project: q.Project, Identity: "knowledge-" + hex.EncodeToString(digest[:]), CandidateID: decision.ID, Generation: generation, CandidateDigest: decision.CandidateDigest, EvidenceDigest: decision.EvidenceDigest, Decision: decision.Decision, PolicyDigest: decision.PolicyDigest, Candidate: slices.Clone(decision.Candidate), Visibility: decision.Visibility, ReviewRun: q.RunID, ReviewResultDigest: c.Outputs[0].Digest}
}

func (r Root) PendingKnowledgeReconciliations(ctx context.Context, project ProjectKey) ([]KnowledgeReconcilePending, error) {
	if r.store == nil || blank(project) {
		return nil, ErrRuntimeUnavailable
	}
	conn, err := r.store.connection(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	rows, err := conn.QueryContext(ctx, `SELECT identity,candidate_id,decision_generation,candidate_digest,evidence_digest,review_decision,policy_digest,candidate,visibility,review_run,review_result_digest FROM flow_knowledge_reconcile_pending WHERE project=? AND state='pending' ORDER BY candidate_id,decision_generation`, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []KnowledgeReconcilePending
	for rows.Next() {
		pending := KnowledgeReconcilePending{Project: project}
		var candidateDigest, evidenceDigest, resultDigest []byte
		if err = rows.Scan(&pending.Identity, &pending.CandidateID, &pending.Generation, &candidateDigest, &evidenceDigest, &pending.Decision, &pending.PolicyDigest, &pending.Candidate, &pending.Visibility, &pending.ReviewRun, &resultDigest); err != nil || pending.Generation < 1 || len(candidateDigest) != sha256.Size || len(evidenceDigest) != sha256.Size || len(resultDigest) != sha256.Size {
			return nil, errors.Join(ErrInvalidResult, err)
		}
		copy(pending.CandidateDigest[:], candidateDigest)
		copy(pending.EvidenceDigest[:], evidenceDigest)
		copy(pending.ReviewResultDigest[:], resultDigest)
		out = append(out, pending)
	}
	return out, rows.Err()
}

// QueryProjectKnowledge is the bounded Flow-owned projection read used by
// Bridge to synchronize published and withdrawn knowledge into Studio.
func (r Root) QueryProjectKnowledge(ctx context.Context, project ProjectKey, after string, limit int) ([]ProjectKnowledge, error) {
	if r.store == nil || blank(project) || limit < 1 || limit > 100 || (after != "" && blank(after)) {
		return nil, ErrRuntimeUnavailable
	}
	conn, err := r.store.connection(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	rows, err := conn.QueryContext(ctx, `SELECT candidate_id,decision_generation,candidate_digest,evidence_digest,candidate,state FROM flow_project_knowledge WHERE project=? AND candidate_id>? ORDER BY candidate_id LIMIT ?`, project, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ProjectKnowledge
	for rows.Next() {
		var item ProjectKnowledge
		var digest, evidence []byte
		if err = rows.Scan(&item.CandidateID, &item.Generation, &digest, &evidence, &item.Candidate, &item.State); err != nil || item.Generation < 1 || len(digest) != sha256.Size || len(evidence) != sha256.Size {
			return nil, errors.Join(ErrInvalidResult, err)
		}
		copy(item.CandidateDigest[:], digest)
		copy(item.EvidenceDigest[:], evidence)
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r Root) RevokeKnowledgeEvidence(ctx context.Context, c KnowledgeEvidenceRevokeCommand) (receipt KnowledgeReconcileReceipt, err error) {
	if validateCommandIdentity(c.Project, c.CommandID) != nil || blank(c.CandidateID) || c.ExpectedGeneration < 1 || c.EvidenceDigest == [32]byte{} {
		return receipt, ErrInvalidResult
	}
	digest := sha256.Sum256(canonicalJSON(c))
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		found, replayErr := loadKnowledgeReplay(ctx, tx, c.Project, c.CommandID, digest, &receipt)
		if replayErr != nil || found {
			return replayErr
		}
		var generation int64
		var evidence []byte
		var state string
		if err := tx.QueryRowContext(ctx, `SELECT decision_generation,evidence_digest,state FROM flow_project_knowledge WHERE project=? AND candidate_id=?`, c.Project, c.CandidateID).Scan(&generation, &evidence, &state); err != nil || generation != c.ExpectedGeneration || state != "published" || !equalDigest(evidence, c.EvidenceDigest) {
			return errors.Join(ErrInvalidResult, err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE flow_project_knowledge SET decision_generation=?,state='revoked',decision_identity=? WHERE project=? AND candidate_id=? AND decision_generation=? AND state='published'`, generation+1, c.CommandID, c.Project, c.CandidateID, generation); err != nil {
			return err
		}
		receipt = KnowledgeReconcileReceipt{Identity: c.CommandID, State: "revoked"}
		raw := canonicalJSON(receipt)
		_, err := tx.ExecContext(ctx, `INSERT INTO flow_knowledge_reconcile_receipts VALUES(?,?,?,?)`, c.Project, c.CommandID, digest[:], raw)
		return err
	})
	return receipt, err
}

func (r Root) PublishKnowledge(ctx context.Context, c KnowledgePublishCommand) (KnowledgeReconcileReceipt, error) {
	if c.Pending.Decision != LearningAccepted || c.Pending.Visibility != "shared" {
		return KnowledgeReconcileReceipt{}, ErrInvalidResult
	}
	return r.reconcileKnowledge(ctx, c.Project, c.CommandID, c.Pending, "published")
}

func (r Root) RevokeKnowledge(ctx context.Context, c KnowledgeRevokeCommand) (KnowledgeReconcileReceipt, error) {
	if c.Pending.Decision != LearningRejected && c.Pending.Decision != LearningNeedsEvidence {
		return KnowledgeReconcileReceipt{}, ErrInvalidResult
	}
	return r.reconcileKnowledge(ctx, c.Project, c.CommandID, c.Pending, "revoked")
}

func (r Root) reconcileKnowledge(ctx context.Context, project ProjectKey, command string, pending KnowledgeReconcilePending, state string) (receipt KnowledgeReconcileReceipt, err error) {
	if r.store == nil || validateCommandIdentity(project, command) != nil || project != pending.Project {
		return receipt, ErrInvalidResult
	}
	digest := sha256.Sum256(canonicalJSON(struct {
		State   string
		Pending KnowledgeReconcilePending
	}{state, pending}))
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		return reconcileKnowledgeTx(ctx, tx, project, command, pending, state, digest, &receipt)
	})
	return receipt, err
}

func reconcileKnowledgeTx(ctx context.Context, tx *sql.Tx, project ProjectKey, command string, pending KnowledgeReconcilePending, state string, digest [32]byte, receipt *KnowledgeReconcileReceipt) error {
	found, err := loadKnowledgeReplay(ctx, tx, project, command, digest, receipt)
	if err != nil || found {
		return err
	}
	if err = validateKnowledgePendingTx(ctx, tx, project, pending); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO flow_project_knowledge VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(project,candidate_id) DO UPDATE SET decision_generation=excluded.decision_generation,candidate_digest=excluded.candidate_digest,evidence_digest=excluded.evidence_digest,policy_digest=excluded.policy_digest,candidate=excluded.candidate,visibility=excluded.visibility,state=excluded.state,decision_identity=excluded.decision_identity WHERE excluded.decision_generation>flow_project_knowledge.decision_generation`, project, pending.CandidateID, pending.Generation, pending.CandidateDigest[:], pending.EvidenceDigest[:], pending.PolicyDigest, pending.Candidate, pending.Visibility, state, pending.Identity)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	receiptState := state
	if changed == 0 {
		receiptState = "superseded"
	}
	if _, err = tx.ExecContext(ctx, `UPDATE flow_knowledge_reconcile_pending SET state='reconciled' WHERE project=? AND identity=?`, project, pending.Identity); err != nil {
		return err
	}
	*receipt = KnowledgeReconcileReceipt{Identity: pending.Identity, State: receiptState}
	raw := canonicalJSON(receipt)
	_, err = tx.ExecContext(ctx, `INSERT INTO flow_knowledge_reconcile_receipts VALUES(?,?,?,?)`, project, command, digest[:], raw)
	return err
}

func loadKnowledgeReplay(ctx context.Context, tx *sql.Tx, project ProjectKey, command string, digest [32]byte, receipt *KnowledgeReconcileReceipt) (bool, error) {
	var stored, raw []byte
	err := tx.QueryRowContext(ctx, `SELECT payload_digest,result FROM flow_knowledge_reconcile_receipts WHERE project=? AND command_id=?`, project, command).Scan(&stored, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !equalDigest(stored, digest) || json.Unmarshal(raw, receipt) != nil {
		return false, ErrIdempotencyConflict
	}
	return true, nil
}

func validateKnowledgePendingTx(ctx context.Context, tx *sql.Tx, project ProjectKey, pending KnowledgeReconcilePending) error {
	var candidateID, policy, visibility, reviewRun, pendingState string
	var generation int64
	var decision LearningDecision
	var candidateDigest, evidenceDigest, candidate, resultDigest []byte
	err := tx.QueryRowContext(ctx, `SELECT candidate_id,decision_generation,candidate_digest,evidence_digest,review_decision,policy_digest,candidate,visibility,review_run,review_result_digest,state FROM flow_knowledge_reconcile_pending WHERE project=? AND identity=?`, project, pending.Identity).Scan(&candidateID, &generation, &candidateDigest, &evidenceDigest, &decision, &policy, &candidate, &visibility, &reviewRun, &resultDigest, &pendingState)
	if err != nil || pendingState != "pending" || candidateID != pending.CandidateID || generation != pending.Generation || decision != pending.Decision || policy != pending.PolicyDigest || string(candidate) != string(pending.Candidate) || visibility != pending.Visibility || reviewRun != pending.ReviewRun || !equalDigest(candidateDigest, pending.CandidateDigest) || !equalDigest(evidenceDigest, pending.EvidenceDigest) || !equalDigest(resultDigest, pending.ReviewResultDigest) {
		return errors.Join(ErrInvalidResult, err)
	}
	return nil
}
