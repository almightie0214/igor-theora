package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

const (
	CallPurposeWorker           = "worker"
	CallPurposeTokenSupervision = "token_supervision"
)

// CallOperationEvidence is Studio's read-only projection of one exact model
// operation. It derives from Studio-owned immutable records and grants no
// dispatch, retry, settlement, or acceptance authority.
type CallOperationEvidence struct {
	AgentRun                     AgentRunID
	Invocation, Dispatch         string
	Account                      AccountID
	Route                        SelectionRoute
	Purpose, Outcome, Reference  string
	Intent, Response             bool
	IntentDigest, ResponseDigest [32]byte
	SourceDigest                 [32]byte
	Usage                        *InvocationUsage   `json:",omitempty"`
	Records                      []CallRecordDetail `json:",omitempty"`
	Digest                       [32]byte
}

// CallOperationEvidence classifies durable Studio facts without replaying the
// transport, meter, retry, or settlement writers.
func (s *Store) CallOperationEvidence(ctx context.Context, lane LaneRef, run AgentRunID, dispatch string) (out CallOperationEvidence, err error) {
	if !validKey(dispatch) {
		return out, ErrConflict
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if err := checkRun(ctx, tx, lane, run); err != nil {
			return err
		}
		out, err = callOperationEvidence(ctx, tx, run, dispatch, nil)
		return err
	})
	if err != nil {
		return CallOperationEvidence{}, err
	}
	out.Digest = callOperationDigest(out)
	return out, nil
}

