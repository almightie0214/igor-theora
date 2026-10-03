package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

// WorkRecoveryPreflightStop is Studio's exact current no-worker-dispatch fact.
// Historical checkpoint contents and supervisor position cannot establish it.
type WorkRecoveryPreflightStop struct {
	SourceRun, AgentRun, TokenAssessment string
	ManifestDigest                       [32]byte
}

func readWorkRecoveryPreflightStop(ctx context.Context, tx *sql.Tx, m RunManifest) (*WorkRecoveryPreflightStop, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT result FROM studio_loops WHERE run_id=? AND state='terminal'`, m.ID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var result LoopResult
	if json.Unmarshal(raw, &result) != nil || result.Run != m.ID || result.ManifestDigest != m.Digest {
		return nil, ErrConflict
	}
	if !workRecoveryPreflightCandidate(result) {
		return nil, nil
	}
	return readWorkRecoveryPreflightAssessment(ctx, tx, m, result)
}

func workRecoveryPreflightCandidate(result LoopResult) bool {
	return result.Outcome == "budget_exhausted" && result.Output == nil && result.Budget != nil && result.Budget.Reason == "token_supervision_recovery_required" && result.Budget.TokenAssessment != ""
}

func readWorkRecoveryPreflightAssessment(ctx context.Context, tx *sql.Tx, m RunManifest, result LoopResult) (*WorkRecoveryPreflightStop, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT request FROM studio_token_assessments WHERE event=? AND run_id=?`, result.Budget.TokenAssessment, m.ID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var request budgetplan.Request
	if json.Unmarshal(raw, &request) != nil || !workRecoveryPreflightRequestMatches(m, result, request) {
		return nil, ErrConflict
	}
	q := m.Admission.Origin.WorkExecution
	if q == nil {
		return nil, ErrConflict
	}
	var workerDispatched bool
	// Common intents cover every provider adapter. Missing or malformed selection
	// lineage cannot turn an intent into an authenticated supervisory invocation.
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM studio_http_intents i WHERE json_extract(i.owner,'$.Studio.AgentRun')=? AND NOT EXISTS(
 SELECT 1 FROM studio_selections s JOIN studio_token_invocations a ON a.run_id=json_extract(s.owner,'$.Studio.AgentRun') AND a.invocation=s.invocation
 JOIN studio_call_operations o ON o.selection=s.id
	 WHERE s.id=i.selection AND json_extract(s.owner,'$.Studio.AgentRun')=json_extract(i.owner,'$.Studio.AgentRun') AND json_extract(s.receipt,'$.Binding.AgentRun')=json_extract(i.owner,'$.Studio.AgentRun')
	 AND json_extract(s.receipt,'$.Binding.Project')=? AND json_extract(s.receipt,'$.Binding.RunID')=?
 AND json_extract(i.evidence,'$.Operation.OperationID')=s.id
 AND json_extract(i.evidence,'$.Operation.Binding')=json_extract(s.receipt,'$.Binding')
 AND json_extract(o.receipt,'$.Binding')=json_extract(s.receipt,'$.Binding')))`, m.ID, q.Project, q.RunID).Scan(&workerDispatched)
	if err != nil || workerDispatched {
		return nil, err
	}
	return &WorkRecoveryPreflightStop{SourceRun: q.RunID, AgentRun: string(m.ID), TokenAssessment: request.ID, ManifestDigest: m.Digest}, nil
}

func workRecoveryPreflightRequestMatches(m RunManifest, result LoopResult, request budgetplan.Request) bool {
	return request.ID == result.Budget.TokenAssessment && request.ID == request.Identity() && request.Observation.Run == string(m.ID) && result.Run == m.ID && result.ManifestDigest == m.Digest
}
