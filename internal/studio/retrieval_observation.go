package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
)

const retrievalObservationSchemaSQL = `
CREATE TABLE IF NOT EXISTS studio_retrieval_observations(
 observation_id TEXT PRIMARY KEY,
 run_id TEXT NOT NULL REFERENCES studio_runs(run_id),
 invocation TEXT NOT NULL,
 source TEXT NOT NULL,
 revision BLOB NOT NULL CHECK(length(revision)=32),
 projection_digest BLOB NOT NULL CHECK(length(projection_digest)=32),
 range_start INTEGER NOT NULL CHECK(range_start>=0),
 range_end INTEGER NOT NULL CHECK(range_end>range_start),
 event_kind TEXT NOT NULL CHECK(event_kind IN ('selected','included','opened','reported_used','outcome_linked','miss')),
 evidence_sequence INTEGER NOT NULL UNIQUE REFERENCES studio_run_evidence(sequence),
 receipt BLOB NOT NULL CHECK(length(receipt)<=4096),
 UNIQUE(run_id,invocation,source,revision,projection_digest,range_start,range_end,event_kind));
CREATE TRIGGER IF NOT EXISTS studio_retrieval_observations_no_update BEFORE UPDATE ON studio_retrieval_observations BEGIN SELECT RAISE(ABORT,'immutable retrieval observation'); END;
CREATE TRIGGER IF NOT EXISTS studio_retrieval_observations_no_delete BEFORE DELETE ON studio_retrieval_observations BEGIN SELECT RAISE(ABORT,'immutable retrieval observation'); END;
`

type retrievalObservationKind string

const (
	retrievalSelected      retrievalObservationKind = "selected"
	retrievalIncluded      retrievalObservationKind = "included"
	retrievalOpened        retrievalObservationKind = "opened"
	retrievalReportedUsed  retrievalObservationKind = "reported_used"
	retrievalOutcomeLinked retrievalObservationKind = "outcome_linked"
	retrievalMiss          retrievalObservationKind = "miss"
)

const (
	EvidenceLearningSelected      EvidenceKind = "learning_selected"
	EvidenceLearningIncluded      EvidenceKind = "learning_included"
	EvidenceLearningOpened        EvidenceKind = "learning_opened"
	EvidenceLearningReportedUsed  EvidenceKind = "learning_reported_used"
	EvidenceLearningOutcomeLinked EvidenceKind = "learning_outcome_linked"
	EvidenceLearningMiss          EvidenceKind = "learning_miss"
)

type retrievalSelectionProof struct {
	QueryDigest [32]byte `json:"query_digest"`
	InputDigest [32]byte `json:"input_digest"`
	Cutoff      int      `json:"cutoff"`
	TokenBudget int      `json:"token_budget"`
}

// RetrievalObservation is bounded owner evidence. It identifies exact source
// bytes and lifecycle meaning but never stores source content or claims cause.
type RetrievalObservation struct {
	Reference             string                   `json:"reference"`
	Kind                  retrievalObservationKind `json:"kind"`
	Invocation            string                   `json:"invocation"`
	Source                string                   `json:"source"`
	Revision              [32]byte                 `json:"revision"`
	ProjectionDigest      [32]byte                 `json:"projection_digest"`
	Start                 int                      `json:"start"`
	End                   int                      `json:"end"`
	Selection             *retrievalSelectionProof `json:"selection,omitempty"`
	OwnerOutcomeReference string                   `json:"owner_outcome_reference,omitempty"`
	OwnerOutcomeDigest    [32]byte                 `json:"owner_outcome_digest,omitzero"`
}

func newRetrievalObservation(run AgentRunID, invocation string, binding InvocationRetrievalBinding, kind retrievalObservationKind) RetrievalObservation {
	identity, _ := json.Marshal(struct {
		Run              AgentRunID
		Invocation       string
		Source           string
		Revision         [32]byte
		ProjectionDigest [32]byte
		Start, End       int
		Kind             retrievalObservationKind
	}{run, invocation, binding.Source, binding.Revision, binding.ProjectionDigest, binding.Start, binding.End, kind})
	digest := sha256.Sum256(identity)
	return RetrievalObservation{
		Reference: "retrieval-observation-" + hex.EncodeToString(digest[:]), Kind: kind,
		Invocation: invocation, Source: binding.Source, Revision: binding.Revision,
		ProjectionDigest: binding.ProjectionDigest, Start: binding.Start, End: binding.End,
	}
}

func observationBinding(observation RetrievalObservation) InvocationRetrievalBinding {
	return InvocationRetrievalBinding{Source: observation.Source, Revision: observation.Revision, ProjectionDigest: observation.ProjectionDigest, Start: observation.Start, End: observation.End}
}

