package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// The source Node may have admitted older Runs even when SourceRun has no
// manifest. Reopen all its admissions before deciding whether an account exists.
func readWorkRecoveryAccount(ctx context.Context, tx *sql.Tx, b WorkRecoveryBinding) (seal WorkRecoveryAdmission, limits *BudgetSnapshot, err error) {
	seal.BindingDigest = recoveryBindingDigest(b)
	manifests, err := recoverySourceManifests(ctx, tx, b)
	if err != nil {
		return seal, nil, err
	}
	seal.BudgetIdentity = recoveryNodeBudgetIdentity(b, b.Sources[0].Node)
	if len(manifests) != 0 {
		seal.BudgetIdentity = budgetIdentity(manifests[0].Admission)
		limits = &manifests[0].Admission.Budget
	}
	for _, m := range manifests {
		if budgetIdentity(m.Admission) != seal.BudgetIdentity {
			return seal, limits, ErrConflict
		}
	}
	if err = rejectSplitRecoveryAccounts(ctx, tx, b, seal.BudgetIdentity); err != nil {
		return seal, limits, err
	}
	current, err := loadRecoveryBudgetAccount(ctx, tx, b, &seal)
	if err != nil {
		return seal, limits, err
	}
	if current != nil {
		limits = current
	}
	for _, m := range manifests {
		if seal.PreviousRun == "" && string(budgetLimits(m.Admission.Budget)) != string(budgetLimits(*limits)) {
			return seal, limits, ErrConflict
		}
		if err = validateRecoverySourceEffects(ctx, tx, m, seal.PreviousRun != ""); err != nil {
			return seal, limits, err
		}
	}
	err = rejectRecoveryOrphans(ctx, tx, b)
	return seal, limits, err
}

func recoveryNodeBudgetIdentity(b WorkRecoveryBinding, node string) string {
	return budgetIdentity(AdmissionSnapshot{Origin: ExecutionOrigin{NodeRun: &NodeRunRequest{Project: b.Project, Goal: b.Goal, Task: b.Task, Node: node}}})
}

func rejectSplitRecoveryAccounts(ctx context.Context, tx *sql.Tx, b WorkRecoveryBinding, identity string) error {
	for _, source := range b.Sources {
		id := recoveryNodeBudgetIdentity(b, source.Node)
		if id == identity {
			continue
		}
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM studio_budget_accounts WHERE identity=?)+(SELECT count(*) FROM studio_budget_approvals WHERE identity=?)`, id, id).Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			return ErrConflict
		}
	}
	return nil
}

func loadRecoveryBudgetAccount(ctx context.Context, tx *sql.Tx, b WorkRecoveryBinding, seal *WorkRecoveryAdmission) (*BudgetSnapshot, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT head,summary FROM studio_budget_accounts WHERE identity=?`, seal.BudgetIdentity).Scan(&seal.PreviousRun, &raw)
	if err == nil {
		var summary BudgetSummary
		if json.Unmarshal(raw, &summary) != nil || summary.Identity != seal.BudgetIdentity || validateBudgetLineage(summary) != nil || !runBudgetSettled(summary) {
			return nil, ErrConflict
		}
		if !repairBudgetAvailable(summary, summary.Limits) {
			return nil, errors.Join(ErrConflict, errRecoveryBudgetExhausted)
		}
		return &summary.Limits, validateRecoveryAccountHead(ctx, tx, b, *seal)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if err = rejectUnaccountedLoops(ctx, tx, seal.BudgetIdentity); err != nil {
		return nil, err
	}
	var approvals int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_budget_approvals WHERE identity=?`, seal.BudgetIdentity).Scan(&approvals); err != nil {
		return nil, err
	}
	if approvals != 0 {
		return nil, ErrConflict
	}
	return nil, nil
}

func recoverySourceManifests(ctx context.Context, tx *sql.Tx, b WorkRecoveryBinding) ([]RunManifest, error) {
	runs, _ := json.Marshal(recoverySourceRuns(b))
	nodes := make([]string, 0, len(b.Sources))
	for _, source := range b.Sources {
		nodes = append(nodes, source.Node)
	}
	nodeJSON, _ := json.Marshal(nodes)
	rows, err := tx.QueryContext(ctx, `SELECT run_id,admission FROM studio_runs WHERE project=? AND (
 node_run IN (SELECT value FROM json_each(?)) OR (
 json_extract(admission,'$.Origin.NodeRun.Goal')=? AND json_extract(admission,'$.Origin.NodeRun.Task')=?
 AND json_extract(admission,'$.Origin.NodeRun.Node') IN (SELECT value FROM json_each(?)))) ORDER BY node_run`, b.Project, string(runs), b.Goal, b.Task, string(nodeJSON))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RunManifest
	for rows.Next() {
		var id AgentRunID
		var raw []byte
		var m RunManifest
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		if err := decodeManifest(id, raw, &m); err != nil {
			return nil, err
		}
		q := m.Admission.Origin.NodeRun
		if q == nil || q.Project != b.Project || q.Goal != b.Goal || q.Task != b.Task || !recoverySourceContains(b, q.Node, q.RunID) {
			return nil, ErrConflict
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func validateRecoveryAccountHead(ctx context.Context, tx *sql.Tx, b WorkRecoveryBinding, seal WorkRecoveryAdmission) error {
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT admission FROM studio_runs WHERE run_id=?`, seal.PreviousRun).Scan(&raw); err != nil {
		return errors.Join(ErrConflict, err)
	}
	var m RunManifest
	if err := decodeManifest(seal.PreviousRun, raw, &m); err != nil {
		return err
	}
	q := m.Admission.Origin.NodeRun
	if q == nil || q.Project != b.Project || q.Goal != b.Goal || q.Task != b.Task || !recoverySourceContains(b, q.Node, q.RunID) || budgetIdentity(m.Admission) != seal.BudgetIdentity {
		return ErrConflict
	}
	return validateRecoverySourceEffects(ctx, tx, m, true)
}

