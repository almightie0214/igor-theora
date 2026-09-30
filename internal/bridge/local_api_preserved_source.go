package bridge

import (
	"context"
	"github.com/almightie0214/igor-theora/internal/flow"
	"slices"
)

type localPreservedSourceCommand struct {
	Project                                                                                              flow.ProjectKey
	Source, Command, Workflow, SourceWorkflow, AccountingIdentity, AccountingContext, WorkspaceExecution string
	Task                                                                                                 flow.TaskID
}

type localPreservedSourceQuery struct {
	Project flow.ProjectKey
	Source  string
}

type localPreservedSourceReconciliation struct {
	Project         flow.ProjectKey
	Source, Command string
}

type localPreservedSourceReceipt struct {
	Source, Command                string
	SourceDigest, AccountingDigest [32]byte
	Connection                     *flow.PreservedSourceConnectionReceipt     `json:",omitempty"`
	Effects                        *flow.PreservedSourceReconciliationReceipt `json:",omitempty"`
}

func (h *LocalAPI) preservedSourceRoutes(owner Root) {
	h.routes["/api/storage/source/reconcile"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c localPreservedSourceReconciliation) (any, error) {
		path, ok := h.config.PreservedSources[c.Source]
		if !ok {
			return nil, ErrPreservedSourceProtected
		}
		receipt, err := owner.ReconcilePreservedSource(ctx, PreservedSourceReconciliationCommand{Project: c.Project, Source: c.Source, Command: c.Command, Path: path})
		return localPreservedSourceReceipt{Source: c.Source, Command: c.Command, SourceDigest: receipt.Observation.Digest, Effects: &receipt.Effects}, err
	})}
	h.routes["/api/storage/source/query"] = localRoute{execute: localCommand(func(ctx context.Context, q localPreservedSourceQuery) (any, error) {
		if _, ok := h.config.PreservedSources[q.Source]; !ok {
			return nil, ErrPreservedSourceProtected
		}
		status, err := owner.flow.QueryPreservedSource(ctx, q.Source)
		status.Protection.Workflows = slices.DeleteFunc(status.Protection.Workflows, func(w flow.PreservedSourceWorkflow) bool { return w.Project != q.Project })
		return status, err
	})}
	h.routes["/api/storage/source/activate"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c localPreservedSourceCommand) (any, error) {
		path, ok := h.config.PreservedSources[c.Source]
		if !ok {
			return nil, ErrPreservedSourceProtected
		}
		receipt, err := owner.ActivatePreservedSource(ctx, PreservedSourceActivationCommand{Project: c.Project, Source: c.Source, Command: c.Command, Path: path, Workflow: c.Workflow, SourceWorkflow: c.SourceWorkflow, AccountingIdentity: c.AccountingIdentity, AccountingContext: c.AccountingContext, WorkspaceExecution: c.WorkspaceExecution, Task: c.Task})
		return localPreservedSourceReceipt{Source: c.Source, Command: c.Command, SourceDigest: receipt.Seal.Digest, AccountingDigest: receipt.Accounting.Digest, Connection: receipt.Connection}, err
	})}
}
