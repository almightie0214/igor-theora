package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

type LearningEvidenceReference struct {
	Run        AgentRunID
	Sequence   int64
	Kind       EvidenceKind
	Reference  string
	Digest     [32]byte
	Visibility Visibility
}

type LearningCandidateReceipt struct {
	ID                   string
	Digest               [32]byte
	SourceResponseDigest [32]byte
	Candidate            LearningCandidate
	Evidence             []LearningEvidenceReference
	Counterevidence      []LearningEvidenceReference
	Visibility           Visibility
}

func LearningEvidenceDigest(receipt LearningCandidateReceipt) [32]byte {
	raw, _ := json.Marshal(struct {
		Evidence        []LearningEvidenceReference
		Counterevidence []LearningEvidenceReference
	}{receipt.Evidence, receipt.Counterevidence})
	return sha256.Sum256(raw)
}

type LearningUseReceipt struct {
	ID                   string
	SourceResponseDigest [32]byte
	Source               LearningEvidenceReference
}

func (s *Store) sealLearningSidecars(ctx context.Context, m RunManifest, terminal LoopResult) (candidates []LearningCandidateReceipt, uses []LearningUseReceipt, diagnostics []LearningSidecarDiagnostic, err error) {
	if terminal.Output == nil {
		return nil, nil, nil, nil
	}
	diagnostics = append(diagnostics, terminal.Output.LearningDiagnostics...)
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		for i, candidate := range terminal.Output.LearningCandidates {
			sealed, issue, err := sealLearningCandidate(ctx, tx, m.ID, terminal.OutputDigest, i, candidate)
			if err != nil {
				return err
			}
			if issue != "" {
				diagnostics = append(diagnostics, LearningSidecarDiagnostic{Path: fmt.Sprintf("$.learning_candidates[%d]", i), Reason: issue, ResponseDigest: terminal.OutputDigest})
				continue
			}
			candidates = append(candidates, sealed)
		}
		for i, ref := range terminal.Output.LearningUseRefs {
			source, found, err := resolveLearningEvidence(ctx, tx, m.ID, ref)
			if err != nil {
				return err
			}
			observation, observed, err := loadRetrievalObservationTx(ctx, tx, m.ID, ref)
			if err != nil {
				return err
			}
			validObservation := observed && (observation.Kind == retrievalIncluded && source.Kind == EvidenceLearningIncluded || observation.Kind == retrievalOpened && source.Kind == EvidenceLearningOpened)
			if !found || !validObservation {
				diagnostics = append(diagnostics, LearningSidecarDiagnostic{Path: fmt.Sprintf("$.learning_use_refs[%d]", i), Reason: "reference is not an owner-issued included or opened receipt", ResponseDigest: terminal.OutputDigest})
				continue
			}
			uses = append(uses, newLearningUseReceipt(m.ID, terminal.OutputDigest, i, source))
		}
		return nil
	})
	return candidates, uses, diagnostics, err
}

func sealLearningCandidate(ctx context.Context, tx *sql.Tx, run AgentRunID, response [32]byte, ordinal int, candidate LearningCandidate) (LearningCandidateReceipt, string, error) {
	evidence, missing, err := resolveLearningEvidenceList(ctx, tx, run, candidate.EvidenceRefs)
	if err != nil || missing != "" {
		return LearningCandidateReceipt{}, missing, err
	}
	counterevidence, missing, err := resolveLearningEvidenceList(ctx, tx, run, candidate.CounterevidenceRefs)
	if err != nil || missing != "" {
		return LearningCandidateReceipt{}, missing, err
	}
	visibility := Private
	if shared, err := learningScopeReadableTx(ctx, tx, run); err != nil {
		return LearningCandidateReceipt{}, "", err
	} else if shared {
		visibility = Shared
	}
	for _, source := range append(slices.Clone(evidence), counterevidence...) {
		if source.Visibility == Private {
			visibility = Private
		}
	}
	payload := struct {
		Candidate       LearningCandidate
		Evidence        []LearningEvidenceReference
		Counterevidence []LearningEvidenceReference
	}{candidate, evidence, counterevidence}
	raw, err := json.Marshal(payload)
	if err != nil {
		return LearningCandidateReceipt{}, "", err
	}
	digest := sha256.Sum256(raw)
	identity, err := json.Marshal(struct {
		Run      AgentRunID
		Response [32]byte
		Ordinal  int
		Digest   [32]byte
	}{run, response, ordinal, digest})
	if err != nil {
		return LearningCandidateReceipt{}, "", err
	}
	id := sha256.Sum256(identity)
	return LearningCandidateReceipt{ID: "learning-" + hex.EncodeToString(id[:]), Digest: digest, SourceResponseDigest: response, Candidate: candidate, Evidence: evidence, Counterevidence: counterevidence, Visibility: visibility}, "", nil
}

