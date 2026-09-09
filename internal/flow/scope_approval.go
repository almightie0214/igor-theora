package flow

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"reflect"
)

var ErrScopePreviewStale = errors.New("scope_preview_stale: fresh preview required")

// ApproveExecutionScopeCommand replaces the Project's scope, never cancels Runs.
// The caller must be a trusted operator command adapter, not an agent permission
// declaration. Resources have the same trusted-adapter contract as preview/Claim.
// ExpectedGraphs fences the entire current Project inventory, not only endpoints.
type ApproveExecutionScopeCommand struct {
	Project               ProjectKey
	CommandID             string
	Selection             ExecutionScopeSelection
	Resources             map[GoalID]map[NodeID]ExecutionResources
	ExpectedScopeRevision uint64
	ExpectedGraphs        []ScopeGraphRevision
	PreviewDigest         [32]byte
}

// ExecutionScopeReceipt is immutable approval evidence. Members are frozen Task
// identities, not a live re-evaluation of Selection or permission to dispatch.
// Revision zero from QueryExecutionScope means no scope has been approved.
type ExecutionScopeReceipt struct {
	Project       ProjectKey
	CommandID     string
	Revision      uint64
	Selection     ExecutionScopeSelection
	Graphs        []ScopeGraphRevision
	PreviewDigest [32]byte
	Members       []ScopeTaskRef
	Change        ScopeChange
}

func (r Root) ApproveExecutionScope(ctx context.Context, c ApproveExecutionScopeCommand) (ExecutionScopeReceipt, error) {
	return r.approveExecutionScope(ctx, c, normalizePreviewResources)
}

// The resource resolver is explicit so replay tests can detect any filesystem
// access without relying on platform-specific unavailable share timeouts.
func (r Root) approveExecutionScope(ctx context.Context, c ApproveExecutionScopeCommand, normalize func(map[GoalID]map[NodeID]ExecutionResources) (map[GoalID]map[NodeID]ExecutionResources, error)) (ExecutionScopeReceipt, error) {
	var out ExecutionScopeReceipt
	if err := validateScopeApprovalEncoding(c); err != nil {
		return out, err
	}
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	c.Selection = canonicalScopeSelection(c.Selection)
	c.ExpectedGraphs = sortValues(c.ExpectedGraphs)
	// Replay must not re-resolve filesystem resources or current inventory after
	// restart. The original resource declaration remains part of command identity.
	digest := commandDigest("approve_execution_scope", c)
	s := r.store
	found, err := s.lookupScopeApprovalReceipt(ctx, c, digest, &out)
	if err != nil {
		return ExecutionScopeReceipt{}, err
	}
	if found {
		return out, nil
	}
	resources, resourceErr := normalize(c.Resources)
	s.admission.Lock()
	defer s.admission.Unlock()
	err = s.write(ctx, func(tx *sql.Tx) error {
		found, err := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if err != nil || found {
			return err
		}
		if s.runtime.epoch == 0 {
			return ErrRuntimeUnavailable
		}
		if resourceErr != nil {
			return resourceErr
		}
		request := ScopePreviewRequest{Project: c.Project, Selection: c.Selection, Resources: resources}
		p, err := validateScopeApproval(ctx, tx, c, request, &s.runtime)
		if err != nil {
			return err
		}
		out = ExecutionScopeReceipt{Project: c.Project, CommandID: c.CommandID, Revision: p.ScopeRevision + 1, Selection: p.Selection, Graphs: p.Graphs, PreviewDigest: p.CandidateDigest, Change: p.Change}
		for _, task := range p.Decision.Required {
			out.Members = append(out.Members, task.Ref)
		}
		if err = persistCommand(ctx, tx, c.Project, c.CommandID, string(c.Project), "", digest, out); err != nil {
			return err
		}
		return persistExecutionScope(ctx, tx, out)
	})
	if err != nil {
		return ExecutionScopeReceipt{}, err
	}
	return out, nil
}

// Reject lossy JSON encoding before receipt lookup, including map keys that the
// static definition UTF-8 walker intentionally does not traverse.
func validateScopeApprovalEncoding(c ApproveExecutionScopeCommand) error {
	if err := validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return err
	}
	if err := validateUTF8Value(reflect.ValueOf(c), "scope.command"); err != nil {
		return err
	}
	for goal, nodes := range c.Resources {
		for node, resource := range nodes {
			value := struct {
				Goal     GoalID
				Node     NodeID
				Resource ExecutionResources
			}{goal, node, resource}
			if err := validateUTF8Value(reflect.ValueOf(value), "scope.resources"); err != nil {
				return err
			}
		}
		if err := validateUTF8Value(reflect.ValueOf(goal), "scope.resources.goal"); err != nil {
			return err
		}
	}
	return nil
}

func validateScopeApproval(ctx context.Context, tx *sql.Tx, c ApproveExecutionScopeCommand, request ScopePreviewRequest, rt *runtimeState) (ExecutionScopePreview, error) {
	var out ExecutionScopePreview
	snapshot, err := loadScopePreviewSnapshot(ctx, tx, c.Project, rt)
	if err != nil {
		return out, err
	}
	if snapshot.Revision != c.ExpectedScopeRevision || snapshot.Revision >= math.MaxInt64 {
		return out, ErrScopePreviewStale
	}
	var graphs []ScopeGraphRevision
	for _, goal := range snapshot.Goals {
		graphs = append(graphs, ScopeGraphRevision{Goal: goal.Snapshot.Bundle.ID, Graph: goal.Snapshot.Bundle.Graph})
	}
	if !reflect.DeepEqual(sortValues(graphs), c.ExpectedGraphs) {
		return out, ErrScopePreviewStale
	}
	out, err = buildScopePreview(request, snapshot)
	if err != nil {
		return ExecutionScopePreview{}, err
	}
	if out.CandidateDigest != c.PreviewDigest {
		return ExecutionScopePreview{}, ErrScopePreviewStale
	}
	// Re-observe capacity/resource waits without reserving anything; availability
	// changes do not invalidate the semantic digest or grant dispatch authority.
	if err = observeScopeCandidates(ctx, tx, request, snapshot, &out); err != nil {
		return ExecutionScopePreview{}, err
	}
	return out, nil
}
