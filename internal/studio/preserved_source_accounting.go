package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
)

type PreservedSourceAccountingCommand struct {
	Source, Command, Project, Workflow string
	SourceWorkflow                     string
	SealDigest                         [32]byte
}

type PreservedSourceAccountingReceipt struct {
	Source, Command, Project, Workflow string
	SourceWorkflow                     string
	SealDigest, Digest                 [32]byte
	Accounts                           []string
	Unknown                            bool
}

// LinkPreservedSourceAccounting authenticates an existing current Workflow through
// Flow's owner port. Source accounts have no foreign key to a fabricated AgentRun.
func (s *Store) LinkPreservedSourceAccounting(ctx context.Context, c PreservedSourceAccountingCommand, guard func(context.Context, string, string) error) (out PreservedSourceAccountingReceipt, err error) {
	if !validKey(c.Source) || !validKey(c.Command) || !validKey(c.Project) || !validKey(c.Workflow) || guard == nil {
		return out, ErrConflict
	}
	var replay bool
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var raw []byte
		e := tx.QueryRowContext(ctx, `SELECT receipt FROM studio_preserved_source_links WHERE source=? AND command=?`, c.Source, c.Command).Scan(&raw)
		if errors.Is(e, sql.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		if json.Unmarshal(raw, &out) != nil || out.Project != c.Project || out.Workflow != c.Workflow || out.SourceWorkflow != c.SourceWorkflow || out.SealDigest != c.SealDigest {
			return ErrConflict
		}
		replay = true
		return nil
	})
	if err != nil || replay {
		return out, err
	}
	if err = guard(ctx, c.Project, c.Workflow); err != nil {
		return out, err
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var raw []byte
		e := tx.QueryRowContext(ctx, `SELECT receipt FROM studio_preserved_source_links WHERE source=? AND command=?`, c.Source, c.Command).Scan(&raw)
		if e == nil {
			if json.Unmarshal(raw, &out) != nil || out.Project != c.Project || out.Workflow != c.Workflow || out.SourceWorkflow != c.SourceWorkflow || out.SealDigest != c.SealDigest {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		var initial PreservedSourceSeal
		if e = tx.QueryRowContext(ctx, `SELECT seal FROM studio_preserved_sources WHERE source=?`, c.Source).Scan(&raw); e != nil {
			return e
		}
		if json.Unmarshal(raw, &initial) != nil || initial.Digest != c.SealDigest {
			return ErrConflict
		}
		seal, e := latestPreservedSourceTx(ctx, tx, c.Source)
		if e != nil {
			return e
		}
		out = PreservedSourceAccountingReceipt{Source: c.Source, Command: c.Command, Project: c.Project, Workflow: c.Workflow, SourceWorkflow: c.SourceWorkflow, SealDigest: initial.Digest}
		for _, account := range sourceAccountingContributions(seal, c.Project, c.SourceWorkflow) {
			if e = replacePreservedSourceAccount(ctx, tx, c.Project, c.Workflow, c.Source, account); e != nil {
				return e
			}
			out.Accounts = append(out.Accounts, account.Identity)
			out.Unknown = out.Unknown || publicExecutionBudget(account.Summary).UnknownUsage != 0
		}
		identity, _ := json.Marshal(out)
		out.Digest = sha256.Sum256(identity)
		raw, _ = json.Marshal(out)
		_, e = tx.ExecContext(ctx, `INSERT INTO studio_preserved_source_links VALUES(?,?,?,?,?)`, c.Source, c.Command, c.Project, c.Workflow, raw)
		return e
	})
	return out, err
}

func sourceAccountingContributions(seal PreservedSourceSeal, project, workflow string) []PreservedSourceAccount {
	var accounts []PreservedSourceAccount
	seen := map[string]bool{}
	for _, account := range seal.Accounts {
		if account.Project == project && account.Workflow == workflow && !seen[account.Identity] {
			accounts = append(accounts, account)
			seen[account.Identity] = true
		}
	}
	if len(accounts) != 0 {
		return accounts
	}
	identity := "unavailable/" + seal.Source + "/" + workflow
	return []PreservedSourceAccount{{Identity: identity, Summary: BudgetSummary{Identity: identity, Unsettled: []string{"original native account unavailable"}, MeterStatus: "unavailable"}}}
}

func replacePreservedSourceAccount(ctx context.Context, tx *sql.Tx, project, workflow, source string, account PreservedSourceAccount) error {
	var prior workflowBudgetRecord
	var priorSource string
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT source,budget FROM studio_preserved_source_accounts WHERE project=? AND workflow=? AND identity=?`, project, workflow, account.Identity).Scan(&priorSource, &raw)
	found := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if found && (priorSource != source || json.Unmarshal(raw, &prior) != nil) {
		return ErrConflict
	}
	var totals workflowBudgetTotals
	if _, err = readWorkflowBudgetJSON(ctx, tx, `SELECT totals FROM studio_workflow_budget_totals WHERE project=? AND workflow=?`, &totals, project, workflow); err != nil {
		return err
	}
	var current int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_workflow_budget_accounts WHERE project=? AND workflow=? AND identity=?`, project, workflow, account.Identity).Scan(&current); err != nil {
		return err
	}
	budget := *publicExecutionBudget(account.Summary)
	used := new(saturatedAdd(account.Summary.InputTokens, account.Summary.OutputTokens))
	next := workflowBudgetRecord{Budget: budget, TokenUsed: used}
	if current == 0 {
		old := workflowBudgetTotals{}
		if found {
			old = workflowBudgetContribution(prior)
		}
		if err = replaceWorkflowBudgetTotals(&totals, old, workflowBudgetContribution(next)); err != nil {
			return err
		}
	}
	raw, _ = json.Marshal(next)
	if _, err = tx.ExecContext(ctx, `INSERT INTO studio_preserved_source_accounts VALUES(?,?,?,?,?,?) ON CONFLICT(project,workflow,identity) DO UPDATE SET native_head=excluded.native_head,budget=excluded.budget`, project, workflow, account.Identity, source, account.Head, raw); err != nil {
		return err
	}
	raw, _ = json.Marshal(totals)
	_, err = tx.ExecContext(ctx, `INSERT INTO studio_workflow_budget_totals VALUES(?,?,?) ON CONFLICT(project,workflow) DO UPDATE SET totals=excluded.totals`, project, workflow, raw)
	return err
}