func resolveLearningEvidenceList(ctx context.Context, tx *sql.Tx, run AgentRunID, refs []string) ([]LearningEvidenceReference, string, error) {
	out := make([]LearningEvidenceReference, 0, len(refs))
	for _, ref := range refs {
		source, found, err := resolveLearningEvidence(ctx, tx, run, ref)
		if err != nil {
			return nil, "", err
		}
		if !found {
			return nil, "reference is not owner-issued evidence for this Run", nil
		}
		out = append(out, source)
	}
	return out, "", nil
}

// Current Run evidence is verifiable but has no wider publication grant, so it
// is private. Later source resolvers may add narrower owner projections without
// treating a model-supplied handle as authority.
func resolveLearningEvidence(ctx context.Context, tx *sql.Tx, run AgentRunID, ref string) (LearningEvidenceReference, bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT sequence,kind,digest FROM studio_run_evidence WHERE run_id=? AND reference=? ORDER BY sequence LIMIT 2`, run, ref)
	if err != nil {
		return LearningEvidenceReference{}, false, err
	}
	defer rows.Close()
	var out LearningEvidenceReference
	var digest []byte
	if !rows.Next() {
		return out, false, rows.Err()
	}
	out.Run, out.Reference, out.Visibility = run, ref, Private
	if err = rows.Scan(&out.Sequence, &out.Kind, &digest); err != nil {
		return LearningEvidenceReference{}, false, err
	}
	if rows.Next() || len(digest) != sha256.Size {
		return LearningEvidenceReference{}, false, nil
	}
	copy(out.Digest[:], digest)
	if out.Kind == EvidenceLearningIncluded || out.Kind == EvidenceLearningOpened {
		var readable bool
		err = tx.QueryRowContext(ctx, `SELECT s.project_readable FROM studio_retrieval_observations o JOIN studio_runs r ON r.run_id=o.run_id JOIN studio_project_sources s ON s.source_id=o.source AND s.project=r.project JOIN studio_project_source_heads h ON h.project=s.project AND h.kind=s.kind AND h.lineage=s.lineage AND h.source_id=s.source_id AND h.revision=s.revision AND h.state='available' WHERE o.observation_id=? AND o.run_id=? AND o.revision=s.revision AND o.projection_digest=s.projection_digest`, ref, run).Scan(&readable)
		if errors.Is(err, sql.ErrNoRows) {
			return out, true, nil
		}
		if err != nil {
			return LearningEvidenceReference{}, false, err
		}
		if readable {
			out.Visibility = Shared
		}
	}
	return out, true, rows.Err()
}

func LearningScopeLineage(run AgentRunID) string {
	return "learning-scope-" + string(run)
}

func learningScopeReadableTx(ctx context.Context, tx *sql.Tx, run AgentRunID) (bool, error) {
	var readable bool
	err := tx.QueryRowContext(ctx, `SELECT s.project_readable FROM studio_runs r JOIN studio_project_sources s ON s.project=r.project AND s.kind='work' AND s.lineage=? JOIN studio_project_source_heads h ON h.project=s.project AND h.kind=s.kind AND h.lineage=s.lineage AND h.source_id=s.source_id AND h.revision=s.revision AND h.state='available' WHERE r.run_id=?`, LearningScopeLineage(run), run).Scan(&readable)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return readable, err
}

func newLearningUseReceipt(run AgentRunID, response [32]byte, ordinal int, source LearningEvidenceReference) LearningUseReceipt {
	raw, _ := json.Marshal(struct {
		Run      AgentRunID
		Response [32]byte
		Ordinal  int
		Source   LearningEvidenceReference
	}{run, response, ordinal, source})
	id := sha256.Sum256(raw)
	return LearningUseReceipt{ID: "learning-use-" + hex.EncodeToString(id[:]), SourceResponseDigest: response, Source: source}
}

func validateLearningReceiptIdentity(receipt LearningCandidateReceipt) bool {
	if receipt.ID == "" || receipt.Digest == ([32]byte{}) || receipt.SourceResponseDigest == ([32]byte{}) || (receipt.Visibility != Private && receipt.Visibility != Shared) {
		return false
	}
	payload := struct {
		Candidate       LearningCandidate
		Evidence        []LearningEvidenceReference
		Counterevidence []LearningEvidenceReference
	}{receipt.Candidate, receipt.Evidence, receipt.Counterevidence}
	raw, err := json.Marshal(payload)
	return err == nil && sha256.Sum256(raw) == receipt.Digest
}

func EncodeLearningCandidateProjection(receipt LearningCandidateReceipt) ([]byte, error) {
	if !validateLearningReceiptIdentity(receipt) {
		return nil, ErrConflict
	}
	return json.Marshal(receipt.Candidate)
}
