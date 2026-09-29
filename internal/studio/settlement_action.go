package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
)

// SettlementAction is Studio's immutable classification of one call outcome.
type SettlementAction struct {
	ID, RecordID, Outcome, EvidenceRef string
	Operation                          CallOperation
	Reconcile                          bool
	Digest                             [32]byte
}

func (a SettlementAction) payloadDigest() [32]byte {
	a.Digest = [32]byte{}
	raw, _ := json.Marshal(a)
	return sha256.Sum256(raw)
}

func responseOutcome(out DispatchEvidence) string {
	if out.Invocation.NoDispatch {
		return "not_dispatched"
	}
	if out.Invocation.Result.Terminal.Effect == "ended" {
		return "terminated"
	}
	return "effect_unknown"
}

func (b BudgetSummary) callOutcome(out DispatchEvidence) string {
	for i := len(b.SettlementActions) - 1; i >= 0; i-- {
		if b.SettlementActions[i].Operation.OperationID == out.Operation.OperationID {
			return b.SettlementActions[i].Outcome
		}
	}
	return responseOutcome(out)
}

func (b *BudgetSummary) appendSettlement(out DispatchEvidence, record, outcome, evidence string, reconcile bool) {
	for i := len(b.SettlementActions) - 1; i >= 0; i-- {
		a := b.SettlementActions[i]
		if a.Operation.OperationID != out.Operation.OperationID {
			continue
		}
		if a.Outcome == outcome || (a.Outcome != "effect_unknown" && outcome == "effect_unknown") {
			return
		}
	}
	a := SettlementAction{ID: "http-settle/" + out.Dispatch + "/" + record, RecordID: record, Outcome: outcome, EvidenceRef: evidence, Operation: out.Operation, Reconcile: reconcile}
	a.Digest = a.payloadDigest()
	b.SettlementActions = append(b.SettlementActions, a)
}

func loadRunBudget(ctx context.Context, tx *sql.Tx, run AgentRunID) (b BudgetSummary, err error) {
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT summary FROM studio_budget_accounts WHERE head=?`, run).Scan(&raw)
	if err == nil {
		err = json.Unmarshal(raw, &b)
	}
	return
}

// Confirmation accounting follows the immutable source Run scope while the
// execution head may already belong to an authorized successor.
func loadCallBudget(ctx context.Context, tx *sql.Tx, run AgentRunID) (head AgentRunID, b BudgetSummary, err error) {
	var raw []byte
	if err = tx.QueryRowContext(ctx, `SELECT admission FROM studio_runs WHERE run_id=?`, run).Scan(&raw); err != nil {
		return
	}
	var admission AdmissionSnapshot
	if err = json.Unmarshal(raw, &admission); err != nil {
		return
	}
	identity := budgetIdentity(admission)
	err = tx.QueryRowContext(ctx, `SELECT head,summary FROM studio_budget_accounts WHERE identity=?`, identity).Scan(&head, &raw)
	if err == nil {
		err = json.Unmarshal(raw, &b)
	}
	if err == nil && b.Identity != identity {
		err = ErrConflict
	}
	return
}
