package studio

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
)

// CallRecordDetail exposes reference/measurement facts without copying private
// requests, grants, protected continuation or original response bodies.
type CallRecordDetail struct {
	ID, Kind, Source, Effect, EvidenceReference string
	Sequence                                    int64
	Digest                                      []byte
	Usage                                       *InvocationUsage
	Recovery                                    *CallRecoveryDetail         `json:",omitempty"`
	Submission                                  *SubmissionProcessingResult `json:",omitempty"`
}

type CallRecoveryDetail struct {
	Purpose, Action, Reason, NextAction string
	EstimatedTokens                     uint64
	ChargeBasis                         string
	Capabilities                        InvocationRecoveryCapabilities
}

func callRecords(ctx context.Context, tx *sql.Tx, dispatch string) (out []CallRecordDetail, err error) {
	rows, err := tx.QueryContext(ctx, `SELECT record_id,sequence,kind,digest,evidence FROM studio_http_responses WHERE dispatch=? ORDER BY sequence`, dispatch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r CallRecordDetail
		var raw []byte
		if err := rows.Scan(&r.ID, &r.Sequence, &r.Kind, &r.Digest, &raw); err != nil {
			return nil, err
		}
		if !bytes.Equal(r.Digest, responseDigest(raw)) {
			return nil, ErrConflict
		}
		if r.Kind == "confirmation" {
			var c CallConfirmation
			if err := json.Unmarshal(raw, &c); err != nil {
				return nil, err
			}
			r.Source, r.Effect, r.EvidenceReference = c.Source, c.Effect, c.EvidenceReference
			r.Usage = &c.Usage
		}
		if r.Kind == "pre_intent_no_send" {
			r.Source, r.Effect, r.EvidenceReference = "local_call_writer", "not_dispatched", "studio-response:"+dispatch+"/"+r.ID
		}
		if r.Kind == "retry_disposition" || r.Kind == "recovery_decision" {
			var d checkpointRetryDisposition
			if err := json.Unmarshal(raw, &d); err != nil {
				return nil, err
			}
			r.Recovery = &CallRecoveryDetail{d.Purpose, d.Action, d.Reason, d.NextAction, d.Charge.Tokens, d.Charge.Basis, d.Capabilities}
			r.Source, r.Effect = "durable_checkpoint", "unknown"
			if r.Kind == "retry_disposition" {
				r.Effect = "abandoned"
			}
			r.EvidenceReference = "studio-response:" + dispatch + "/" + r.ID
		}
		if r.Kind == "submission_processing" {
			r.Submission = &SubmissionProcessingResult{}
			if err := json.Unmarshal(raw, r.Submission); err != nil {
				return nil, err
			}
			r.Source, r.Effect, r.EvidenceReference = "admitted_role_contract", "none", r.Submission.Response
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) queryCallRecords(ctx context.Context, lane LaneRef, run AgentRunID, dispatch string) (out []CallRecordDetail, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if err := checkRun(ctx, tx, lane, run); err != nil {
			return err
		}
		var owned bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM studio_http_intents WHERE json_extract(owner,'$.Studio.AgentRun')=? AND dispatch=?)`, run, dispatch).Scan(&owned); err != nil {
			return err
		}
		if !owned {
			return ErrConflict
		}
		var err error
		out, err = callRecords(ctx, tx, dispatch)
		return err
	})
	return
}

func applyCallConfirmations(ctx context.Context, tx *sql.Tx, item *SelectionObservation) error {
	records, err := callRecords(ctx, tx, item.Dispatch)
	if err != nil {
		return err
	}
	for _, r := range records {
		if r.Kind != "confirmation" && r.Kind != "pre_intent_no_send" {
			continue
		}
		if r.Effect == "ended" || r.Effect == "not_dispatched" {
			item.Effect = r.Effect
		}
		if r.Usage != nil {
			var prior InvocationUsage
			if item.Usage != nil {
				prior = *item.Usage
			}
			merged, err := mergeInvocationUsage(prior, *r.Usage)
			if err != nil {
				return err
			}
			item.Usage = &merged
		}
	}
	return nil
}
