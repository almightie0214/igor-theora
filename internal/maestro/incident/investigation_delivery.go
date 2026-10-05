package incident

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// A terminal Flow notification may disappear before its reply reaches Maestro.
// Drain sealed outstanding deliveries first, independently of active polling.
func (s *ConflictIncidents) reconcilePendingInvestigations(ctx context.Context, peer InvestigationFlow, project flow.ProjectKey) error {
	s.writer.Lock()
	rows, err := s.db.QueryContext(ctx, `SELECT command FROM maestro_investigation_commands WHERE project=? AND receipt IS NULL ORDER BY command_id`, project)
	if err != nil {
		s.writer.Unlock()
		return err
	}
	var commands []flow.InvestigationCommand
	for rows.Next() {
		var raw []byte
		var c flow.InvestigationCommand
		if err = rows.Scan(&raw); err != nil {
			break
		}
		if err = json.Unmarshal(raw, &c); err != nil {
			break
		}
		commands = append(commands, c)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	s.writer.Unlock()
	if err != nil {
		return err
	}
	for _, c := range commands {
		receipt, err := peer.ApplyInvestigation(ctx, c)
		if err != nil {
			return err
		}
		if err = s.saveInvestigationReceipt(ctx, c, receipt); err != nil {
			return err
		}
	}
	return nil
}

func (s *ConflictIncidents) saveInvestigationReceipt(ctx context.Context, c flow.InvestigationCommand, receipt flow.InvestigationDecision) error {
	if receipt.Artifact != c.Artifact || receipt.Resumed != (receipt.Action == "continue_work") {
		return flow.ErrInvestigation
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE maestro_investigation_commands SET receipt=? WHERE project=? AND command_id=?`, mustInvestigationJSON(receipt), c.Project, c.CommandID); err != nil {
			return err
		}
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT observation FROM maestro_investigations WHERE project=? AND source=?`, c.Project, c.Source).Scan(&raw); err != nil {
			return err
		}
		var observation Observation
		if err := json.Unmarshal(raw, &observation); err != nil {
			return err
		}
		applyInvestigationObservation(&observation, receipt)
		_, err := tx.ExecContext(ctx, `UPDATE maestro_investigations SET observation=? WHERE project=? AND source=?`, mustInvestigationJSON(observation), c.Project, c.Source)
		return err
	})
}

func applyInvestigationObservation(o *Observation, r flow.InvestigationDecision) {
	o.DecisionState, o.DecisionReason, o.DecisionAction = "applied", r.Reason, flow.ConflictRepairAction(r.Action)
	switch r.Action {
	case "abandon":
		o.State, o.NextOwner = "execution_failed", "flow"
	case "continue_work":
		o.State, o.NextOwner = "continuation_requested", "flow"
	case "fresh_work":
		o.State, o.NextOwner = "fresh_execution_requested", "flow"
	case "user_decision":
		o.State, o.NextOwner = "waiting_for_user", "operator"
	case "observe":
		o.State, o.NextOwner = "observing", "maestro-conductor"
	}
}
