package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"

	"database/sql"
	"encoding/json"
)

// InvocationDispatchEvidence is the provider-neutral request, event stream and
// settlement evidence. Adapter-private transport data lives alongside it.
type InvocationDispatchEvidence struct {
	CommonDigest, EvidenceDigest [32]byte
	Request                      InvocationRequest
	Events                       []InvocationEvent
	Result                       InvocationResult
	Mappings                     []NativeCallMapping
	NoDispatch                   bool
	WallMilliseconds             uint64 `json:",omitzero"`
}

// DispatchEvidence is a canonical event stream for the complete-response adapter:
// intent -> response (including usage), or intent -> unknown. Absence of a response
// after restart is unknown, never permission to replay. Body bytes are not journaled.
type DispatchEvidence struct {
	Dispatch      string
	Operation     CallOperation
	RequestDigest [32]byte
	Status        int
	Context       ContextObservation
	Binding       InvocationContextBinding
	Invocation    *InvocationDispatchEvidence `json:"-"`
	OAuth         *OAuthDispatchEvidence      `json:"-"`
}

type InvocationContextBinding struct {
	View             string
	StateRevision    string
	PagingGeneration uint64 `json:",omitzero"`
}

func contextBinding(view ContextView) InvocationContextBinding {
	return InvocationContextBinding{View: view.ID, StateRevision: activeWorkRevision(view.ActiveWork), PagingGeneration: view.PagingGeneration}
}

func (s *Store) validateInvocationContextBinding(ctx context.Context, lane LaneRef, run AgentRunID, binding InvocationContextBinding) error {
	if !validKey(binding.View) || !validActiveWorkRevision(binding.StateRevision) {
		return ErrConflict
	}
	return s.loopTransaction(ctx, func(tx *sql.Tx) error {
		return validateInvocationContextBindingTx(ctx, tx, lane, run, binding)
	})
}

func validateInvocationContextBindingTx(ctx context.Context, tx *sql.Tx, lane LaneRef, run AgentRunID, binding InvocationContextBinding) error {
	if err := checkRun(ctx, tx, lane, run); err != nil {
		return err
	}
	var headID string
	if err := tx.QueryRowContext(ctx, `SELECT view_id FROM studio_context_heads WHERE run_id=?`, run).Scan(&headID); err != nil {
		return err
	}
	head, err := loadContextView(ctx, tx, run, headID)
	if err != nil || contextBinding(head) != binding {
		return ErrConflict
	}
	return nil
}

// A missing response is unresolved until trusted provider evidence or a durable
// checkpoint retry disposition settles the local attempt. Keep this predicate
// shared by every admission fence so recovery does not depend on failure phase.
const unresolvedCallIntentPredicate = `r.dispatch IS NULL AND NOT EXISTS(
 SELECT 1 FROM studio_http_responses settlement WHERE settlement.dispatch=i.dispatch AND (
  (settlement.kind='confirmation' AND json_extract(settlement.evidence,'$.Effect') IN ('ended','not_dispatched'))
  OR settlement.kind='retry_disposition'))`

func (s *Store) saveDispatch(ctx context.Context, out DispatchEvidence) (err error) {
	// Auxiliary projection cannot change canonical completion or authorize retry.
	defer func() {
		if err == nil && out.OAuth != nil && out.OAuth.Quota != nil {
			_ = s.projectDispatchQuota(ctx, out.Dispatch)
		}
	}()
	raw, err := json.Marshal(out)
	if err != nil {
		return err
	}
	owner, err := s.callOwner(ctx, out.Operation.OperationID)
	if err != nil {
		return err
	}
	var prepared preparedRunLogBatch
	if owner.Kind == "studio" {
		prepared, err = prepareRunLogUpdate(owner.Studio.AgentRun, out.Dispatch, publicRunLogUpdate("dispatch/"+out.Dispatch+"/response", out.Operation.Binding.Invocation, "dispatch", out.Dispatch, "dispatch_update", "", publicDispatchStatus(out)))
		if err != nil {
			return err
		}
	}
	var publication runLogCommit
	return s.transactionAfterCommit(ctx, func(tx *sql.Tx) error {
		var old, digest []byte
		err := tx.QueryRowContext(ctx, `SELECT evidence,digest FROM studio_http_responses WHERE dispatch=? AND record_id='response'`, out.Dispatch).Scan(&old, &digest)
		if err == nil {
			if !bytes.Equal(old, raw) || !bytes.Equal(digest, responseDigest(raw)) {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err := validateCallResponseTx(ctx, tx, out); err != nil {
			return err
		}
		e := appendCallRecordTx(ctx, tx, out.Dispatch, "response", "response", raw)
		if e != nil {
			return e
		}
		if owner.Kind == "authoring" {
			return nil
		}
		if e = recordDispatchProjection(ctx, tx, out.Operation.Binding, "response", EvidenceInvocation, raw); e != nil {
			return e
		}
		if out.Invocation != nil {
			if e = saveInvocationMeter(ctx, tx, out, "response", "studio-response:"+out.Dispatch+"/response"); e != nil {
				return e
			}
		}
		return publication.appendPreparedTx(ctx, tx, prepared)
	}, func() { publication.publishLocked(s) })
}

func publicDispatchStatus(out DispatchEvidence) string {
	if out.Invocation == nil {
		return "recorded"
	}
	switch {
	case out.Invocation.NoDispatch:
		return "not_dispatched"
	case out.OAuth != nil && out.OAuth.StreamFailure != nil:
		return "interrupted"
	case out.OAuth != nil && out.OAuth.HTTPError != nil:
		return "failed"
	case out.Invocation.Result.Terminal.Reason != "":
		return out.Invocation.Result.Terminal.Reason
	default:
		return "recorded"
	}
}

// DispatchEvidence enforces the same private Lane boundary as manifest queries.
func (s *Store) DispatchEvidence(ctx context.Context, lane LaneRef, run AgentRunID, dispatch string) (DispatchEvidence, error) {
	out, _, err := s.dispatchEvidence(ctx, lane, run, dispatch)
	return out, err
}

// Read the response-presence bit with its payload in the same owner snapshot.
func (s *Store) dispatchEvidence(ctx context.Context, lane LaneRef, run AgentRunID, dispatch string) (out DispatchEvidence, response bool, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if e := checkRun(ctx, tx, lane, run); e != nil {
			return e
		}
		var raw []byte
		if e := tx.QueryRowContext(ctx, `SELECT COALESCE(r.evidence,i.evidence),r.dispatch IS NOT NULL FROM studio_http_intents i LEFT JOIN studio_http_responses r ON r.dispatch=i.dispatch AND r.kind='response' WHERE i.dispatch=? AND json_extract(i.owner,'$.Studio.AgentRun')=?`, dispatch, run).Scan(&raw, &response); e != nil {
			return e
		}
		return json.Unmarshal(raw, &out)
	})
	return
}

// Credentials are resolved only inside the HTTP boundary after durable intent.

func responseDigest(raw []byte) []byte { d := sha256.Sum256(raw); return d[:] }