func retrievalEvidenceKind(kind retrievalObservationKind) EvidenceKind {
	switch kind {
	case retrievalSelected:
		return EvidenceLearningSelected
	case retrievalIncluded:
		return EvidenceLearningIncluded
	case retrievalOpened:
		return EvidenceLearningOpened
	case retrievalReportedUsed:
		return EvidenceLearningReportedUsed
	case retrievalOutcomeLinked:
		return EvidenceLearningOutcomeLinked
	case retrievalMiss:
		return EvidenceLearningMiss
	default:
		return ""
	}
}

func insertRetrievalObservationTx(ctx context.Context, tx *sql.Tx, run AgentRunID, observation RetrievalObservation) error {
	raw, err := json.Marshal(observation)
	if err != nil || len(raw) > 4096 || !validKey(observation.Reference) || !validKey(observation.Invocation) || !validProjectSourceHandle(observation.Source) || observation.Start < 0 || observation.End <= observation.Start || retrievalEvidenceKind(observation.Kind) == "" {
		return errors.Join(ErrConflict, err)
	}
	digest := sha256.Sum256(raw)
	var old []byte
	err = tx.QueryRowContext(ctx, `SELECT receipt FROM studio_retrieval_observations WHERE observation_id=?`, observation.Reference).Scan(&old)
	if err == nil {
		if string(old) != string(raw) {
			return ErrConflict
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	evidence, err := appendEvidenceTx(ctx, tx, EvidenceCommand{Run: run, Command: observation.Reference, Kind: retrievalEvidenceKind(observation.Kind), Invocation: observation.Invocation, Reference: observation.Reference, Digest: digest})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO studio_retrieval_observations VALUES(?,?,?,?,?,?,?,?,?,?,?)`, observation.Reference, run, observation.Invocation, observation.Source, observation.Revision[:], observation.ProjectionDigest[:], observation.Start, observation.End, observation.Kind, evidence.Sequence, raw)
	return err
}

func recordIncludedRetrievalTx(ctx context.Context, tx *sql.Tx, run AgentRunID, request InvocationRequest) error {
	for _, retrieval := range request.Retrieval {
		observation := newRetrievalObservation(run, request.ID, retrieval, retrievalIncluded)
		if observation.Reference != retrieval.Observation {
			if err := retainedRetrievalObservation(ctx, tx, run, retrieval); err != nil {
				return err
			}
			continue
		}
		if err := insertRetrievalObservationTx(ctx, tx, run, observation); err != nil {
			return err
		}
	}
	return nil
}

func loadRetrievalObservationTx(ctx context.Context, tx *sql.Tx, run AgentRunID, reference string) (RetrievalObservation, bool, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT receipt FROM studio_retrieval_observations WHERE observation_id=? AND run_id=?`, reference, run).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return RetrievalObservation{}, false, nil
	}
	var observation RetrievalObservation
	if err != nil || json.Unmarshal(raw, &observation) != nil || observation.Reference != reference {
		return RetrievalObservation{}, false, errors.Join(ErrConflict, err)
	}
	return observation, true, nil
}

func recordOpenedRetrievalTx(ctx context.Context, tx *sql.Tx, call ToolCall, result ToolResult) error {
	var read ProjectSourceRead
	if json.Unmarshal(result.Output, &read) != nil {
		return ErrConflict
	}
	binding := InvocationRetrievalBinding{Source: read.Source, Revision: read.Revision, ProjectionDigest: read.ProjectionDigest, Start: read.Start, End: read.End}
	opened := newRetrievalObservation(call.Run, call.Invocation, binding, retrievalOpened)
	if opened.Reference != read.Observation {
		return ErrConflict
	}
	if err := insertRetrievalObservationTx(ctx, tx, call.Run, opened); err != nil {
		return err
	}
	selected, found, err := selectedRetrievalForReadTx(ctx, tx, call.Run, opened)
	if err != nil || !found {
		return err
	}
	var included int
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM studio_retrieval_observations WHERE run_id=? AND invocation=? AND source=? AND revision=? AND projection_digest=? AND event_kind='included')`, call.Run, call.Invocation, opened.Source, opened.Revision[:], opened.ProjectionDigest[:]).Scan(&included)
	if err != nil || included != 0 {
		return err
	}
	miss := newRetrievalObservation(call.Run, call.Invocation, binding, retrievalMiss)
	miss.Selection = selected.Selection
	return insertRetrievalObservationTx(ctx, tx, call.Run, miss)
}

func selectedRetrievalForReadTx(ctx context.Context, tx *sql.Tx, run AgentRunID, opened RetrievalObservation) (RetrievalObservation, bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT receipt FROM studio_retrieval_observations WHERE run_id=? AND invocation=? AND source=? AND revision=? AND projection_digest=? AND event_kind='selected' AND range_start<=? AND range_end>=? ORDER BY observation_id LIMIT 2`, run, opened.Invocation, opened.Source, opened.Revision[:], opened.ProjectionDigest[:], opened.Start, opened.End)
	if err != nil {
		return RetrievalObservation{}, false, err
	}
	defer rows.Close()
	var selected RetrievalObservation
	var raw []byte
	if !rows.Next() {
		return selected, false, rows.Err()
	}
	if err = rows.Scan(&raw); err != nil || json.Unmarshal(raw, &selected) != nil || selected.Kind != retrievalSelected || selected.Selection == nil {
		return RetrievalObservation{}, false, errors.Join(ErrConflict, err)
	}
	if rows.Next() {
		return RetrievalObservation{}, false, ErrConflict
	}
	if err = rows.Err(); err != nil {
		return RetrievalObservation{}, false, err
	}
	matches, err := selectionProofMatchesCurrentContextTx(ctx, tx, run, selected)
	return selected, matches, err
}

