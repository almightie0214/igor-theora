package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

var ErrInvestigation = errors.New("investigation_rejected")

// InvestigationSource references the original settled stop. It grants neither
// workspace access nor permission to resume the source.
type InvestigationSource struct {
	Incident, ParentRun                string
	Project                            ProjectKey
	Goal                               GoalID
	Task                               TaskID
	WorkUnit                           WorkID
	Run                                string
	ResultDigest                       [32]byte
	Intent                             [32]byte
	Stop                               *WorkStop
	Conflict                           *IntegrationConflictNotification `json:",omitempty"`
	Reason, RemainingWork, EffectState string
	CheckpointDigest                   [32]byte
}

func persistConflictInvestigationSource(ctx context.Context, tx *sql.Tx, q ExecutionRequest, c SettleCommand, digest [32]byte, conflict *IntegrationConflictNotification) error {
	if conflict == nil {
		return nil
	}
	snapshot, _, err := loadClaimSnapshot(ctx, tx, ClaimCommand{Project: q.Project, Goal: q.Goal})
	if err != nil {
		return err
	}
	task := lineageTask(snapshot.Bundle, q.Task)
	n := InvestigationSource{
		Incident: conflict.Identity, Project: q.Project, Goal: q.Goal, Task: q.Task,
		WorkUnit: q.WorkUnit, Run: q.RunID, ResultDigest: digest, Intent: TaskIntentDigest(snapshot.Bundle, task),
		Conflict: conflict, Reason: "integration_conflict", RemainingWork: c.RemainingWork,
		EffectState: c.EffectState, CheckpointDigest: sha256.Sum256(c.Checkpoint),
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO flow_investigations(project,source,evidence) VALUES(?,?,?)`, q.Project, q.RunID, canonicalJSON(n)); err != nil {
		return err
	}
	if _, err = settleConflictReservation(ctx, tx, *conflict); err != nil {
		return err
	}
	return persistConflictReceipt(ctx, tx, IntegrationConflictReceipt{Identity: conflict.Identity, WorkflowRun: conflict.WorkflowRun, Incident: conflict.Identity})
}

type InvestigationMaterial struct {
	Source     InvestigationSource
	Generation uint64
	Correction string
}

type InvestigationRequest struct {
	Project           ProjectKey
	CommandID, Source string
}

type InvestigationReceipt struct {
	Source      string
	WorkUnit    WorkID
	Generation  uint64
	WorkflowRun string
}

type InvestigationQuery struct {
	AnalysisLimitReached bool
	Current              bool
	Observation          [32]byte
	WakeReady            bool
	Wait                 *InvestigationWait
	Source               InvestigationSource
	Analysis             *InvestigationReceipt
	State                WorkState
	Run                  string
	Proposal             *ClaimArtifact
	Decision             *InvestigationDecision
	RedesignRun          string
	OwnerObservation     [32]byte
	ApplyObservation     [32]byte
	OwnerEvidence        []InvestigationOwnerEvidence
}

type InvestigationOwnerEvidence struct {
	Owner, State, Reference string
	Digest                  [32]byte
	ObservedAt              time.Time
}

type InvestigationDecision struct {
	CompletionRecovery            bool `json:",omitempty"`
	Observation, OwnerObservation [32]byte
	Action, Reason, Artifact      string
	Recovery                      string `json:",omitempty"`
	Resumed                       bool
}

const investigationSchema = `CREATE TABLE IF NOT EXISTS flow_investigations (
 project TEXT NOT NULL, source TEXT NOT NULL, evidence BLOB NOT NULL,
 analysis BLOB, decision BLOB, PRIMARY KEY(project,source));`

func persistInvestigationSource(ctx context.Context, tx *sql.Tx, q ExecutionRequest, c SettleCommand, digest [32]byte) error {
	if c.Outcome == string(DevelopmentConflict) {
		return nil
	}
	if c.Stop == nil && c.Class != "effect_unknown" && c.Reason != "executor_preflight_failed" && !RuntimeInvestigationReason(c.Reason) {
		return nil
	}
	snapshot, _, err := loadClaimSnapshot(ctx, tx, ClaimCommand{Project: q.Project, Goal: q.Goal})
	if err != nil {
		return err
	}
	// Recovery's own obstruction stays attached to its existing source. The
	// domain consumers remain the only owners of prerequisite/conflict sources.
	node := lineageNode(lineageTask(snapshot.Bundle, q.Task).Workflow, q.WorkUnit)
	if c.Reason == "executor_preflight_failed" {
		if binding, ok := developmentBinding(lineageTask(snapshot.Bundle, q.Task).Workflow, q.WorkUnit); ok && binding.Stage == DevelopmentGate {
			return nil // Gate has its exact no-start continuation owner.
		}
	}
	if node.Investigation != nil {
		return persistInvestigationWait(ctx, tx, q, *node.Investigation)
	}
	parent, eligible := investigationSourceParent(lineageTask(snapshot.Bundle, q.Task).Workflow, q.WorkUnit)
	if !eligible {
		return nil
	}
	b := snapshot.Bundle
	n := InvestigationSource{Project: q.Project, Goal: q.Goal, Task: q.Task, WorkUnit: q.WorkUnit, Run: q.RunID, Intent: TaskIntentDigest(b, lineageTask(b, q.Task)), Stop: c.Stop, Reason: c.Reason, RemainingWork: c.RemainingWork, EffectState: c.EffectState, CheckpointDigest: sha256.Sum256(c.Checkpoint)}
	n.Incident, n.ParentRun = q.RunID, parent
	if parent != "" {
		if err = inheritInvestigationIncident(ctx, tx, &n, parent); err != nil {
			return err
		}
	}
	n.ResultDigest = digest
	_, err = tx.ExecContext(ctx, `INSERT INTO flow_investigations(project,source,evidence) VALUES(?,?,?)`, q.Project, q.RunID, canonicalJSON(n))
	return err
}

// RuntimeInvestigationReason reports failures that require current runtime
// validation before an explicit execution start may continue the work.
func RuntimeInvestigationReason(reason string) bool {
	switch reason {
	case "execution_investigation_required", "runtime_state_conflict", "runtime_capability_unavailable", "runtime_source_missing":
		return true
	default:
		return false
	}
}

// RuntimeContinuationReason reports settled runtime outcomes that an explicit
// execution start may continue after current authority is revalidated.
func RuntimeContinuationReason(reason string) bool {
	return reason == "waiting" || reason == "submission_not_started" || RuntimeInvestigationReason(reason)
}

func inheritInvestigationIncident(ctx context.Context, tx *sql.Tx, n *InvestigationSource, parent string) error {
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT evidence FROM flow_investigations WHERE project=? AND source=?`, n.Project, parent).Scan(&raw); err != nil {
		return err
	}
	var previous InvestigationSource
	if json.Unmarshal(raw, &previous) != nil || previous.Incident == "" || previous.Task != n.Task || previous.Goal != n.Goal {
		return ErrInvestigation
	}
	n.Incident = previous.Incident
	return nil
}

