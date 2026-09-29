package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

func retainedRetrievalObservation(ctx context.Context, tx *sql.Tx, run AgentRunID, binding InvocationRetrievalBinding) error {
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT o.receipt FROM studio_retrieval_observations o
 JOIN studio_session_attempts source ON source.run_id=o.run_id
 JOIN studio_session_attempts current ON current.session_id=source.session_id AND current.run_id=?
 WHERE o.observation_id=? AND o.event_kind='included'`, run, binding.Observation).Scan(&raw)
	if err != nil {
		return err
	}
	var observation RetrievalObservation
	if json.Unmarshal(raw, &observation) != nil || observation.Source != binding.Source || observation.Revision != binding.Revision || observation.ProjectionDigest != binding.ProjectionDigest || observation.Start != binding.Start || observation.End != binding.End {
		return ErrConflict
	}
	return nil
}

// A locally prepared/no-send input has never been included in an HTTP intent.
// It may acquire the new invocation's first-inclusion identity. Delivered H
// always keeps the original binding and expression, including after paging.
func (s *Store) prepareRetrievalHistory(ctx context.Context, run AgentRunID, request *InvocationRequest) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		for i, binding := range request.Retrieval {
			var found bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM studio_retrieval_observations WHERE observation_id=? AND event_kind='included')`, binding.Observation).Scan(&found); err != nil {
				return err
			}
			if found {
				if err := retainedRetrievalObservation(ctx, tx, run, binding); err != nil {
					return err
				}
				continue
			}
			binding.Observation = newRetrievalObservation(run, request.ID, binding, retrievalIncluded).Reference
			if err := replaceUnsentRetrieval(request, binding); err != nil {
				return err
			}
			request.Retrieval[i] = binding
		}
		return nil
	})
}

func replaceUnsentRetrieval(request *InvocationRequest, binding InvocationRetrievalBinding) error {
	for i, item := range request.Content {
		if item.ID != binding.ContentID {
			continue
		}
		var envelope invocationRetrievalEnvelope
		raw := strings.TrimSuffix(strings.TrimPrefix(item.Text, retrievalOpen), retrievalClose)
		if json.Unmarshal([]byte(raw), &envelope) != nil {
			return ErrConflict
		}
		text, err := encodeInvocationRetrieval(binding, envelope.Evidence)
		if err != nil {
			return err
		}
		request.Content[i].Text = text
		return nil
	}
	return ErrConflict
}