func validateRecoverySourceEffects(ctx context.Context, tx *sql.Tx, m RunManifest, accounted bool) error {
	var raw []byte
	var state string
	err := tx.QueryRowContext(ctx, `SELECT state,result FROM studio_loops WHERE run_id=?`, m.ID).Scan(&state, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		var count int
		err = tx.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM studio_http_intents WHERE run_id=?) +
 (SELECT count(*) FROM studio_selections WHERE run_id=?) +
 (SELECT count(*) FROM studio_tool_calls WHERE run_id=?) +
 (SELECT count(*) FROM studio_process_calls WHERE run_id=?)`, m.ID, m.ID, m.ID, m.ID).Scan(&count)
		if err == nil && count != 0 {
			return ErrConflict
		}
		return err
	}
	if err != nil {
		return err
	}
	if !accounted {
		return ErrConflict
	}
	if len(raw) == 0 {
		err = validateSelectionOnlyRecovery(ctx, tx, m, state)
	} else {
		err = validateTerminalRecovery(ctx, tx, m, raw)
	}
	if err != nil {
		return err
	}
	var pending int
	err = tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_http_intents i LEFT JOIN studio_http_responses r ON r.dispatch=i.dispatch AND r.kind='response' WHERE i.run_id=? AND `+unresolvedCallIntentPredicate, m.ID).Scan(&pending)
	if err != nil || pending != 0 {
		return errors.Join(ErrConflict, err)
	}
	return validateRecoveryNativeEffects(ctx, tx, m.ID)
}

func validateSelectionOnlyRecovery(ctx context.Context, tx *sql.Tx, m RunManifest, state string) error {
	if state != "waiting" {
		return ErrConflict
	}
	return selectionOnlySupervisorRecovery(ctx, tx, m)
}

func validateSelectionOnlyRecoveryRun(ctx context.Context, tx *sql.Tx, m RunManifest) error {
	var state string
	var result []byte
	if err := tx.QueryRowContext(ctx, `SELECT state,result FROM studio_loops WHERE run_id=?`, m.ID).Scan(&state, &result); err != nil {
		return err
	}
	if len(result) != 0 {
		return ErrConflict
	}
	return validateSelectionOnlyRecovery(ctx, tx, m, state)
}