func readInvestigation(ctx context.Context, tx *sql.Tx, project ProjectKey, source string) (out InvestigationQuery, err error) {
	var raw, analysis, decision []byte
	err = tx.QueryRowContext(ctx, `SELECT evidence,analysis,decision FROM flow_investigations WHERE project=? AND source=?`, project, source).Scan(&raw, &analysis, &decision)
	if err != nil {
		return out, err
	}
	if err = json.Unmarshal(raw, &out.Source); err != nil {
		return out, err
	}
	out.OwnerEvidence = []InvestigationOwnerEvidence{investigationFlowOwnerEvidence(out.Source)}
	out.OwnerObservation = investigationOwnerObservation(out.OwnerEvidence)
	out.ApplyObservation = sha256.Sum256(canonicalJSON(struct {
		Run, Incident string
		Result        [32]byte
		Owners        [32]byte
	}{out.Source.Run, out.Source.Incident, out.Source.ResultDigest, out.OwnerObservation}))
	if len(decision) != 0 {
		if err = json.Unmarshal(decision, &out.Decision); err != nil {
			return out, err
		}
	}
	if len(analysis) == 0 {
		out.AnalysisLimitReached, err = investigationAnalysisLimitReached(ctx, tx, out.Source)
		if err == nil {
			err = refreshInvestigationObservation(ctx, tx, &out)
		}
		return out, err
	}
	if err = json.Unmarshal(analysis, &out.Analysis); err != nil {
		return out, err
	}
	err = readInvestigationOutcome(ctx, tx, &out)
	if err == nil {
		err = refreshInvestigationObservation(ctx, tx, &out)
	}
	if err == nil && out.completionRecoveryCandidate() {
		out.AnalysisLimitReached, err = investigationAnalysisLimitReached(ctx, tx, out.Source)
	}
	return
}

