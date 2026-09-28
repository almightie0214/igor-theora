package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
)

// Only durable Flow facts participate: reopening an engine or polling does not
// itself wake an observation. Studio's current effect/workspace checks still
// run at the continuation boundary.
func investigationObservation(ctx context.Context, tx *sql.Tx, n InvestigationSource) ([32]byte, bool, error) {
	var zero [32]byte
	s, _, err := loadClaimSnapshot(ctx, tx, ClaimCommand{Project: n.Project, Goal: n.Goal}, 1)
	if err != nil {
		return zero, false, err
	}
	g := lineageTask(s.Bundle, n.Task).Graph
	scope, err := loadExecutionScope(ctx, tx, n.Project)
	if err != nil {
		return zero, false, err
	}
	policy, err := loadExecutionPolicy(ctx, tx, n.Project, 0)
	if err != nil {
		return zero, false, err
	}
	control, err := loadExecutionControl(ctx, tx, n.Project)
	if err != nil {
		return zero, false, err
	}
	operations, err := investigationOperations(ctx, tx, n)
	if err != nil {
		return zero, false, err
	}
	facts := struct {
		Graph                  GraphRevision
		Scope, Policy, Control uint64
		Source                 NodeState
		Operations             []ExecutionOperation
	}{g.Revision, scope.Revision, policy.Revision, control.Revision, s.Nodes[n.Node].State, operations}
	err = investigationPolicy(ctx, tx, n, s.Bundle, g)
	if err != nil && !errors.Is(err, ErrInvestigation) {
		return zero, false, err
	}
	return sha256.Sum256(canonicalJSON(facts)), err == nil, nil
}

func investigationOperations(ctx context.Context, tx *sql.Tx, n InvestigationSource) (out []ExecutionOperation, err error) {
	rows, err := tx.QueryContext(ctx, `SELECT operation_id,effect_key,state FROM flow_execution_operations WHERE project=? AND run_id=? ORDER BY operation_id`, n.Project, n.Run)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v ExecutionOperation
		if err = rows.Scan(&v.ID, &v.Key, &v.State); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

type investigationWaitReceipt struct {
	Source, AnalysisRun string
	Observation         [32]byte
}

func persistInvestigationWait(ctx context.Context, tx *sql.Tx, q ExecutionRequest, m InvestigationMaterial) error {
	observation, _, err := investigationObservation(ctx, tx, m.Source)
	if err != nil {
		return err
	}
	receipt := investigationWaitReceipt{Source: m.Source.Run, AnalysisRun: q.RunID, Observation: observation}
	_, err = tx.ExecContext(ctx, `INSERT INTO flow_events(project,entity_id,run_id,evidence) VALUES(?,?,?,?)`, q.Project, m.Source.Run, q.RunID, canonicalJSON(receipt))
	return err
}

type InvestigationWait struct {
	Run, Reason, Owner, NextAction, EffectState string
	Stop                                        *PublicWorkStop
	Observation                                 [32]byte
	ResumeSupported                             bool
}

// Exhaustion limits new diagnostic work, not the original completion intent.
// Count the same current graph Nodes as registerInvestigation; do not refill it.
func investigationAnalysisLimitReached(ctx context.Context, tx *sql.Tx, source InvestigationSource) (bool, error) {
	snapshot, _, err := loadClaimSnapshot(ctx, tx, ClaimCommand{Project: source.Project, Goal: source.Goal}, 1)
	if err != nil {
		return false, err
	}
	graph := lineageTask(snapshot.Bundle, source.Task).Graph
	if graph.Development == nil || graph.Development.ConflictAnalysis == nil {
		return false, nil
	}
	var count uint32
	for _, node := range graph.Nodes {
		if node.Investigation != nil {
			count++
		}
	}
	return count >= graph.Development.ConflictAnalysis.MaxAnalyses, nil
}

func refreshInvestigationObservation(ctx context.Context, tx *sql.Tx, out *InvestigationQuery) error {
	current, allowed, err := investigationObservation(ctx, tx, out.Source)
	if err != nil {
		return err
	}
	out.Observation = current
	if out.Decision != nil && out.Decision.Action == "observe" {
		out.WakeReady = allowed && out.Decision.Observation != current
	}
	if out.Wait != nil {
		out.WakeReady = allowed && out.Wait.ResumeSupported && out.Wait.Observation != [32]byte{} && out.Wait.Observation != current
	}
	return nil
}

func readInvestigationWait(ctx context.Context, tx *sql.Tx, out *InvestigationQuery) error {
	var raw []byte
	var run string
	err := tx.QueryRowContext(ctx, `SELECT id,result FROM flow_runs WHERE project=? AND graph_id=? AND node_id=? ORDER BY graph_revision DESC,ordinal DESC LIMIT 1`, out.Source.Project, out.Analysis.Revision.ID, out.Analysis.Node).Scan(&run, &raw)
	if err != nil {
		return err
	}
	var c SettleCommand
	if err = json.Unmarshal(raw, &c); err != nil {
		return err
	}
	out.Run = run
	if c.Reason == "invalid_investigation_proposal" && resumable(c, "") {
		out.RedesignRun = run
		return nil
	}
	w := &InvestigationWait{Run: run, Reason: c.Reason, EffectState: c.EffectState, Owner: "maestro-conductor", NextAction: "inspect_investigation_evidence", Stop: publicWorkStop(c.Stop), ResumeSupported: resumable(c, "")}
	if c.Stop != nil {
		w.Reason, w.NextAction = c.Stop.Reason, c.Stop.NextAction
	}
	if c.EffectState != "settled" {
		w.Owner, w.NextAction = "studio_effect_owner", "confirm_exact_effect_receipt"
	}
	if c.Class == "budget_exhausted" {
		w.Owner, w.NextAction = "operator", "review_execution_policy"
	}
	err = tx.QueryRowContext(ctx, `SELECT evidence FROM flow_events WHERE project=? AND run_id=? AND json_extract(evidence,'$.AnalysisRun')=? ORDER BY sequence DESC LIMIT 1`, out.Source.Project, run, run).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil {
		var receipt investigationWaitReceipt
		if err = json.Unmarshal(raw, &receipt); err != nil {
			return err
		}
		w.Observation = receipt.Observation
	}
	out.Wait = w
	return nil
}
