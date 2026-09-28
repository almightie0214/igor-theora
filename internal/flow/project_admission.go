package flow

import (
	"context"
	"database/sql"
	"slices"
	"time"
)

// ProjectClaimCommand selects across the approved, fixed membership of one
// Project. Resources come from trusted adapters, not UI-authored authority.
// A nil map denotes resource-free execution; explicit maps must cover candidates.
type ProjectClaimCommand struct {
	ExpectedWork map[GoalID]map[NodeID][32]byte `json:",omitzero"`
	Project      ProjectKey
	CommandID    string
	ReplayClass  ReplayClass
	Resources    map[GoalID]map[NodeID]ExecutionResources `json:",omitzero"`
}

// ClaimProject admits one priority/stable-identity candidate under the same
// transaction, receipts, leases and fences as Claim. It is not a polling loop.
func (r Root) ClaimProject(ctx context.Context, c ProjectClaimCommand) (ClaimReceipt, error) {
	if r.store == nil {
		return ClaimReceipt{}, ErrRuntimeUnavailable
	}
	if err := validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return ClaimReceipt{}, err
	}
	if c.ReplayClass == "" {
		c.ReplayClass = ReplayUnknown
	}
	if c.ReplayClass != ReplayUnknown && c.ReplayClass != ReplaySideEffectFree {
		return ClaimReceipt{}, invalid(InvalidPolicy, "replay_class", "unknown class")
	}
	digest := commandDigest("project_claim", c)
	resources, resourceErr := normalizePreviewResources(c.Resources)
	command := ClaimCommand{Project: c.Project, CommandID: c.CommandID, ReplayClass: c.ReplayClass}
	return r.claimPrepared(ctx, command, digest, resourceErr, func(tx *sql.Tx, rt *runtimeState) (ExecutionRequest, string, error) {
		if err := validatePreparedWork(ctx, tx, c.Project, c.ExpectedWork, rt); err != nil {
			return ExecutionRequest{}, "", err
		}
		q, reason, err := prepareProjectClaim(ctx, tx, command, resources, rt)
		if err == nil && reason == "" && c.ExpectedWork != nil {
			if c.ExpectedWork[q.Goal][q.Node] == [32]byte{} {
				return ExecutionRequest{}, "", ErrWorkRequirementStale
			}
		}
		return q, reason, err
	})
}

// ClaimProjectWork atomically pins Flow's prepared Agent selection with the
// NodeRun claim after checking Crew's owner-defined current projection.
func (r Root) ClaimProjectWork(ctx context.Context, c ProjectClaimCommand, plan WorkAgentPlan) (ClaimReceipt, error) {
	if r.store == nil {
		return ClaimReceipt{}, ErrRuntimeUnavailable
	}
	if err := validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return ClaimReceipt{}, err
	}
	if c.ReplayClass == "" {
		c.ReplayClass = ReplayUnknown
	}
	if c.ReplayClass != ReplayUnknown && c.ReplayClass != ReplaySideEffectFree || plan.Registry.Project != c.Project {
		return ClaimReceipt{}, ErrInvalidResult
	}
	digest := commandDigest("project_work_claim", struct {
		Command ProjectClaimCommand
		Plan    WorkAgentPlan
	}{c, plan})
	resources, resourceErr := normalizePreviewResources(c.Resources)
	command := ClaimCommand{Project: c.Project, CommandID: c.CommandID, ReplayClass: c.ReplayClass}
	return r.claimPrepared(ctx, command, digest, resourceErr, func(tx *sql.Tx, rt *runtimeState) (ExecutionRequest, string, error) {
		if err := validatePreparedWork(ctx, tx, c.Project, c.ExpectedWork, rt); err != nil {
			return ExecutionRequest{}, "", err
		}
		q, reason, err := prepareProjectClaim(ctx, tx, command, resources, rt)
		if err != nil || reason != "" {
			return q, reason, err
		}
		selection, found := projectWorkAgentSelection(plan, q)
		if c.ExpectedWork == nil || c.ExpectedWork[q.Goal][q.Node] == ([32]byte{}) {
			return ExecutionRequest{}, "", ErrWorkRequirementStale
		}
		if !found {
			material, err := readClaimDefinition(ctx, tx, q)
			if err != nil {
				return ExecutionRequest{}, "", err
			}
			material, err = readClaimInputs(ctx, tx, q, material)
			if err != nil {
				return ExecutionRequest{}, "", err
			}
			work, err := resolveWorkContract(ctx, tx, q, material)
			if err != nil || work.Role != "" {
				return ExecutionRequest{}, "", ErrWorkRequirementStale
			}
			return q, "", nil
		}
		if c.ExpectedWork[q.Goal][q.Node] != selection.WorkDigest {
			return ExecutionRequest{}, "", ErrWorkRequirementStale
		}
		if err := validateCrewWorkRegistry(ctx, tx, plan.Registry); err != nil {
			return ExecutionRequest{}, "", err
		}
		if err := recordWorkAgent(ctx, tx, q, plan.Registry, selection); err != nil {
			return ExecutionRequest{}, "", err
		}
		return q, "", nil
	})
}