func investigationFlowOwnerEvidence(source InvestigationSource) InvestigationOwnerEvidence {
	digest := sha256.Sum256(canonicalJSON(struct {
		Incident, Reason, RemainingWork, EffectState string
		Intent, CheckpointDigest                     [32]byte
		Stop                                         *WorkStop
	}{source.Incident, source.Reason, source.RemainingWork, source.EffectState, source.Intent, source.CheckpointDigest, source.Stop}))
	return InvestigationOwnerEvidence{Owner: "flow", State: "observed", Reference: "flow-incident:" + source.Incident, Digest: digest, ObservedAt: time.Now().UTC()}
}

func investigationOwnerObservation(evidence []InvestigationOwnerEvidence) [32]byte {
	stable := make([]InvestigationOwnerEvidence, len(evidence))
	copy(stable, evidence)
	for i := range stable {
		stable[i].ObservedAt = time.Time{}
	}
	return sha256.Sum256(canonicalJSON(stable))
}

func readInvestigationOutcome(ctx context.Context, tx *sql.Tx, out *InvestigationQuery) error {
	project := out.Source.Project
	var err error
	err = tx.QueryRowContext(ctx, `SELECT n.state,COALESCE(n.accepted_run_id,'') FROM flow_work_records n JOIN flow_tasks t ON t.project=n.project AND t.workflow_id=n.workflow_id  WHERE t.project=? AND t.id=? AND n.id=?`, project, out.Source.Task, out.Analysis.WorkUnit).Scan(&out.State, &out.Run)
	if err != nil {
		return err
	}
	if out.State != WorkSucceeded {
		if out.State == WorkParked || out.State == WorkFailed {
			return readInvestigationWait(ctx, tx, out)
		}
		return nil
	}
	outputs, err := readRunArtifacts(ctx, tx, project, out.Run)
	if err != nil {
		return err
	}
	a, err := readClaimArtifact(ctx, tx, project, outputs["repair_proposal"])
	if err == nil {
		out.Proposal = &a
	}
	return err
}

func (r Root) QueryInvestigations(ctx context.Context, project ProjectKey) (out []InvestigationQuery, err error) {
	return r.queryInvestigations(ctx, project, false)
}

// Notification polling excludes completed dispositions; durable history remains
// available through QueryInvestigations and Maestro's acknowledged projection.
func (r Root) QueryInvestigationNotifications(ctx context.Context, project ProjectKey) ([]InvestigationQuery, error) {
	return r.queryInvestigations(ctx, project, true)
}

func (r Root) queryInvestigations(ctx context.Context, project ProjectKey, notifications bool) (out []InvestigationQuery, err error) {
	if r.store == nil {
		return nil, ErrRuntimeUnavailable
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		graphs := make(map[string]WorkflowSpecification)
		query := `SELECT source FROM flow_investigations WHERE project=?`
		if notifications {
			query += ` AND (decision IS NULL OR json_extract(decision,'$.Action') IN ('observe','revise_plan'))`
		}
		rows, e := tx.QueryContext(ctx, query+` ORDER BY source`, project)
		if e != nil {
			return e
		}
		var ids []string
		for rows.Next() {
			var id string
			if e = rows.Scan(&id); e != nil {
				rows.Close()
				return e
			}
			ids = append(ids, id)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return e
		}
		for _, id := range ids {
			item, e := readInvestigation(ctx, tx, project, id)
			if e != nil {
				return e
			}
			key := string(item.Source.Goal) + "\x00" + string(item.Source.Task)
			graph, ok := graphs[key]
			if !ok {
				snapshot, _, loadErr := loadClaimSnapshot(ctx, tx, ClaimCommand{Project: project, Goal: item.Source.Goal})
				if loadErr != nil {
					return loadErr
				}
				graph = lineageTask(snapshot.Bundle, item.Source.Task).Workflow
				graphs[key] = graph
			}
			currentErr := investigationSourceCurrent(ctx, tx, item.Source, graph)
			if currentErr != nil && !errors.Is(currentErr, ErrInvestigation) && !errors.Is(currentErr, sql.ErrNoRows) {
				return currentErr
			}
			item.Current = currentErr == nil
			out = append(out, item)
		}
		return nil
	})
	return
}

func cloneInvestigation(m *InvestigationMaterial) *InvestigationMaterial {
	if m == nil {
		return nil
	}
	var out InvestigationMaterial
	_ = json.Unmarshal(canonicalJSON(m), &out)
	return &out
}

func investigationSourceParent(g WorkflowSpecification, id WorkID) (string, bool) {
	for _, node := range g.Units {
		if node.ID != id {
			continue
		}
		if node.Investigation != nil {
			return "", false
		}
		if node.InvestigationContinuation != nil {
			return node.InvestigationContinuation.SourceRun, true
		}
		return "", true
	}
	return "", false
}
