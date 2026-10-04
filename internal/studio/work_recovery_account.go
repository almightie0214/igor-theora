package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
)

// The source WorkUnit may have admitted older Runs even when SourceRun has no
// manifest. Authenticate all its admissions before deciding whether an account exists.
func readWorkRecoveryAccount(ctx context.Context, tx *sql.Tx, b WorkRecoveryBinding, stopped ...*RunManifest) (seal WorkRecoveryAdmission, limits *BudgetSnapshot, err error) {
	seal.BindingDigest = recoveryBindingDigest(b)
	sources, err := recoverySourceAccounts(ctx, tx, b)
	if err != nil {
		return seal, nil, err
	}
	seal.BudgetIdentity = recoveryWorkBudgetIdentity(b, b.Sources[0].WorkUnit)
	if len(sources) != 0 {
		seal.BudgetIdentity = sources[0].BudgetIdentity
		limits = &sources[0].Budget
	}
	for _, m := range sources {
		if m.BudgetIdentity != seal.BudgetIdentity {
			return seal, limits, ErrConflict
		}
	}
	if err = rejectSplitRecoveryAccounts(ctx, tx, b, seal.BudgetIdentity); err != nil {
		return seal, limits, err
	}
	current, err := loadRecoveryBudgetAccount(ctx, tx, b, &seal, stopped...)
	if err != nil {
		return seal, limits, err
	}
	if current != nil {
		limits = current
	}
	for _, m := range sources {
		if seal.PreviousRun == "" && string(budgetLimits(m.Budget)) != string(budgetLimits(*limits)) {
			return seal, limits, ErrConflict
		}
		if m.ID == seal.PreviousRun {
			continue
		}
		if err = validateRecoverySourceEffects(ctx, tx, m, seal.PreviousRun != "", stopped...); err != nil {
			return seal, limits, err
		}
	}
	err = rejectRecoveryOrphans(ctx, tx, b)
	return seal, limits, err
}

func recoveryWorkBudgetIdentity(b WorkRecoveryBinding, node string) string {
	return budgetIdentity(AdmissionSnapshot{Origin: ExecutionOrigin{WorkExecution: &WorkExecutionRequest{Project: b.Project, Goal: b.Goal, Task: b.Task, WorkUnit: node}}})
}

