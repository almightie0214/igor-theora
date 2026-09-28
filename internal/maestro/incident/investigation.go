package incident

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/internal/flow"
)

type InvestigationFlow interface {
	QueryInvestigations(context.Context, flow.ProjectKey) ([]flow.InvestigationQuery, error)
	RequestInvestigation(context.Context, flow.InvestigationRequest) (flow.InvestigationReceipt, error)
	ApplyInvestigation(context.Context, flow.InvestigationCommand) (flow.InvestigationDecision, error)
	ReplanInvestigation(context.Context, flow.ReplanInvestigationCommand) (flow.InvestigationReceipt, error)
}

const investigationSchema = `CREATE TABLE IF NOT EXISTS maestro_investigations (
 project TEXT NOT NULL,source TEXT NOT NULL,observation BLOB NOT NULL,
 PRIMARY KEY(project,source));
 CREATE TABLE IF NOT EXISTS maestro_investigation_commands (
 project TEXT NOT NULL,command_id TEXT NOT NULL,source TEXT NOT NULL,command BLOB NOT NULL,receipt BLOB,
 PRIMARY KEY(project,command_id));`

func (s *ConflictIncidents) ReconcileInvestigations(ctx context.Context, peer InvestigationFlow, project flow.ProjectKey) error {
	if err := s.reconcilePendingInvestigations(ctx, peer, project); err != nil {
		return err
	}
	items, err := peer.QueryInvestigations(ctx, project)
	if err != nil {
		return err
	}
	var failures []error
	for _, item := range items {
		if err = s.reconcileInvestigation(ctx, peer, item); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func (s *ConflictIncidents) reconcileInvestigation(ctx context.Context, peer InvestigationFlow, item flow.InvestigationQuery) error {
	n, observation := item.Source, investigationObservation(item)
	if err := s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO maestro_investigations(project,source,observation) VALUES(?,?,?) ON CONFLICT(project,source) DO UPDATE SET observation=excluded.observation WHERE maestro_investigations.observation!=excluded.observation`, n.Project, n.Run, mustInvestigationJSON(observation))
		return err
	}); err != nil {
		return err
	}
	if item.AnalysisLimitReached {
		return nil // Completion recovery owns the next safe path; no new analysis allowance.
	}
	if item.Decision != nil && item.Analysis == nil {
		return nil
	}
	if item.Analysis == nil {
		_, err := peer.RequestInvestigation(ctx, flow.InvestigationRequest{Project: n.Project, Source: n.Run, CommandID: n.Run + "/investigation-request"})
		return err
	}
	if item.Proposal == nil {
		if item.Wait != nil && item.WakeReady {
			return requestInvestigationWake(ctx, peer, item, item.Wait.Run)
		}
		if item.RedesignRun != "" {
			_, err := peer.ReplanInvestigation(ctx, flow.ReplanInvestigationCommand{Project: n.Project, Source: n.Run, ExpectedRun: item.RedesignRun, CommandID: n.Run + "/investigation-correct/" + item.RedesignRun})
			return err
		}
		return nil
	}
	receipt, err := s.deliverInvestigationPlan(ctx, peer, item)
	if err != nil {
		return err
	}
	if receipt.Action == "revise_plan" {
		_, err = peer.ReplanInvestigation(ctx, flow.ReplanInvestigationCommand{Project: n.Project, Source: n.Run, ExpectedRun: item.Run, CommandID: n.Run + "/investigation-replan/" + item.Run})
	}
	if receipt.Action == "observe" && item.WakeReady {
		return requestInvestigationWake(ctx, peer, item, item.Run)
	}
	return err
}

func investigationObservation(item flow.InvestigationQuery) Observation {
	n := item.Source
	o := Observation{Identity: "investigation/" + n.Incident, Source: n.Run, Goal: n.Goal, Task: n.Task, State: IncidentOpen, NextOwner: "maestro-conductor", AnalysisRun: item.Run}
	if item.Analysis != nil {
		o.AnalysisNode, o.State = item.Analysis.Node, IncidentInvestigating
	}
	if item.Decision != nil {
		applyInvestigationObservation(&o, *item.Decision)
	}
	if item.Wait != nil {
		o.State, o.AnalysisRun, o.NextOwner = "waiting", item.Wait.Run, item.Wait.Owner
		o.DecisionState, o.DecisionAction, o.DecisionReason = "waiting", flow.ConflictRepairAction(item.Wait.NextAction), item.Wait.Reason
	}
	return o
}

func requestInvestigationWake(ctx context.Context, peer InvestigationFlow, item flow.InvestigationQuery, run string) error {
	c := flow.ReplanInvestigationCommand{Project: item.Source.Project, Source: item.Source.Run, ExpectedRun: run, ExpectedObservation: item.Observation, CommandID: fmt.Sprintf("%s/investigation-wake/%s/%x", item.Source.Run, run, item.Observation)}
	_, err := peer.ReplanInvestigation(ctx, c)
	return err
}

func (s *ConflictIncidents) deliverInvestigationPlan(ctx context.Context, peer InvestigationFlow, item flow.InvestigationQuery) (receipt flow.InvestigationDecision, err error) {
	n := item.Source
	c := flow.InvestigationCommand{Project: n.Project, Source: n.Run, CommandID: n.Run + "/investigation-apply/" + item.Run, AnalysisRun: item.Run, Artifact: item.Proposal.Binding.ID, Digest: item.Proposal.Digest}
	if err := s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO maestro_investigation_commands(project,command_id,source,command) VALUES(?,?,?,?) ON CONFLICT(project,command_id) DO NOTHING`, n.Project, c.CommandID, n.Run, mustInvestigationJSON(c))
		if err != nil {
			return err
		}
		var raw, prior []byte
		if err = tx.QueryRowContext(ctx, `SELECT command,receipt FROM maestro_investigation_commands WHERE project=? AND command_id=?`, n.Project, c.CommandID).Scan(&raw, &prior); err != nil {
			return err
		}
		if len(prior) != 0 {
			if err := json.Unmarshal(prior, &receipt); err != nil {
				return err
			}
		}
		return json.Unmarshal(raw, &c)
	}); err != nil {
		return receipt, err
	}
	if receipt.Artifact != "" {
		return receipt, nil
	}
	receipt, err = peer.ApplyInvestigation(ctx, c)
	if err != nil {
		return receipt, err
	}
	if receipt.Artifact != c.Artifact || receipt.Resumed != (receipt.Action == "continue_work") {
		return receipt, flow.ErrInvestigation
	}
	err = s.saveInvestigationReceipt(ctx, c, receipt)
	return receipt, err
}

func mustInvestigationJSON(v any) []byte { raw, _ := json.Marshal(v); return raw }

func (p *processFlowPeer) QueryInvestigations(ctx context.Context, project flow.ProjectKey) (out []flow.InvestigationQuery, err error) {
	err = p.call(ctx, "investigation/query", struct{ Project flow.ProjectKey }{project}, &out)
	return
}
func (p *processFlowPeer) RequestInvestigation(ctx context.Context, c flow.InvestigationRequest) (out flow.InvestigationReceipt, err error) {
	err = p.call(ctx, "investigation/request", c, &out)
	return
}
func (p *processFlowPeer) ApplyInvestigation(ctx context.Context, c flow.InvestigationCommand) (out flow.InvestigationDecision, err error) {
	err = p.call(ctx, "investigation/apply", c, &out)
	return
}

func (p *processFlowPeer) ReplanInvestigation(ctx context.Context, c flow.ReplanInvestigationCommand) (out flow.InvestigationReceipt, err error) {
	err = p.call(ctx, "investigation/replan", c, &out)
	return
}
