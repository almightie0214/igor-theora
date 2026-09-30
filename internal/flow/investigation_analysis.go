package flow

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
)

// RequestInvestigation installs ordinary read-only Conductor work. Source
// success is deliberately not an incoming dependency of the analysis node.
func (r Root) RequestInvestigation(ctx context.Context, c InvestigationRequest) (out InvestigationReceipt, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err = validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	digest := commandDigest("investigation_request", c)
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		found, e := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if e != nil || found {
			return e
		}
		item, e := readInvestigation(ctx, tx, c.Project, c.Source)
		if e != nil {
			return e
		}
		if item.Decision != nil {
			return ErrInvestigation
		}
		var linked int
		if e = tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_investigations WHERE project=? AND source=?`, c.Project, c.Source).Scan(&linked); e != nil {
			return e
		}
		if linked == 0 {
			if _, e = tx.ExecContext(ctx, `INSERT INTO flow_investigations(project,source,evidence) VALUES(?,?,?)`, c.Project, c.Source, canonicalJSON(item.Source)); e != nil {
				return e
			}
		}
		if item.Analysis != nil {
			out = *item.Analysis
		} else {
			if r.store.runtime.epoch == 0 {
				return ErrRuntimeUnavailable
			}
			out, e = registerInvestigation(ctx, tx, InvestigationMaterial{Source: item.Source, Generation: 1})
			if e != nil {
				return e
			}
			if _, e = tx.ExecContext(ctx, `UPDATE flow_investigations SET analysis=? WHERE project=? AND source=?`, canonicalJSON(out), c.Project, c.Source); e != nil {
				return e
			}
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, c.Source, c.Source, digest, out)
	})
	return
}

func investigationPolicy(ctx context.Context, tx *sql.Tx, n InvestigationSource, b GoalBundle, g WorkflowSpecification) error {
	if g.Development == nil || g.Development.ConflictAnalysis == nil || TaskIntentDigest(b, lineageTask(b, n.Task)) != n.Intent {
		return fmt.Errorf("%w: source Task intent or investigation policy changed",ErrInvestigation)
	}
	allowed := g.Development.ConflictAnalysis.InvestigateStops
	if !allowed && g.Development.ConflictRepair != nil && g.Development.ConflictRepair.PrerequisiteRecovery {
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_prerequisites WHERE project=? AND source=?`, n.Project, n.Run).Scan(&count); err != nil {
			return err
		}
		allowed = count == 1
	}
	if !allowed {
		return fmt.Errorf("%w: source policy excludes investigation",ErrInvestigation)
	}
	scope, reason, err := scopeClaimAdmission(ctx, tx, n.Project)
	if err != nil {
		return err
	}
	if reason != "" || !slices.Contains(scope.Members, ScopeTaskRef{Goal: n.Goal, Task: n.Task}) {
		return fmt.Errorf("%w: current Task scope unavailable (active=%t,epoch=%d,reason=%s)",ErrInvestigation,scope.Active,scope.Epoch,reason)
	}
	control, err := loadExecutionControl(ctx, tx, n.Project)
	if err != nil {
		return err
	}
	if control.Paused {
		return fmt.Errorf("%w: Project execution is paused",ErrInvestigation)
	}
	return nil
}

func registerInvestigation(ctx context.Context, tx *sql.Tx, material InvestigationMaterial) (out InvestigationReceipt, err error) {
	n := material.Source
	q := ExecutionRequest{Project: n.Project, Goal: n.Goal, Task: n.Task, WorkUnit: n.WorkUnit, RunID: n.Run}
	b, g, _, err := loadDevelopmentSnapshot(ctx, tx, q)
	if err != nil {
		return out, err
	}
	if err = investigationPolicy(ctx, tx, n, b, g); err != nil {
		return out, fmt.Errorf("investigation current intent/control: %w", err)
	}
	if err = investigationSourceCurrent(ctx, tx, n, g); err != nil {
		return out, fmt.Errorf("investigation current source work: %w", err)
	}
	id := WorkID(fmt.Sprintf("%s/investigation/%d", n.Run, material.Generation))
	p := g.Development.ConflictAnalysis
	var existing uint32
	for _, node := range g.Units {
		if node.Investigation != nil {
			existing++
		}
	}
	if existing >= p.MaxAnalyses {
		return out, ErrInvestigation
	}
	definition := WorkUnit{ID: id, Key: WorkKey(id), ExecutorKey: p.ExecutorKey, Policy: &p.Retry, Outcomes: []string{"analyzed"}, Outputs: []Port{{Name: "repair_proposal", Type: "repair_proposal"}}, Investigation: &material}
	next := buildInvestigationRevision(b, g, n, definition)
	if err = ValidateBundle(n.Project, next); err != nil {
		return out, err
	}
	plan := DevelopmentExpansionPlan{Identity: string(id), Source: n.WorkUnit, WorkflowRun: g.WorkflowRun, TaskState: TaskActive, AddUnits: []DevelopmentExpansionWork{{ID: id, State: WorkPending}}}
	q.WorkflowRun = g.WorkflowRun
	if err = persistDevelopmentRevision(ctx, tx, q, next, plan); err != nil {
		return out, err
	}
	if err = settleProjections(ctx, tx, q); err != nil {
		return out, err
	}
	return InvestigationReceipt{Source: n.Run, WorkUnit: id, Generation: material.Generation, WorkflowRun: lineageTask(next, n.Task).Workflow.WorkflowRun}, nil
}

func investigationSourceCurrent(ctx context.Context, tx *sql.Tx, n InvestigationSource, g WorkflowSpecification) error {
	var latest, state string
	var digest []byte
	if err := tx.QueryRowContext(ctx, `SELECT id,state,result_digest FROM flow_execution_records WHERE project=? AND workflow_id=? AND work_unit=? ORDER BY execution_sequence DESC LIMIT 1`, n.Project, g.WorkflowRun, n.WorkUnit).Scan(&latest, &state, &digest); err != nil {
		return err
	}
	if latest != n.Run || state != "suspended" || !equalDigest(digest, n.ResultDigest) {
		return ErrInvestigation
	}
	var current WorkState
	if err := tx.QueryRowContext(ctx, `SELECT state FROM flow_work_records WHERE project=? AND workflow_id=?  AND id=?`, n.Project, g.WorkflowRun, n.WorkUnit).Scan(&current); err != nil {
		return err
	}
	if current != WorkParked {
		return ErrInvestigation
	}
	return nil
}

func buildInvestigationRevision(b GoalBundle, g WorkflowSpecification, n InvestigationSource, definition WorkUnit) GoalBundle {
	next := canonicalBundle(b)
	for i := range next.Tasks {
		if next.Tasks[i].ID != n.Task {
			continue
		}
		graph := &next.Tasks[i].Workflow
		for _, node := range graph.Units {
			if node.ID == n.WorkUnit {
				definition.Inputs = slices.Clone(node.Inputs)
			}
		}
		definition.SourceWork = n.WorkUnit
		graph.Units = append(graph.Units, definition)
		for _, edge := range g.Requirements {
			if edge.To == n.WorkUnit && edge.Kind == Consumes {
				edge.To = definition.ID
				graph.Requirements = append(graph.Requirements, edge)
			}
		}

	}
	return canonicalBundle(next)
}