func validateTerminalRecovery(ctx context.Context, tx *sql.Tx, m RunManifest, raw []byte) error {
	var result LoopResult
	if json.Unmarshal(raw, &result) != nil || result.Run != m.ID || result.ManifestDigest != m.Digest || result.Budget == nil || result.Budget.Identity != budgetIdentity(m.Admission) {
		return ErrConflict
	}
	return priorBudgetTerminal(ctx, tx, m.ID)
}

func selectionOnlySupervisorRecovery(ctx context.Context, tx *sql.Tx, m RunManifest) error {
	_, budget, err := loadCallBudget(ctx, tx, m.ID)
	if err != nil || !runBudgetSettled(budget) {
		return errors.Join(ErrConflict, err)
	}
	if _, _, err = tokenUsage(budget); err != nil {
		return errors.Join(ErrConflict, err)
	}
	operations, err := recoveryCallOperations(ctx, tx, m)
	if err != nil {
		return err
	}
	selectionOnly := false
	for _, operation := range operations {
		if operation.Outcome == "effect_unknown" {
			return ErrConflict
		}
		selectionOnly = selectionOnly || operation.Purpose == CallPurposeTokenSupervision && operation.Outcome == "not_dispatched" && !operation.Intent && !operation.Response
	}
	if !selectionOnly {
		return ErrConflict
	}
	return nil
}

func recoveryCallOperations(ctx context.Context, tx *sql.Tx, m RunManifest) ([]CallOperationEvidence, error) {
	rows, err := tx.QueryContext(ctx, `SELECT json_extract(receipt,'$.Binding.Dispatch') FROM studio_selections WHERE run_id=? ORDER BY rowid`, m.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var dispatches []string
	for rows.Next() {
		var dispatch string
		if err = rows.Scan(&dispatch); err != nil {
			return nil, err
		}
		dispatches = append(dispatches, dispatch)
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	operations := make([]CallOperationEvidence, 0, len(dispatches))
	for _, dispatch := range dispatches {
		operation, evidenceErr := callOperationEvidence(ctx, tx, m.ID, dispatch)
		if evidenceErr != nil {
			return nil, evidenceErr
		}
		operations = append(operations, operation)
	}
	return operations, nil
}

func validateRecoveryNativeEffects(ctx context.Context, tx *sql.Tx, run AgentRunID) error {
	for cursor := ""; ; {
		effects, err := toolEffectsTx(ctx, tx, run, cursor, 100)
		if err != nil {
			return err
		}
		for _, effect := range effects {
			if effect.Status == ToolEffectUnknown {
				return ErrConflict
			}
		}
		if len(effects) < 100 {
			return nil
		}
		cursor = effects[len(effects)-1].Dispatch
	}
}

// Receipt bindings retain Flow Run identities even if admission is damaged or
// missing. An orphan is evidence of activity, never proof of a zero balance.
func rejectRecoveryOrphans(ctx context.Context, tx *sql.Tx, b WorkRecoveryBinding) error {
	runs, _ := json.Marshal(recoverySourceRuns(b))
	var count int
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM (
	 SELECT i.run_id,json_extract(i.evidence,'$.Operation.Binding.RunID') AS node_run FROM studio_http_intents i WHERE json_extract(i.evidence,'$.Operation.Binding.Project')=?
 AND json_extract(i.evidence,'$.Operation.Binding.RunID') IN (SELECT value FROM json_each(?))
	 UNION ALL SELECT s.run_id,json_extract(s.receipt,'$.Binding.RunID') FROM studio_selections s WHERE json_extract(s.receipt,'$.Binding.Project')=?
 AND json_extract(s.receipt,'$.Binding.RunID') IN (SELECT value FROM json_each(?))
	 UNION ALL SELECT l.run_id,json_extract(l.request,'$.Claim.RunID') FROM studio_loops l WHERE json_extract(l.request,'$.Claim.Project')=?
 AND json_extract(l.request,'$.Claim.RunID') IN (SELECT value FROM json_each(?))
	 ) activity WHERE NOT EXISTS (SELECT 1 FROM studio_runs m WHERE m.run_id=activity.run_id AND m.project=? AND m.node_run=activity.node_run)`, b.Project, string(runs), b.Project, string(runs), b.Project, string(runs), b.Project).Scan(&count)
	if err == nil && count != 0 {
		return ErrConflict
	}
	return err
}
