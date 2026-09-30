package bridge

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Existing Investigation judgments select a fresh perspective. Bridge first
// observes the stopped native writer and retains current code/index, then hands
// owner receipts to the effect-free Studio preparation and Flow selection CAS.
func (a *agentRuntime) prepareFreshWorkPerspective(ctx context.Context, q flow.ExecutionRequest, request studio.WorkExecutionRequest, expected flow.WorkContextSelection) (flow.WorkContextSelection, error) {
	proposal := freshWorkPerspective(&request)
	if proposal == nil || proposal.SourceRun != expected.ContextSourceRun {
		return flow.WorkContextSelection{}, flow.ErrStaleRun
	}
	source, err := a.store.WorkExecutionManifest(ctx, string(q.Project), proposal.SourceRun)
	if err != nil {
		return flow.WorkContextSelection{}, err
	}
	ended, err := a.store.StoppedWorkspaceEvidence(ctx, source)
	if err != nil {
		return flow.WorkContextSelection{}, err
	}
	w, err := a.store.WorkSessionWorkspace(ctx, source)
	if err != nil {
		return flow.WorkContextSelection{}, err
	}
	preservation, err := a.preservePerspectiveWorkspace(ctx, q, w)
	if err != nil {
		return flow.WorkContextSelection{}, err
	}
	facts, err := json.Marshal(struct {
		Task       *studio.TaskMaterial
		Evidence   [32]byte
		Claim      string
		Unverified string
	}{request.Material, proposal.SourceResultDigest, proposal.Guidance, "Prior diagnosis is a claim; verify it against current code and cited owner evidence."})
	if err != nil {
		return flow.WorkContextSelection{}, err
	}
	accounting := expected.AccountingSourceRun
	if source.Admission.Accounting != nil {
		accounting = source.Admission.Accounting.SourceExecution
	}
	if accounting == "" {
		accounting = proposal.SourceRun
	}
	prepared, err := a.store.PrepareWorkSession(ctx, studio.PrepareWorkSessionCommand{Project: string(q.Project), CommandID: "prepare-perspective-" + q.RunID, WorkflowRun: q.WorkflowRun, Purpose: q.SessionPurpose, ContextKey: q.ContextKey, Fresh: true, Handoff: studio.WorkSessionHandoff{Goal: string(q.Goal), Task: string(q.Task), Reason: proposal.Guidance, Facts: facts, SourceExecution: proposal.SourceRun, WorkspaceSourceRun: proposal.SourceRun, AccountingSourceRun: accounting, Preservation: &preservation, WriterEnded: true}})
	if err != nil {
		return flow.WorkContextSelection{}, err
	}
	raw, err := json.Marshal(struct {
		Writer       [32]byte
		Preservation studio.WorkPreservation
	}{ended, preservation})
	if err != nil {
		return flow.WorkContextSelection{}, errors.Join(studio.ErrConflict, err)
	}
	return a.root.flow.SelectWorkContext(ctx, flow.SelectWorkContextCommand{Project: q.Project, CommandID: "select-perspective-" + q.RunID, Request: q, Expected: expected, Preparation: prepared.ID, Session: prepared.Session, HandoffDigest: prepared.Digest, SourceResultDigest: proposal.SourceResultDigest, WriterEnded: true, WorkspaceSourceRun: proposal.SourceRun, AccountingSourceRun: accounting, WorkspaceEvidence: sha256.Sum256(raw), Fresh: true, Reason: proposal.Guidance})
}

func (a *agentRuntime) preservePerspectiveWorkspace(ctx context.Context, q flow.ExecutionRequest, w studio.WorktreeReceipt) (p studio.WorkPreservation, err error) {
	original, err := a.root.flow.ReadExecutionOperationSource(ctx, q.Project, q.RunID, "perspective-snapshot")
	if errors.Is(err, sql.ErrNoRows) {
		err = a.withDevelopmentEffect(ctx, q, checkpointOperationKey(w.GitRepository, q.WorkflowRun, q.ContextKey), "perspective-snapshot", func() (bool, error) {
			var e error
			p, e = studio.PreserveWorkflowWork(ctx, w, q.WorkflowRun, q.ContextKey, "perspective-"+q.RunID, a.developmentLease(q, w.Origin))
			return e == nil, e
		})
		return p, err
	}
	if err != nil {
		return p, err
	}
	p, err = studio.ReadWorkflowPreservation(ctx, w, q.WorkflowRun, q.ContextKey, "perspective-"+q.RunID)
	if err != nil {
		return p, err
	}
	if original.Operation.State != "settled" {
		raw, e := json.Marshal(p)
		if e != nil {
			return p, e
		}
		err = a.confirmOwnerOperation(ctx, original, sha256.Sum256(raw))
	}
	return p, err
}

func (a *agentRuntime) reconcilePerspectiveSnapshot(ctx context.Context, source flow.ExecutionOperationSource) error {
	q := source.Request
	m, err := a.store.WorkExecutionManifest(ctx, string(q.Project), q.WorkspaceSourceRun)
	if err != nil {
		return err
	}
	w, err := a.store.WorkSessionWorkspace(ctx, m)
	if err != nil {
		return err
	}
	p, err := studio.ReadWorkflowPreservation(ctx, w, q.WorkflowRun, q.ContextKey, "perspective-"+q.RunID)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return a.confirmOwnerOperation(ctx, source, sha256.Sum256(raw))
}

func checkpointOperationKey(repository, workflow, key string) string {
	return repository + "#" + studio.WorkflowCheckpointReference(workflow, key)
}