// Existing persistWorkflowBudget uses this only when its current account is
// absent, replacing the source contribution instead of charging it twice.
func preservedBudgetContribution(ctx context.Context, tx *sql.Tx, project, workflow, identity string) (workflowBudgetRecord, bool, error) {
	var prior workflowBudgetRecord
	found, err := readWorkflowBudgetJSON(ctx, tx, `SELECT budget FROM studio_preserved_source_accounts WHERE project=? AND workflow=? AND identity=?`, &prior, project, workflow, identity)
	return prior, found, err
}

func latestPreservedSourceTx(ctx context.Context, tx *sql.Tx, source string) (out PreservedSourceSeal, err error) {
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT observation FROM studio_preserved_source_observations WHERE source=? ORDER BY rowid DESC LIMIT 1`, source).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, `SELECT seal FROM studio_preserved_sources WHERE source=?`, source).Scan(&raw)
	}
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	return out, err
}

// ReconcilePreservedSource reads new original-owner native observations without
// writing original storage. Its transaction replaces each linked contribution
// once and never touches current Sessions, context heads, manifests or work.
func (s *Store) ReconcilePreservedSource(ctx context.Context, c PreservedSourceCommand, guard func(context.Context, string) error) (out PreservedSourceSeal, err error) {
	if !validKey(c.Source) || !validKey(c.Command) || guard == nil {
		return out, ErrConflict
	}
	prior, saved, found, err := s.QueryPreservedSourceObservation(ctx, c.Source, c.Command)
	if err != nil {
		return out, err
	}
	if found {
		input, _ := json.Marshal(c)
		original, _ := json.Marshal(prior)
		if string(input) != string(original) {
			return out, ErrConflict
		}
		return saved, nil
	}
	initial, err := s.QueryPreservedSource(ctx, c.Source)
	if err != nil || initial.Path != c.Path {
		return out, errors.Join(ErrConflict, err)
	}
	if err = guard(ctx, c.Path); err != nil {
		return out, err
	}
	files, digest, err := PreservedSourceFingerprint(c.Path)
	if err != nil || digest != c.Digest {
		return out, errors.Join(ErrConflict, err)
	}
	out, err = readPreservedNativeEvidence(ctx, c, files, s.db)
	if err != nil || !samePreservedImmutableEvidence(initial, out) {
		return out, errors.Join(ErrConflict, err)
	}
	if err = verifyPreservedObservationFiles(c.Path, digest); err != nil {
		return out, err
	}
	return out, s.persistPreservedSourceObservation(ctx, c, out)
}

func verifyPreservedObservationFiles(path string, digest [32]byte) error {
	_, after, err := PreservedSourceFingerprint(path)
	if err != nil || after != digest {
		return errors.Join(ErrConflict, err)
	}
	return nil
}

func (s *Store) persistPreservedSourceObservation(ctx context.Context, c PreservedSourceCommand, out PreservedSourceSeal) error {
	request, _ := json.Marshal(c)
	raw, _ := json.Marshal(out)
	return s.transaction(ctx, func(tx *sql.Tx) error {
		var prior []byte
		e := tx.QueryRowContext(ctx, `SELECT request FROM studio_preserved_source_observations WHERE source=? AND command=?`, c.Source, c.Command).Scan(&prior)
		if e == nil {
			if string(prior) != string(request) {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if _, e = tx.ExecContext(ctx, `INSERT INTO studio_preserved_source_observations VALUES(?,?,?,?)`, c.Source, c.Command, request, raw); e != nil {
			return e
		}
		rows, e := tx.QueryContext(ctx, `SELECT DISTINCT project,workflow,json_extract(receipt,'$.SourceWorkflow') FROM studio_preserved_source_links WHERE source=?`, c.Source)
		if e != nil {
			return e
		}
		var targets [][3]string
		for rows.Next() {
			var target [3]string
			if e = rows.Scan(&target[0], &target[1], &target[2]); e != nil {
				_ = rows.Close()
				return e
			}
			targets = append(targets, target)
		}
		e = errors.Join(rows.Err(), rows.Close())
		if e != nil {
			return e
		}
		for _, target := range targets {
			for _, account := range sourceAccountingContributions(out, target[0], target[2]) {
				if e = replacePreservedSourceAccount(ctx, tx, target[0], target[1], c.Source, account); e != nil {
					return e
				}
			}
		}
		for _, account := range out.Accounts {
			if e = reconcilePreservedCurrentBudget(ctx, tx, c.Source, account.Identity); e != nil {
				return e
			}
		}
		return nil
	})
}
