package incident

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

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
	identities := make([]string, 0, len(items))
	for _, item := range items {
		identities = append(identities, investigationObservation(item).Identity)
	}
	index, err := s.loadInvestigationIndex(ctx, project, identities)
	if err != nil {
		return err
	}
	for _, item := range items {
		index.active[item.Source.Run] = true
	}
	var failures []error
	for _, item := range items {
		if err = s.reconcileInvestigationWithIndex(ctx, peer, item, index); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func (s *ConflictIncidents) reconcileInvestigation(ctx context.Context, peer InvestigationFlow, item flow.InvestigationQuery) error {
	index, err := s.loadInvestigationIndex(ctx, item.Source.Project, []string{investigationObservation(item).Identity})
	if err != nil {
		return err
	}
	index.active[item.Source.Run] = true
	return s.reconcileInvestigationWithIndex(ctx, peer, item, index)
}

func (s *ConflictIncidents) reconcileInvestigationWithIndex(ctx context.Context, peer InvestigationFlow, item flow.InvestigationQuery, index *investigationIndex) error {
	n, observation := item.Source, investigationObservation(item)
	duplicate, leader := index.suppression(n.Run, observation)
	if err := s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO maestro_investigations(project,source,observation) VALUES(?,?,?) ON CONFLICT(project,source) DO UPDATE SET observation=excluded.observation WHERE maestro_investigations.observation!=excluded.observation`, n.Project, n.Run, mustInvestigationJSON(observation))
		return err
	}); err != nil {
		return err
	}
	index.replace(n.Run, observation)
	return s.reconcileInvestigationState(ctx, peer, item, duplicate, leader)
}

func (s *ConflictIncidents) reconcileInvestigationState(ctx context.Context, peer InvestigationFlow, item flow.InvestigationQuery, duplicate bool, leader Observation) error {
	if item.CompletionRecoveryEligible() {
		return s.reconcileExhaustedInvestigation(ctx, peer, item, duplicate, leader)
	}
	if item.Analysis == nil {
		return s.reconcileUnanalysedInvestigation(ctx, peer, item, duplicate, leader)
	}
	if item.Proposal == nil {
		return reconcilePendingInvestigation(ctx, peer, item)
	}
	return s.reconcileInvestigationProposal(ctx, peer, item)
}

func (s *ConflictIncidents) reconcileUnanalysedInvestigation(ctx context.Context, peer InvestigationFlow, item flow.InvestigationQuery, duplicate bool, leader Observation) error {
	if item.Decision != nil {
		return s.reconcileInvestigationDecision(ctx, peer, item, duplicate, leader)
	}
	if !item.Current {
		return nil
	}
	if duplicate && leader.DecisionState != "applied" {
		return nil
	}
	if duplicate && reusableInvestigationDisposition(leader.DecisionAction) {
		_, err := s.deliverEquivalentDisposition(ctx, peer, item, leader)
		return err
	}
	n := item.Source
	_, err := peer.RequestInvestigation(ctx, flow.InvestigationRequest{Project: n.Project, Source: n.Run, CommandID: n.Run + "/investigation-request"})
	return err
}

func (s *ConflictIncidents) reconcileInvestigationDecision(ctx context.Context, peer InvestigationFlow, item flow.InvestigationQuery, duplicate bool, leader Observation) error {
	if !item.Current || item.Decision.Action != "observe" {
		return nil
	}
	if duplicate && leader.DecisionState == "applied" && reusableInvestigationDisposition(leader.DecisionAction) && leader.DecisionAction != "observe" {
		_, err := s.deliverEquivalentDisposition(ctx, peer, item, leader)
		return err
	}
	if item.WakeReady {
		return requestInvestigationWake(ctx, peer, item, item.Source.Run)
	}
	return nil
}

func reconcilePendingInvestigation(ctx context.Context, peer InvestigationFlow, item flow.InvestigationQuery) error {
	if !item.Current {
		return nil
	}
	if item.Wait != nil && item.WakeReady {
		return requestInvestigationWake(ctx, peer, item, item.Wait.Run)
	}
	if item.RedesignRun == "" {
		return nil
	}
	n := item.Source
	_, err := peer.ReplanInvestigation(ctx, flow.ReplanInvestigationCommand{Project: n.Project, Source: n.Run, ExpectedRun: item.RedesignRun, CommandID: n.Run + "/investigation-correct/" + item.RedesignRun})
	return err
}

func (s *ConflictIncidents) reconcileInvestigationProposal(ctx context.Context, peer InvestigationFlow, item flow.InvestigationQuery) error {
	n := item.Source
	receipt, err := s.deliverInvestigationPlan(ctx, peer, item)
	if err != nil {
		return err
	}
	if receipt.Action == "revise_plan" && item.Current {
		_, err = peer.ReplanInvestigation(ctx, flow.ReplanInvestigationCommand{Project: n.Project, Source: n.Run, ExpectedRun: item.Run, CommandID: n.Run + "/investigation-replan/" + item.Run})
	}
	if receipt.Action == "observe" && item.Current && item.WakeReady {
		return requestInvestigationWake(ctx, peer, item, item.Run)
	}
	return err
}

func investigationObservation(item flow.InvestigationQuery) Observation {
	n := item.Source
	o := Observation{Identity: "investigation/" + n.Incident, Source: n.Run, Goal: n.Goal, Task: n.Task, State: IncidentOpen, NextOwner: "maestro-conductor", AnalysisRun: item.Run, Evidence: item.OwnerObservation, Current: item.Current}
	if item.Analysis != nil {
		o.AnalysisNode, o.State = item.Analysis.WorkUnit, IncidentInvestigating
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

type investigationEvidenceKey struct {
	identity string
	evidence [32]byte
}

type investigationIndex struct {
	byEvidence map[investigationEvidenceKey]map[string]bool
	bySource   map[string]investigationEvidenceKey
	observed   map[string]Observation
	active     map[string]bool
}

func (s *ConflictIncidents) loadInvestigationIndex(ctx context.Context, project flow.ProjectKey, identities []string) (*investigationIndex, error) {
	index := &investigationIndex{byEvidence: make(map[investigationEvidenceKey]map[string]bool), bySource: make(map[string]investigationEvidenceKey), observed: make(map[string]Observation), active: make(map[string]bool)}
	query, args := `SELECT observation FROM maestro_investigations WHERE project=?`, []any{project}
	unique := make(map[string]bool)
	for _, identity := range identities {
		if !unique[identity] {
			unique[identity] = true
			args = append(args, identity)
		}
	}
	if len(args) > 1 {
		query += ` AND json_extract(observation,'$.Identity') IN (` + strings.TrimSuffix(strings.Repeat("?,", len(args)-1), ",") + `)`
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var prior Observation
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if json.Unmarshal(raw, &prior) != nil {
			return nil, flow.ErrInvestigation
		}
		index.replace(prior.Source, prior)
	}
	return index, rows.Err()
}

func investigationKey(observation Observation) investigationEvidenceKey {
	return investigationEvidenceKey{identity: observation.Identity, evidence: observation.Evidence}
}

func (i *investigationIndex) suppression(source string, observation Observation) (bool, Observation) {
	leader, leaderApplied, leaderCurrent, leaderDurable := source, observation.DecisionState == "applied", observation.Current, investigationObservationDurable(observation)
	for candidate := range i.byEvidence[investigationKey(observation)] {
		prior := i.observed[candidate]
		applied := prior.DecisionState == "applied"
		current := i.active[candidate] && prior.Current
		durable := investigationObservationDurable(prior)
		if !i.active[candidate] && !durable {
			continue
		}
		if applied && !leaderApplied || applied == leaderApplied && (durable && !leaderDurable || durable == leaderDurable && (current && !leaderCurrent || current == leaderCurrent && candidate < leader)) {
			leader, leaderApplied, leaderCurrent, leaderDurable = candidate, applied, current, durable
		}
	}
	return leader != source, i.observed[leader]
}

func investigationObservationDurable(observation Observation) bool {
	return observation.AnalysisNode != "" || observation.DecisionState != "" || observation.State != IncidentOpen
}

func reusableInvestigationDisposition(action flow.ConflictRepairAction) bool {
	switch action {
	case "continue_work", "fresh_work", "observe", "user_decision":
		return true
	default:
		return false
	}
}

func (i *investigationIndex) replace(source string, observation Observation) {
	if previous, ok := i.bySource[source]; ok {
		delete(i.byEvidence[previous], source)
		if len(i.byEvidence[previous]) == 0 {
			delete(i.byEvidence, previous)
		}
	}
	key := investigationKey(observation)
	if i.byEvidence[key] == nil {
		i.byEvidence[key] = make(map[string]bool)
	}
	i.byEvidence[key][source], i.bySource[source], i.observed[source] = true, key, observation
}

func requestInvestigationWake(ctx context.Context, peer InvestigationFlow, item flow.InvestigationQuery, run string) error {
	c := flow.ReplanInvestigationCommand{Project: item.Source.Project, Source: item.Source.Run, ExpectedRun: run, ExpectedObservation: item.Observation, ExpectedOwnerObservation: item.OwnerObservation, CommandID: fmt.Sprintf("%s/investigation-wake/%s/%x/%x", item.Source.Run, run, item.Observation, item.OwnerObservation)}
	_, err := peer.ReplanInvestigation(ctx, c)
	return err
}

func (s *ConflictIncidents) deliverInvestigationPlan(ctx context.Context, peer InvestigationFlow, item flow.InvestigationQuery) (receipt flow.InvestigationDecision, err error) {
	n := item.Source
	c := flow.InvestigationCommand{Project: n.Project, Source: n.Run, CommandID: n.Run + "/investigation-apply/" + item.Run, AnalysisRun: item.Run, Artifact: item.Proposal.Binding.ID, Digest: item.Proposal.Digest, OwnerObservation: item.OwnerObservation, ApplyObservation: item.ApplyObservation}
	return s.deliverInvestigationCommand(ctx, peer, c)
}

func (s *ConflictIncidents) deliverEquivalentDisposition(ctx context.Context, peer InvestigationFlow, item flow.InvestigationQuery, leader Observation) (flow.InvestigationDecision, error) {
	disposition := string(leader.DecisionAction)
	if disposition == "" {
		disposition = "observe"
	}
	c := flow.InvestigationCommand{
		Project: item.Source.Project, Source: item.Source.Run,
		CommandID:   fmt.Sprintf("%s/investigation-dedup/%s/%x", item.Source.Run, disposition, item.OwnerObservation),
		Disposition: disposition, OwnerObservation: item.OwnerObservation, ApplyObservation: item.ApplyObservation,
	}
	return s.deliverInvestigationCommand(ctx, peer, c)
}

func (s *ConflictIncidents) deliverInvestigationCommand(ctx context.Context, peer InvestigationFlow, c flow.InvestigationCommand) (receipt flow.InvestigationDecision, err error) {
	replayed := false
	if err := s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO maestro_investigation_commands(project,command_id,source,command) VALUES(?,?,?,?) ON CONFLICT(project,command_id) DO NOTHING`, c.Project, c.CommandID, c.Source, mustInvestigationJSON(c))
		if err != nil {
			return err
		}
		var raw, prior []byte
		if err = tx.QueryRowContext(ctx, `SELECT command,receipt FROM maestro_investigation_commands WHERE project=? AND command_id=?`, c.Project, c.CommandID).Scan(&raw, &prior); err != nil {
			return err
		}
		if len(prior) != 0 {
			if err := json.Unmarshal(prior, &receipt); err != nil {
				return err
			}
			replayed = true
		}
		return json.Unmarshal(raw, &c)
	}); err != nil {
		return receipt, err
	}
	if replayed {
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

// Exhaustion consumes no new analysis allowance. The ordinary command journal
// seals one owner recovery decision per observation, including uncertain replies.
func (s *ConflictIncidents) reconcileExhaustedInvestigation(ctx context.Context, peer InvestigationFlow, item flow.InvestigationQuery, duplicate bool, leader Observation) error {
	if !item.Current {
		return nil
	}
	if item.Decision != nil && item.Decision.Action != "observe" && item.Decision.Action != "revise_plan" {
		return nil
	}
	if item.Decision != nil && item.Decision.Action == "observe" && item.Decision.Observation == item.Observation && item.Decision.OwnerObservation == item.OwnerObservation {
		return nil
	}
	if duplicate && leader.DecisionState != "applied" {
		return nil
	}
	c := flow.InvestigationCommand{CompletionObservationOnly: duplicate, Project: item.Source.Project, Source: item.Source.Run, Disposition: flow.InvestigationCompletionRecovery, OwnerObservation: item.OwnerObservation, ApplyObservation: item.ApplyObservation, ExpectedObservation: item.Observation}
	c.CommandID = fmt.Sprintf("%s/completion-recovery/%x/%x/%x", item.Source.Run, item.Observation, item.OwnerObservation, item.ApplyObservation)
	_, err := s.deliverInvestigationCommand(ctx, peer, c)
	return err
}
