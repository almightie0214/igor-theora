package bridge

import (
	"context"
	"crypto/sha256"
	"fmt"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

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
