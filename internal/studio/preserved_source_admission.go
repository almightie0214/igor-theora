package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

type PreservedSourceBinding struct {
	Source, SourceWorkflow, AccountingIdentity, WorkspaceExecution string
	AccountingContext                                              string
	SealDigest, AccountingDigest, ConnectionDigest                 [32]byte
}

type PreservedSourceAdmission struct {
	Source, SourceWorkflow, BudgetIdentity                        string
	SealDigest, AccountingDigest, ConnectionDigest, AccountDigest [32]byte
}

type PreservedSourceBudgetReference struct {
	Source, Identity string
	AccountDigest    [32]byte
}

// Called inside the ordinary admission transaction after current Flow material
// authentication. Native summaries are evidence, not old AgentRun admissions.
func preservedSourceAdmission(ctx context.Context, tx *sql.Tx, project, workflow, contextKey string, binding *PreservedSourceBinding) (out *PreservedSourceAdmission, err error) {
	if binding == nil {
		return nil, nil
	}
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT receipt FROM studio_preserved_source_links WHERE source=? AND project=? AND workflow=? AND json_extract(receipt,'$.Digest')=json(?) ORDER BY rowid DESC LIMIT 1`, binding.Source, project, workflow, sourceDigestJSON(binding.AccountingDigest)).Scan(&raw)
	if err != nil {
		return nil, err
	}
	var link PreservedSourceAccountingReceipt
	if json.Unmarshal(raw, &link) != nil || link.SealDigest != binding.SealDigest || link.SourceWorkflow != binding.SourceWorkflow {
		return nil, ErrConflict
	}
	if binding.AccountingContext == "" || binding.AccountingContext != contextKey {
		return nil, nil
	}
	seal, err := latestPreservedSourceTx(ctx, tx, binding.Source)
	if err != nil {
		return nil, err
	}
	for _, account := range sourceAccountingContributions(seal, project, binding.SourceWorkflow) {
		if account.Identity == binding.AccountingIdentity {
			return &PreservedSourceAdmission{Source: binding.Source, SourceWorkflow: binding.SourceWorkflow, BudgetIdentity: account.Identity, SealDigest: binding.SealDigest, AccountingDigest: binding.AccountingDigest, ConnectionDigest: binding.ConnectionDigest, AccountDigest: account.Digest}, nil
		}
	}
	return nil, ErrConflict
}

func sourceDigestJSON(digest [32]byte) string { raw, _ := json.Marshal(digest); return string(raw) }

// Initial source accounting is copied only into the newly authenticated current
// account, with its original identity and known/unknown usage. There is no old
// AgentRun, Session, loop, lifecycle row, or dispatch authority to manufacture.
func preservedSourceInitialBudget(ctx context.Context, tx *sql.Tx, source *PreservedSourceAdmission) (out BudgetSummary, found bool, err error) {
	if source == nil {
		return out, false, nil
	}
	account, err := preservedSourceAccountSnapshot(ctx, tx, source.Source, source.BudgetIdentity, source.AccountDigest)
	if err != nil {
		return out, false, err
	}
	out = account.Summary
	out.PreservedSource = &PreservedSourceBudgetReference{Source: source.Source, Identity: source.BudgetIdentity, AccountDigest: account.Digest}
	return out, true, nil
}

func preservedSourceAccountSnapshot(ctx context.Context, tx *sql.Tx, source, identity string, digest [32]byte) (out PreservedSourceAccount, err error) {
	rows, err := tx.QueryContext(ctx, `SELECT seal FROM studio_preserved_sources WHERE source=? UNION ALL SELECT observation FROM studio_preserved_source_observations WHERE source=? ORDER BY 1`, source, source)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var seal PreservedSourceSeal
		if err = rows.Scan(&raw); err != nil {
			return out, err
		}
		if err = json.Unmarshal(raw, &seal); err != nil {
			return out, err
		}
		for _, account := range seal.Accounts {
			if account.Identity == identity && account.Digest == digest {
				return account, nil
			}
		}
		if digest == ([32]byte{}) && identity == "unavailable/"+source+"/"+sourceWorkflowFromUnavailable(identity, source) {
			return PreservedSourceAccount{Identity: identity, Summary: BudgetSummary{Identity: identity, Unsettled: []string{"original accounting unavailable"}, MeterStatus: "unavailable"}}, nil
		}
	}
	return out, errors.Join(ErrConflict, rows.Err())
}

func sourceWorkflowFromUnavailable(identity, source string) string {
	return strings.TrimPrefix(identity, "unavailable/"+source+"/")
}

// Rebase uses the summary's exact applied native account digest. Repeated saves
// and stale local loop copies therefore replace, rather than add, late usage.
func rebasePreservedSourceBudget(ctx context.Context, tx *sql.Tx, b *BudgetSummary) error {
	if b == nil || b.PreservedSource == nil {
		return nil
	}
	ref := b.PreservedSource
	old, err := preservedSourceAccountSnapshot(ctx, tx, ref.Source, ref.Identity, ref.AccountDigest)
	if err != nil {
		return err
	}
	latest, err := latestPreservedSourceTx(ctx, tx, ref.Source)
	if err != nil {
		return err
	}
	for _, account := range latest.Accounts {
		if account.Identity != ref.Identity {
			continue
		}
		if account.Digest == ref.AccountDigest {
			return nil
		}
		if err = rebasePreservedSourceBudgetCounters(b, old.Summary, account.Summary); err != nil {
			return err
		}
		b.PreservedSource = &PreservedSourceBudgetReference{Source: ref.Source, Identity: ref.Identity, AccountDigest: account.Digest}
		return nil
	}
	if ref.AccountDigest == ([32]byte{}) {
		return nil
	}
	return ErrConflict
}

func rebasePreservedSourceBudgetCounters(b *BudgetSummary, old, next BudgetSummary) error {
	for _, item := range []struct {
		Total     *uint64
		Old, Next uint64
	}{{&b.InputTokens, old.InputTokens, next.InputTokens}, {&b.OutputTokens, old.OutputTokens, next.OutputTokens}, {&b.CostNanoUSD, old.CostNanoUSD, next.CostNanoUSD}, {&b.KnownReasoningTokens, old.KnownReasoningTokens, next.KnownReasoningTokens}, {&b.WallMilliseconds, old.WallMilliseconds, next.WallMilliseconds}} {
		if err := replaceWorkflowCounter(item.Total, item.Old, item.Next); err != nil {
			return err
		}
	}
	b.Unsettled = replacePreservedSourceMarkers(b.Unsettled, old.Unsettled, next.Unsettled)
	b.CostUnsettled = replacePreservedSourceMarkers(b.CostUnsettled, old.CostUnsettled, next.CostUnsettled)
	b.ReasoningUnsettled = replacePreservedSourceMarkers(b.ReasoningUnsettled, old.ReasoningUnsettled, next.ReasoningUnsettled)
	b.UnsettledEffects = replacePreservedSourceMarkers(b.UnsettledEffects, old.UnsettledEffects, next.UnsettledEffects)
	b.InvocationMeters = replaceSourceInvocationMeters(b.InvocationMeters, old.InvocationMeters, next.InvocationMeters)
	b.InvocationSettlements = replaceSourceInvocationMeters(b.InvocationSettlements, old.InvocationSettlements, next.InvocationSettlements)
	if len(b.ReasoningUnsettled) == 0 && next.ReasoningTokens != nil {
		b.ReasoningTokens = new(b.KnownReasoningTokens)
	} else {
		b.ReasoningTokens = nil
	}
	if len(b.CostUnsettled) == 0 && next.CostMicros != nil {
		used := uint64(0)
		if b.CostMicros != nil {
			used = *b.CostMicros
		}
		oldCost := uint64(0)
		if old.CostMicros != nil {
			oldCost = *old.CostMicros
		}
		if err := replaceWorkflowCounter(&used, oldCost, *next.CostMicros); err != nil {
			return err
		}
		b.CostMicros = new(used)
	} else {
		b.CostMicros = nil
	}
	return nil
}

func replaceSourceInvocationMeters(current, old, next []InvocationMeterReceipt) []InvocationMeterReceipt {
	original := map[string]bool{}
	for _, item := range old {
		original[item.Invocation] = true
	}
	var out []InvocationMeterReceipt
	for _, item := range current {
		if !original[item.Invocation] {
			out = append(out, item)
		}
	}
	return append(out, next...)
}

func reconcilePreservedCurrentBudget(ctx context.Context, tx *sql.Tx, source, identity string) error {
	var head AgentRunID
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT head,summary FROM studio_budget_accounts WHERE identity=?`, identity).Scan(&head, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var budget BudgetSummary
	if json.Unmarshal(raw, &budget) != nil {
		return ErrConflict
	}
	if budget.PreservedSource == nil || budget.PreservedSource.Source != source {
		return nil
	}
	if err = rebasePreservedSourceBudget(ctx, tx, &budget); err != nil {
		return err
	}
	return saveBudget(ctx, tx, head, &budget)
}

func replacePreservedSourceMarkers(current, old, next []string) []string {
	remove := map[string]bool{}
	seen := map[string]bool{}
	for _, item := range old {
		remove[item] = true
	}
	var out []string
	for _, item := range append(append([]string(nil), current...), next...) {
		if remove[item] && !slices.Contains(next, item) {
			continue
		}
		if !seen[item] {
			out = append(out, item)
			seen[item] = true
		}
	}
	return out
}