func rejectSplitRecoveryAccounts(ctx context.Context, tx *sql.Tx, b WorkRecoveryBinding, identity string) error {
	for _, source := range b.Sources {
		id := recoveryWorkBudgetIdentity(b, source.WorkUnit)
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

func loadRecoveryBudgetAccount(ctx context.Context, tx *sql.Tx, b WorkRecoveryBinding, seal *WorkRecoveryAdmission, stopped ...*RunManifest) (*BudgetSnapshot, error) {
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
		return &summary.Limits, validateRecoveryAccountHead(ctx, tx, b, *seal, stopped...)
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

// These authenticated accounting facts are not an executable RunManifest. The
// remaining admission fields are opaque, even if the current execution contract
// cannot read them. Only the strict manifest reader can authorize continuation.
type recoveryAccountSource struct {
	WorkUnit       string
	ID             AgentRunID
	Digest         [32]byte
	BudgetIdentity string
	Budget         BudgetSnapshot
}

const recoveryAccountSourceQuery = `SELECT r.run_id,r.project,r.work_execution,r.lane,r.admission,s.binding
 FROM studio_runs r LEFT JOIN studio_execution_summaries s ON s.run_id=r.run_id`

func recoverySourceAccounts(ctx context.Context, tx *sql.Tx, b WorkRecoveryBinding) ([]recoveryAccountSource, error) {
	runs, _ := json.Marshal(recoverySourceRuns(b))
	nodes := make([]string, 0, len(b.Sources))
	for _, source := range b.Sources {
		nodes = append(nodes, source.WorkUnit)
	}
	nodeJSON, _ := json.Marshal(nodes)
	rows, err := tx.QueryContext(ctx, recoveryAccountSourceQuery+` WHERE r.project=? AND (
 r.work_execution IN (SELECT value FROM json_each(?)) OR (
 json_extract(r.admission,'$.Origin.WorkExecution.Goal')=? AND json_extract(r.admission,'$.Origin.WorkExecution.Task')=?
 AND json_extract(r.admission,'$.Origin.WorkExecution.WorkUnit') IN (SELECT value FROM json_each(?)))) ORDER BY r.work_execution`, b.Project, string(runs), b.Goal, b.Task, string(nodeJSON))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []recoveryAccountSource
	for rows.Next() {
		source, err := scanRecoveryAccountSource(rows, b)
		if err != nil {
			return nil, err
		}
		out = append(out, source)
	}
	return out, rows.Err()
}

func scanRecoveryAccountSource(row rowScanner, b WorkRecoveryBinding) (recoveryAccountSource, error) {
	var id AgentRunID
	var raw, bindingRaw []byte
	var project, execution, lane string
	err := row.Scan(&id, &project, &execution, &lane, &raw, &bindingRaw)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return recoveryAccountSource{}, ErrConflict
		}
		return recoveryAccountSource{}, err
	}
	var binding ExecutionRun
	if json.Unmarshal(bindingRaw, &binding) != nil || binding.ID != id || binding.Execution != execution || binding.Lane.Room.Project != project || string(binding.Lane.ID) != lane || binding.ManifestDigest != sha256.Sum256(raw) {
		return recoveryAccountSource{}, ErrConflict
	}
	return decodeRecoveryAccountSource(raw, binding, b)
}

func decodeRecoveryAccountSource(raw []byte, binding ExecutionRun, b WorkRecoveryBinding) (recoveryAccountSource, error) {
	// Project only scope and accounting seals. Review/Crew/material/workspace are
	// neither restored nor rewritten to read the original account.
	var facts struct {
		Lane   LaneRef
		Origin struct {
			Kind          OriginKind
			WorkExecution *struct{ Project, Goal, Task, WorkUnit, RunID string }
		}
		Budget          BudgetSnapshot
		PreservedSource *PreservedSourceAdmission
		Accounting      *WorkAccountingAdmission
		Recovery        *WorkRecoveryAdmission
		Fix             *FixAdmission
	}
	if json.Unmarshal(raw, &facts) != nil {
		return recoveryAccountSource{}, ErrConflict
	}
	q := facts.Origin.WorkExecution
	if q == nil || facts.Origin.Kind != OriginWorkExecution || facts.Lane != binding.Lane || q.Project != binding.Lane.Room.Project || q.RunID != binding.Execution || q.Goal != binding.Goal || q.Task != binding.Task || q.WorkUnit != binding.WorkUnit {
		return recoveryAccountSource{}, ErrConflict
	}
	if q.Project != b.Project || q.Goal != b.Goal || q.Task != b.Task || !recoverySourceContains(b, q.WorkUnit, q.RunID) {
		return recoveryAccountSource{}, ErrConflict
	}
	a := AdmissionSnapshot{PreservedSource: facts.PreservedSource, Accounting: facts.Accounting, Recovery: facts.Recovery, Fix: facts.Fix,
		Origin: ExecutionOrigin{WorkExecution: &WorkExecutionRequest{Project: q.Project, Goal: q.Goal, Task: q.Task, WorkUnit: q.WorkUnit}}}
	identity := budgetIdentity(a)
	if !validKey(identity) {
		return recoveryAccountSource{}, ErrConflict
	}
	return recoveryAccountSource{WorkUnit: q.WorkUnit, ID: binding.ID, Digest: binding.ManifestDigest, BudgetIdentity: identity, Budget: facts.Budget}, nil
}

func validateRecoveryAccountHead(ctx context.Context, tx *sql.Tx, b WorkRecoveryBinding, seal WorkRecoveryAdmission, stopped ...*RunManifest) error {
	row := tx.QueryRowContext(ctx, recoveryAccountSourceQuery+` WHERE r.run_id=?`, seal.PreviousRun)
	source, err := scanRecoveryAccountSource(row, b)
	if err != nil {
		return err
	}
	if source.BudgetIdentity != seal.BudgetIdentity {
		return ErrConflict
	}
	return validateRecoverySourceEffects(ctx, tx, source, true, stopped...)
}

func validateRecoverySourceEffects(ctx context.Context, tx *sql.Tx, m recoveryAccountSource, accounted bool, stopped ...*RunManifest) error {
	var raw []byte
	var state string
	err := tx.QueryRowContext(ctx, `SELECT state,result FROM studio_loops WHERE run_id=?`, m.ID).Scan(&state, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		var count int
		err = tx.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM studio_http_intents WHERE json_extract(owner,'$.Studio.AgentRun')=?) +
 (SELECT count(*) FROM studio_selections WHERE json_extract(owner,'$.Studio.AgentRun')=?) +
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
		err = validateSelectionOnlyRecovery(ctx, tx, m.ID, state)
	} else {
		err = validateTerminalRecovery(ctx, tx, m, raw)
	}
	if err != nil {
		return err
	}
	var pending int
	err = tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_http_intents i LEFT JOIN studio_http_responses r ON r.dispatch=i.dispatch AND r.kind='response' WHERE json_extract(i.owner,'$.Studio.AgentRun')=? AND `+unresolvedCallIntentPredicate, m.ID).Scan(&pending)
	if err != nil || pending != 0 {
		return errors.Join(ErrConflict, err)
	}
	return validateRecoveryNativeSource(ctx, tx, m, raw, stopped)
}

func validateSelectionOnlyRecovery(ctx context.Context, tx *sql.Tx, run AgentRunID, state string) error {
	if state != "waiting" {
		return ErrConflict
	}
	return selectionOnlySupervisorRecovery(ctx, tx, run)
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
	return validateSelectionOnlyRecovery(ctx, tx, m.ID, state)
}

func validateTerminalRecovery(ctx context.Context, tx *sql.Tx, m recoveryAccountSource, raw []byte) error {
	var result LoopResult
	if json.Unmarshal(raw, &result) != nil || result.Run != m.ID || result.ManifestDigest != m.Digest || result.Budget == nil || result.Budget.Identity != m.BudgetIdentity {
		return ErrConflict
	}
	return priorBudgetTerminal(ctx, tx, m.ID)
}

func selectionOnlySupervisorRecovery(ctx context.Context, tx *sql.Tx, run AgentRunID) error {
	_, budget, err := loadCallBudget(ctx, tx, run)
	if err != nil || !runBudgetSettled(budget) {
		return errors.Join(ErrConflict, err)
	}
	if _, _, err = tokenUsage(budget); err != nil {
		return errors.Join(ErrConflict, err)
	}
	operations, err := callOperationEvidenceForRunTx(ctx, tx, run)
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
	 SELECT json_extract(i.owner,'$.Studio.AgentRun') AS run_id,json_extract(i.evidence,'$.Operation.Binding.RunID') AS work_execution FROM studio_http_intents i WHERE json_extract(i.evidence,'$.Operation.Binding.Project')=?
 AND json_extract(i.evidence,'$.Operation.Binding.RunID') IN (SELECT value FROM json_each(?))
	 UNION ALL SELECT json_extract(s.owner,'$.Studio.AgentRun'),json_extract(s.receipt,'$.Binding.RunID') FROM studio_selections s WHERE json_extract(s.receipt,'$.Binding.Project')=?
 AND json_extract(s.receipt,'$.Binding.RunID') IN (SELECT value FROM json_each(?))
	 UNION ALL SELECT l.run_id,json_extract(l.request,'$.Claim.RunID') FROM studio_loops l WHERE json_extract(l.request,'$.Claim.Project')=?
 AND json_extract(l.request,'$.Claim.RunID') IN (SELECT value FROM json_each(?))
	 ) activity WHERE NOT EXISTS (SELECT 1 FROM studio_runs m WHERE m.run_id=activity.run_id AND m.project=? AND m.work_execution=activity.work_execution)`, b.Project, string(runs), b.Project, string(runs), b.Project, string(runs), b.Project).Scan(&count)
	if err == nil && count != 0 {
		return ErrConflict
	}
	return err
}

// Only the exact continuation source can consume an ended local interruption.
// Fresh admission and all other accounting ancestors keep strict native fences.
func validateRecoveryNativeSource(ctx context.Context, tx *sql.Tx, m recoveryAccountSource, raw []byte, stopped []*RunManifest) error {
	if len(stopped) == 1 && stopped[0] != nil && stopped[0].ID == m.ID && stopped[0].Digest == m.Digest {
		var result LoopResult
		if json.Unmarshal(raw, &result) != nil {
			return ErrConflict
		}
		return validateStoppedWorkResult(ctx, tx, *stopped[0], result)
	}
	return validateRecoveryNativeEffects(ctx, tx, m.ID)
}