func projectWorkAgentSelection(plan WorkAgentPlan, q ExecutionRequest) (WorkAgentSelection, bool) {
	i := slices.IndexFunc(plan.Selections, func(selection WorkAgentSelection) bool { return selection.Goal == q.Goal && selection.Node == q.Node })
	if i >= 0 {
		return plan.Selections[i], true
	}
	return WorkAgentSelection{}, false
}

func prepareProjectClaim(ctx context.Context, tx *sql.Tx, c ClaimCommand, resources map[GoalID]map[NodeID]ExecutionResources, rt *runtimeState) (ExecutionRequest, string, error) {
	var empty ExecutionRequest
	blockers, err := loadEffectiveExecutionHolds(ctx, tx, ExecutionTarget{Project: c.Project})
	if err != nil {
		return empty, "", err
	}
	if len(blockers) != 0 {
		return empty, "execution_held", nil
	}
	if reason, err := executionPauseAdmission(ctx, tx, c.Project); err != nil || reason != "" {
		return empty, reason, err
	}
	scope, _, reason, err := scopeClaimAdmission(ctx, tx, c.Project)
	if err != nil || reason != "" {
		return empty, reason, err
	}
	// A full Project may still transfer ownership of a slot it already holds.
	if waiting, found, err := prepareResumedClaim(ctx, tx, c, scope, rt); found || err != nil {
		return waiting, "", err
	}
	if reason != "" {
		return empty, reason, nil
	}
	return prepareFreshProjectClaim(ctx, tx, c, resources, rt, scope)
}

// Fresh candidate selection is separate from transferring existing ownership.
func prepareFreshProjectClaim(ctx context.Context, tx *sql.Tx, c ClaimCommand, resources map[GoalID]map[NodeID]ExecutionResources, rt *runtimeState, scope ExecutionScopeReceipt) (ExecutionRequest, string, error) {
	var empty ExecutionRequest
	// Freeze retry time across selection and the Goal claim's final revalidation.
	clock := *rt
	now := rt.policy.Now()
	clock.policy.Now = func() time.Time { return now }
	snapshot, err := loadScopePreviewSnapshot(ctx, tx, c.Project, ExecutionScopeSelection{}, &clock)
	if err != nil {
		return empty, "", err
	}
	p := ExecutionScopePreview{Observation: snapshot.Observation, Control: snapshot.Control}
	for _, ref := range scope.Members {
		p.Decision.Required = append(p.Decision.Required, ScopeRequiredTask{Ref: ref})
	}
	request := ScopePreviewRequest{Project: c.Project, Resources: resources}
	if err = observeScopeCandidates(ctx, tx, request, snapshot, &p); err != nil {
		return empty, "", err
	}
	if len(p.ClaimCandidates) == 0 {
		progress, err := scopeProgress(c.Project, snapshot)
		if err != nil {
			return empty, "", err
		}
		if progress.Complete {
			return empty, "scope_complete", nil
		}
		return empty, projectAdmissionWait(p), nil
	}
	c.Goal = p.ClaimCandidates[0].Ref.Goal
	// An explicit Project map cannot turn a missing Goal into resource-free authority.
	c.Resources = resources[c.Goal]
	return prepareClaim(ctx, tx, c, c.Resources, &clock)
}

func projectAdmissionWait(p ExecutionScopePreview) string {
	for _, code := range []string{"resource_wait", "integration_wait", "parked", "failed", "retry_wait"} {
		for _, node := range p.Nodes {
			for _, reason := range node.Reasons {
				if reason.Code == code {
					return code
				}
			}
		}
	}
	return "waiting_dependency"
}

// DispatchProjectReady drains one Project-wide ready frontier. Use a fresh
// command after an accepted completion to admit newly ready descendants.
func (r Root) DispatchProjectReady(ctx context.Context, c ProjectClaimCommand, execute func(context.Context, ExecutionRequest) (SettleReceipt, error)) (*DispatchBatch, error) {
	command := DispatchCommand{Claim: ClaimCommand{Project: c.Project, CommandID: c.CommandID}}
	expected := cloneExpectedWork(c.ExpectedWork)
	return r.dispatchReady(ctx, command, execute, func(ctx context.Context, next ClaimCommand) (ClaimReceipt, error) {
		nextCommand := c
		nextCommand.CommandID = next.CommandID
		nextCommand.ExpectedWork = expected
		receipt, err := r.ClaimProject(ctx, nextCommand)
		if err == nil && receipt.Request != nil {
			delete(expected[receipt.Request.Goal], receipt.Request.Node)
			if len(expected[receipt.Request.Goal]) == 0 {
				delete(expected, receipt.Request.Goal)
			}
		}
		return receipt, err
	})
}

func cloneExpectedWork(source map[GoalID]map[NodeID][32]byte) map[GoalID]map[NodeID][32]byte {
	if source == nil {
		return nil
	}
	out := make(map[GoalID]map[NodeID][32]byte, len(source))
	for goal, nodes := range source {
		out[goal] = make(map[NodeID][32]byte, len(nodes))
		for node, digest := range nodes {
			out[goal][node] = digest
		}
	}
	return out
}
