package bridge

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (a *agentRuntime) prepareWorkSelection(ctx context.Context, q flow.ExecutionRequest, request *studio.WorkExecutionRequest) error {
	selected, err := a.root.flow.WorkContextAdmission(ctx, q)
	if errors.Is(err, sql.ErrNoRows) {
		expected, e := a.root.flow.QueryWorkContextSelection(ctx, q.Project, q.WorkflowRun, q.SessionPurpose, q.ContextKey)
		if e != nil && !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if errors.Is(e, sql.ErrNoRows) {
			facts, e := json.Marshal(struct {
				Goal, Task string
				Work       json.RawMessage
				Checkpoint []byte
				Remaining  string
			}{request.Material.GoalObjective, request.Material.TaskObjective, request.Material.WorkUnit, q.Checkpoint, q.RemainingWork})
			if e != nil {
				return e
			}
			prepared, e := a.store.PrepareWorkSession(ctx, studio.PrepareWorkSessionCommand{Project: string(q.Project), CommandID: "prepare-context-" + q.RunID, WorkflowRun: q.WorkflowRun, Purpose: q.SessionPurpose, ContextKey: q.ContextKey, Handoff: studio.WorkSessionHandoff{Goal: string(q.Goal), Task: string(q.Task), Facts: facts, WorkspaceSourceRun: q.WorkspaceSourceRun, AccountingSourceRun: q.AccountingSourceRun}})
			if e != nil {
				return e
			}
			selected, err = a.root.flow.SelectWorkContext(ctx, flow.SelectWorkContextCommand{Project: q.Project, CommandID: "select-context-" + q.RunID, Request: q, Session: prepared.Session, Preparation: prepared.ID, HandoffDigest: prepared.Digest, WorkspaceSourceRun: q.WorkspaceSourceRun, AccountingSourceRun: q.AccountingSourceRun})
		} else if proposal := freshWorkPerspective(request); proposal != nil && proposal.SourceRun == expected.ContextSourceRun {
			selected, err = a.prepareFreshWorkPerspective(ctx, q, *request, expected)
		} else {
			if err = a.validateRetriedPerspective(ctx, q, *request, expected); err != nil {
				return err
			}
			selected, err = a.root.flow.SelectWorkContext(ctx, flow.SelectWorkContextCommand{Project: q.Project, CommandID: "select-context-" + q.RunID, Request: q, Expected: expected, Session: expected.Session, Preparation: expected.Preparation, HandoffDigest: expected.HandoffDigest})
		}
	}
	if err != nil {
		return err
	}
	bindSelectionRequest(request, selected)
	return nil
}

func (a *agentRuntime) validateRetriedPerspective(ctx context.Context, q flow.ExecutionRequest, request studio.WorkExecutionRequest, expected flow.WorkContextSelection) error {
	proposal := freshWorkPerspective(&request)
	if proposal == nil {
		return nil
	}
	p, err := a.store.QueryWorkSessionPreparation(ctx, string(q.Project), expected.Preparation)
	if err != nil {
		return err
	}
	if !p.Fresh || p.Handoff.SourceExecution != proposal.SourceRun {
		return flow.ErrStaleRun
	}
	return nil
}

func bindSelectionRequest(request *studio.WorkExecutionRequest, selected flow.WorkContextSelection) {
	request.SelectedSession, request.SelectionRevision, request.SelectionCommand = selected.Session, selected.Revision, selected.CommandID
	request.SessionPreparation, request.SessionHandoffDigest = selected.Preparation, selected.HandoffDigest
	request.ContextSourceRun, request.WorkspaceSourceRun, request.AccountingSourceRun = selected.ContextSourceRun, selected.WorkspaceSourceRun, selected.AccountingSourceRun
}

func freshWorkPerspective(q *studio.WorkExecutionRequest) *flow.InvestigationContinuation {
	var unit struct {
		InvestigationContinuation *flow.InvestigationContinuation
	}
	if q.Material == nil || json.Unmarshal(q.Material.WorkUnit, &unit) != nil || unit.InvestigationContinuation == nil || !unit.InvestigationContinuation.FreshPerspective {
		return nil
	}
	return unit.InvestigationContinuation
}

// Studio supplies conversation and preservation facts; Flow alone binds the
// current work context. This runs after admission, before any model dispatch.
func (a *agentRuntime) bindAdmittedWorkContext(ctx context.Context, q flow.ExecutionRequest, m studio.RunManifest) error {
	r := m.Admission.Origin.WorkExecution
	if r == nil || r.Project != string(q.Project) || r.Goal != string(q.Goal) || r.Task != string(q.Task) || r.WorkflowRun != q.WorkflowRun || r.WorkUnit != string(q.WorkUnit) || r.RunID != q.RunID || m.Admission.Session == "" {
		return studio.ErrConflict
	}
	accounting := q.RunID
	if m.Admission.Accounting != nil {
		accounting = m.Admission.Accounting.SourceExecution
	}
	token := sha256.Sum256([]byte(q.ClaimToken))
	_, err := a.root.flow.BindWorkContext(ctx, flow.BindWorkContextCommand{
		Project: q.Project, CommandID: fmt.Sprintf("work-context-%s-%x", m.ID, token), Request: q,
		Session: m.Admission.Session, WorkspaceSourceRun: q.RunID, AccountingSourceRun: accounting,
	})
	return err
}