// CallOperationEvidenceForRun returns every classified worker, retry,
// correction, and supervisor operation in immutable selection order.
func (s *Store) CallOperationEvidenceForRun(ctx context.Context, lane LaneRef, run AgentRunID) (out []CallOperationEvidence, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if err := checkRun(ctx, tx, lane, run); err != nil {
			return err
		}
		var err error
		out, err = callOperationEvidenceForRunTx(ctx, tx, run)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func callOperationEvidence(ctx context.Context, tx *sql.Tx, run AgentRunID, dispatch string, budget *BudgetSummary) (out CallOperationEvidence, err error) {
	out, err = callIntentOperationEvidence(ctx, tx, run, dispatch)
	if errors.Is(err, sql.ErrNoRows) {
		out, err = callRejectedOperationEvidence(ctx, tx, run, dispatch, budget)
	}
	if errors.Is(err, sql.ErrNoRows) {
		out, err = callSelectedOperationEvidence(ctx, tx, run, dispatch)
	}
	return out, err
}

func callOperationEvidenceForRunTx(ctx context.Context, tx *sql.Tx, run AgentRunID) ([]CallOperationEvidence, error) {
	rows, err := tx.QueryContext(ctx, `SELECT json_extract(receipt,'$.Binding.Dispatch') FROM studio_selections WHERE json_extract(owner,'$.Studio.AgentRun')=? ORDER BY rowid`, run)
	if err != nil {
		return nil, err
	}
	var dispatches []string
	for rows.Next() {
		var dispatch string
		if err := rows.Scan(&dispatch); err != nil {
			rows.Close()
			return nil, err
		}
		dispatches = append(dispatches, dispatch)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	_, budget, err := loadCallBudget(ctx, tx, run)
	if err != nil {
		return nil, err
	}
	out := make([]CallOperationEvidence, 0, len(dispatches))
	for _, dispatch := range dispatches {
		operation, err := callOperationEvidence(ctx, tx, run, dispatch, &budget)
		if err != nil {
			return nil, err
		}
		operation.Digest = callOperationDigest(operation)
		out = append(out, operation)
	}
	return out, nil
}

func callIntentOperationEvidence(ctx context.Context, tx *sql.Tx, run AgentRunID, dispatch string) (CallOperationEvidence, error) {
	var selectedRaw, intentRaw, responseRaw, responseDigestRaw []byte
	err := tx.QueryRowContext(ctx, `SELECT s.receipt,i.evidence,COALESCE(r.evidence,X''),COALESCE(r.digest,X'')
 FROM studio_http_intents i JOIN studio_selections s ON s.id=i.selection
 LEFT JOIN studio_http_responses r ON r.dispatch=i.dispatch AND r.kind='response'
 WHERE json_extract(i.owner,'$.Studio.AgentRun')=? AND i.dispatch=?`, run, dispatch).Scan(&selectedRaw, &intentRaw, &responseRaw, &responseDigestRaw)
	if err != nil {
		return CallOperationEvidence{}, err
	}
	var selected SelectionReceipt
	var intent DispatchEvidence
	if json.Unmarshal(selectedRaw, &selected) != nil || json.Unmarshal(intentRaw, &intent) != nil {
		return CallOperationEvidence{}, ErrConflict
	}
	out, err := callOperationIdentity(run, dispatch, selected, intent)
	if err != nil {
		return CallOperationEvidence{}, err
	}
	out.Intent = true
	out.IntentDigest = sha256.Sum256(intentRaw)
	out.SourceDigest = out.IntentDigest
	out.Outcome = "effect_unknown"
	out.Reference = "dispatch/" + dispatch + "/intent"
	if err := applyCallOperationResponse(ctx, tx, intent, responseRaw, responseDigestRaw, &out); err != nil {
		return CallOperationEvidence{}, err
	}
	if err := applyCallOperationRecords(ctx, tx, run, &out); err != nil {
		return CallOperationEvidence{}, err
	}
	return out, nil
}

func applyCallOperationResponse(ctx context.Context, tx *sql.Tx, intent DispatchEvidence, raw, digest []byte, out *CallOperationEvidence) error {
	if len(raw) == 0 {
		return nil
	}
	if len(digest) != sha256.Size || !bytes.Equal(digest, responseDigest(raw)) {
		return ErrConflict
	}
	var response DispatchEvidence
	if json.Unmarshal(raw, &response) != nil || !sameCallOperation(intent, response) {
		return ErrConflict
	}
	if err := validateOriginalCallFacts(ctx, tx, response); err != nil {
		return err
	}
	out.Response = true
	copy(out.ResponseDigest[:], digest)
	out.SourceDigest = out.ResponseDigest
	out.Outcome = responseOutcome(response)
	out.Reference = "studio-response:" + out.Dispatch + "/response"
	return nil
}

func applyCallOperationRecords(ctx context.Context, tx *sql.Tx, run AgentRunID, out *CallOperationEvidence) error {
	var err error
	out.Records, err = callRecords(ctx, tx, out.Dispatch)
	if err != nil {
		return err
	}
	for _, record := range out.Records {
		if record.Kind == "confirmation" && (record.Effect == "ended" || record.Effect == "not_dispatched") {
			out.Outcome = "terminated"
			if record.Effect == "not_dispatched" {
				out.Outcome = "not_dispatched"
			}
			out.Reference = record.EvidenceReference
		}
	}
	meter, found, err := callOperationMeter(ctx, tx, run, out.Invocation)
	if err != nil {
		return err
	}
	if found {
		purpose, purposeErr := callMeterPurpose(meter.Purpose)
		if purposeErr != nil {
			return purposeErr
		}
		if purpose != out.Purpose {
			return ErrConflict
		}
		usage := meter.Usage
		out.Usage = &usage
	} else if out.Response && out.Outcome != "not_dispatched" {
		return ErrConflict
	}
	return nil
}

func callRejectedOperationEvidence(ctx context.Context, tx *sql.Tx, run AgentRunID, dispatch string, budget *BudgetSummary) (CallOperationEvidence, error) {
	action, err := callNoDispatchAction(ctx, tx, run, dispatch, budget)
	if err != nil {
		return CallOperationEvidence{}, err
	}
	reservation := action.Operation
	var selectedRaw []byte
	err = tx.QueryRowContext(ctx, `SELECT receipt FROM studio_selections WHERE id=? AND json_extract(owner,'$.Studio.AgentRun')=?`, reservation.Binding.CommandID, run).Scan(&selectedRaw)
	if err != nil {
		return CallOperationEvidence{}, err
	}
	var selected SelectionReceipt
	if json.Unmarshal(selectedRaw, &selected) != nil || invalidRejectedOperation(reservation, selected, run, dispatch) {
		return CallOperationEvidence{}, ErrConflict
	}
	binding := selected.Binding
	reference := action.EvidenceRef
	id, found := strings.CutPrefix(reference, "studio-context:")
	if !found || !validKey(id) {
		return CallOperationEvidence{}, ErrConflict
	}
	view, err := loadContextView(ctx, tx, run, id)
	if err != nil || invalidRejectedView(view, reservation, dispatch) {
		return CallOperationEvidence{}, ErrConflict
	}
	out := CallOperationEvidence{AgentRun: run, Invocation: binding.Invocation, Dispatch: dispatch, Account: AccountID(binding.Route.Account), Route: binding.Route, Outcome: "not_dispatched", Reference: reference, Purpose: CallPurposeWorker}
	if view.Invocation != nil {
		if view.Invocation.ID != binding.Invocation {
			return CallOperationEvidence{}, ErrConflict
		}
		out.Purpose = callRequestPurpose(*view.Invocation)
	}
	raw, _ := json.Marshal(contextRejectionEvidence(view))
	out.SourceDigest = sha256.Sum256(raw)
	return out, nil
}

func callSelectedOperationEvidence(ctx context.Context, tx *sql.Tx, run AgentRunID, dispatch string) (CallOperationEvidence, error) {
	var id string
	var invocation, selectedDispatch string
	var attempt uint32
	var raw, operationRaw []byte
	err := tx.QueryRowContext(ctx, `SELECT s.id,s.invocation,s.dispatch,s.attempt,s.receipt,o.receipt FROM studio_selections s JOIN studio_call_operations o ON o.selection=s.id WHERE json_extract(s.owner,'$.Studio.AgentRun')=? AND json_extract(s.receipt,'$.Binding.Dispatch')=? AND NOT EXISTS(SELECT 1 FROM studio_http_intents i WHERE i.selection=s.id)`, run, dispatch).Scan(&id, &invocation, &selectedDispatch, &attempt, &raw, &operationRaw)
	if err != nil {
		return CallOperationEvidence{}, err
	}
	var selected SelectionReceipt
	var operation CallOperation
	if json.Unmarshal(raw, &selected) != nil || json.Unmarshal(operationRaw, &operation) != nil || selected.ID != id || operation.OperationID != id || operation.Binding != selected.Binding || selected.Binding.AgentRun != string(run) || selected.Binding.Invocation != selectionAttemptIdentity(invocation, attempt) || selected.Binding.Dispatch != selectionAttemptIdentity(selectedDispatch, attempt) || selected.Binding.Dispatch != dispatch {
		return CallOperationEvidence{}, ErrConflict
	}
	var supervisor bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM studio_token_invocations WHERE run_id=? AND invocation=?)`, run, invocation).Scan(&supervisor); err != nil {
		return CallOperationEvidence{}, err
	}
	purpose := CallPurposeWorker
	if supervisor {
		purpose = CallPurposeTokenSupervision
	}
	return CallOperationEvidence{
		AgentRun: run, Invocation: selected.Binding.Invocation, Dispatch: dispatch,
		Account: AccountID(selected.Binding.Route.Account), Route: selected.Binding.Route,
		Purpose: purpose, Outcome: "not_dispatched", Reference: "studio-selection:" + selected.ID,
		SourceDigest: sha256.Sum256(raw),
	}, nil
}

func invalidRejectedOperation(operation CallOperation, selected SelectionReceipt, run AgentRunID, dispatch string) bool {
	for _, invalid := range []bool{operation.OperationID == "", operation.Binding != selected.Binding, selected.Binding.AgentRun != string(run), selected.Binding.Dispatch != dispatch} {
		if invalid {
			return true
		}
	}
	return false
}

func invalidRejectedView(view ContextView, operation CallOperation, dispatch string) bool {
	return view.Rejected == nil || view.Rejected.Dispatch != dispatch || view.Rejected.Operation != operation
}

func callOperationIdentity(run AgentRunID, dispatch string, selected SelectionReceipt, intent DispatchEvidence) (CallOperationEvidence, error) {
	binding := selected.Binding
	if binding.AgentRun != string(run) || binding.Dispatch != dispatch || binding.Invocation == "" || intent.Dispatch != dispatch || intent.Operation.Binding != binding || intent.Invocation == nil || intent.Invocation.Request.ID != binding.Invocation || intent.Invocation.Request.Scope.Provider != binding.Route.Provider || intent.Invocation.Request.Scope.Model != binding.Route.Model {
		return CallOperationEvidence{}, ErrConflict
	}
	if intent.OAuth != nil && string(intent.OAuth.Grant.Account) != binding.Route.Account {
		return CallOperationEvidence{}, ErrConflict
	}
	return CallOperationEvidence{AgentRun: run, Invocation: binding.Invocation, Dispatch: dispatch, Account: AccountID(binding.Route.Account), Route: binding.Route, Purpose: callRequestPurpose(intent.Invocation.Request)}, nil
}

func sameCallOperation(intent, response DispatchEvidence) bool {
	if response.Invocation == nil || intent.Invocation == nil || (response.OAuth == nil) != (intent.OAuth == nil) {
		return false
	}
	if intent.OAuth != nil && (response.OAuth.Grant != intent.OAuth.Grant || response.OAuth.WireDigest != intent.OAuth.WireDigest) {
		return false
	}
	return response.Dispatch == intent.Dispatch && response.Operation == intent.Operation && response.RequestDigest == intent.RequestDigest && response.Binding == intent.Binding && response.Invocation.Request.ID == intent.Invocation.Request.ID && response.Invocation.CommonDigest == intent.Invocation.CommonDigest
}

func callOperationMeter(ctx context.Context, tx *sql.Tx, run AgentRunID, invocation string) (InvocationMeterReceipt, bool, error) {
	_, budget, err := loadCallBudget(ctx, tx, run)
	if err != nil {
		return InvocationMeterReceipt{}, false, err
	}
	var found *InvocationMeterReceipt
	for i := range budget.InvocationMeters {
		if budget.InvocationMeters[i].Invocation != invocation {
			continue
		}
		if found != nil {
			return InvocationMeterReceipt{}, false, ErrConflict
		}
		found = &budget.InvocationMeters[i]
	}
	if found == nil {
		return InvocationMeterReceipt{}, false, nil
	}
	return *found, true, nil
}

func callNoDispatchAction(ctx context.Context, tx *sql.Tx, run AgentRunID, dispatch string, budget *BudgetSummary) (SettlementAction, error) {
	if budget == nil {
		_, loaded, err := loadCallBudget(ctx, tx, run)
		if err != nil {
			return SettlementAction{}, err
		}
		budget = &loaded
	}
	var found *SettlementAction
	for _, action := range budget.SettlementActions {
		if action.Operation.Binding.Dispatch != dispatch || action.Outcome != "not_dispatched" {
			continue
		}
		if found != nil || action.Digest != action.payloadDigest() {
			return SettlementAction{}, ErrConflict
		}
		copy := action
		found = &copy
	}
	if found == nil {
		return SettlementAction{}, sql.ErrNoRows
	}
	return *found, nil
}

func callRequestPurpose(request InvocationRequest) string {
	if request.OutputContract == "token_assessment" {
		return CallPurposeTokenSupervision
	}
	return CallPurposeWorker
}

func callMeterPurpose(purpose string) (string, error) {
	switch purpose {
	case "":
		return CallPurposeWorker, nil
	case CallPurposeTokenSupervision:
		return purpose, nil
	default:
		return "", ErrConflict
	}
}

func callOperationDigest(out CallOperationEvidence) [32]byte {
	out.Digest = [32]byte{}
	raw, _ := json.Marshal(out)
	return sha256.Sum256(raw)
}