func selectionProofMatchesCurrentContextTx(ctx context.Context, tx *sql.Tx, run AgentRunID, selected RetrievalObservation) (bool, error) {
	if selected.Selection == nil || selected.Selection.Cutoff != MaxProjectSourceHits || selected.Selection.TokenBudget != maxInvocationRetrievalTokens {
		return false, nil
	}
	var viewID string
	if err := tx.QueryRowContext(ctx, `SELECT view_id FROM studio_context_heads WHERE run_id=?`, run).Scan(&viewID); err != nil {
		return false, err
	}
	view, err := loadContextView(ctx, tx, run, viewID)
	if err != nil || view.Invocation == nil || view.Invocation.ID != selected.Invocation {
		return false, err
	}
	request := cloneInvocationRequest(*view.Invocation)
	stripInvocationRetrieval(&request)
	raw, err := json.Marshal(request)
	if err != nil || sha256.Sum256(raw) != selected.Selection.InputDigest {
		return false, err
	}
	var admission []byte
	if err = tx.QueryRowContext(ctx, `SELECT admission FROM studio_runs WHERE run_id=?`, run).Scan(&admission); err != nil {
		return false, err
	}
	var manifest RunManifest
	if err = decodeManifest(run, admission, &manifest); err != nil {
		return false, err
	}
	anchors, err := json.Marshal(retrievalAnchors(manifest, request))
	return err == nil && sha256.Sum256(anchors) == selected.Selection.QueryDigest, err
}

func recordLearningUseObservationsTx(ctx context.Context, tx *sql.Tx, submission ImplementationSubmission, use LearningUseReceipt) error {
	source, found, err := loadRetrievalObservationTx(ctx, tx, submission.AgentRun, use.Source.Reference)
	if err != nil {
		return err
	}
	if !found {
		return ErrConflict
	}
	if source.Kind != retrievalIncluded && source.Kind != retrievalOpened {
		return ErrConflict
	}
	binding := observationBinding(source)
	reported := newRetrievalObservation(submission.AgentRun, source.Invocation, binding, retrievalReportedUsed)
	return insertRetrievalObservationTx(ctx, tx, submission.AgentRun, reported)
}

func recordRetrievalOutcomeLinksTx(ctx context.Context, tx *sql.Tx, submission ImplementationSubmission) error {
	rows, err := tx.QueryContext(ctx, `SELECT receipt FROM studio_retrieval_observations WHERE run_id=? AND event_kind IN ('included','opened') ORDER BY observation_id`, submission.AgentRun)
	if err != nil {
		return err
	}
	var sources []RetrievalObservation
	for rows.Next() {
		var raw []byte
		var source RetrievalObservation
		if err = rows.Scan(&raw); err != nil || json.Unmarshal(raw, &source) != nil {
			return errors.Join(ErrConflict, err)
		}
		sources = append(sources, source)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	for _, source := range sources {
		linked := newRetrievalObservation(submission.AgentRun, source.Invocation, observationBinding(source), retrievalOutcomeLinked)
		linked.OwnerOutcomeReference = "implementation-submission/" + string(submission.AgentRun)
		linked.OwnerOutcomeDigest = submission.SubmissionDigest
		if err = insertRetrievalObservationTx(ctx, tx, submission.AgentRun, linked); err != nil {
			return err
		}
	}
	return nil
}
