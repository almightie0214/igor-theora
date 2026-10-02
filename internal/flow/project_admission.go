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
	ExpectedWork map[GoalID]map[WorkID][32]byte `json:",omitzero"`
	// ExcludedWork authenticates dependency-ready candidates that a trusted
	// adapter could not prepare for this transfer. They remain pending.
	ExcludedWork map[GoalID]map[WorkID][32]byte `json:",omitzero"`
	Project      ProjectKey
	CommandID    string
	ReplayClass  ReplayClass
	Resources    map[GoalID]map[WorkID]ExecutionResources `json:",omitzero"`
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
		if err := validatePreparedWork(ctx, tx, c.Project, submittedProjectWork(c), rt); err != nil {
			return ExecutionRequest{}, "", err
		}
		q, reason, err := prepareProjectClaim(ctx, tx, command, resources, c.ExcludedWork, rt)
		if err == nil && reason == "" && c.ExpectedWork != nil {
			if c.ExpectedWork[q.Goal][q.WorkUnit] == [32]byte{} {
				return ExecutionRequest{}, "", ErrWorkRequirementStale
			}
		}
		return q, reason, err
	})
}

// ClaimProjectWork atomically pins Flow's prepared Agent selection with the
// execution claim after checking Crew's owner-defined current projection.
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
		if err := validatePreparedWork(ctx, tx, c.Project, submittedProjectWork(c), rt); err != nil {
			return ExecutionRequest{}, "", err
		}
		q, reason, err := prepareProjectClaim(ctx, tx, command, resources, c.ExcludedWork, rt)
		if err != nil || reason != "" {
			return q, reason, err
		}
		selection, found := projectWorkAgentSelection(plan, q)
		if c.ExpectedWork == nil || c.ExpectedWork[q.Goal][q.WorkUnit] == ([32]byte{}) {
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
		if c.ExpectedWork[q.Goal][q.WorkUnit] != selection.WorkDigest {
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
	i := slices.IndexFunc(plan.Selections, func(selection WorkAgentSelection) bool {
		return selection.Goal == q.Goal && selection.WorkUnit == q.WorkUnit
	})
	if i >= 0 {
		return plan.Selections[i], true
	}
	return WorkAgentSelection{}, false
}

func submittedProjectWork(c ProjectClaimCommand) map[GoalID]map[WorkID][32]byte {
	out := cloneExpectedWork(c.ExpectedWork)
	if out == nil && c.ExcludedWork != nil {
		out = make(map[GoalID]map[WorkID][32]byte)
	}
	for goal, nodes := range c.ExcludedWork {
		if out[goal] == nil {
			out[goal] = make(map[WorkID][32]byte)
		}
		for node, digest := range nodes {
			if out[goal][node] != ([32]byte{}) {
				out[goal][node] = [32]byte{}
				continue
			}
			out[goal][node] = digest
		}
	}
	return out
}

func prepareProjectClaim(ctx context.Context, tx *sql.Tx, c ClaimCommand, resources map[GoalID]map[WorkID]ExecutionResources, excluded map[GoalID]map[WorkID][32]byte, rt *runtimeState) (ExecutionRequest, string, error) {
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
	scope, reason, err := scopeClaimAdmission(ctx, tx, c.Project)
	if err != nil || reason != "" {
		return empty, reason, err
	}
	// A full Project may still transfer ownership of a slot it already holds.
	if waiting, found, err := prepareEligibleResumedClaim(ctx, tx, c, scope, rt, func(q ExecutionRequest) bool { return !projectWorkExcluded(excluded, q) }); found || err != nil {
		return waiting, "", err
	}
	if reason != "" {
		return empty, reason, nil
	}
	return prepareFreshProjectClaim(ctx, tx, c, resources, excluded, rt, scope)
}

// Fresh candidate selection is separate from transferring existing ownership.
func prepareFreshProjectClaim(ctx context.Context, tx *sql.Tx, c ClaimCommand, resources map[GoalID]map[WorkID]ExecutionResources, excluded map[GoalID]map[WorkID][32]byte, rt *runtimeState, scope ExecutionScopeReceipt) (ExecutionRequest, string, error) {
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
	count := len(p.ClaimCandidates)
	p.ClaimCandidates, err = completionRecoveryProjectCandidates(ctx, tx, scope, snapshot, p.ClaimCandidates)
	if err != nil {
		return empty, "", err
	}
	if count != 0 && len(p.ClaimCandidates) == 0 {
		return empty, "completion_recovery_pending", nil
	}
	p.ClaimCandidates = slices.DeleteFunc(p.ClaimCandidates, func(candidate ScopePreviewNode) bool {
		return excluded[candidate.Ref.Goal][candidate.WorkUnit] != ([32]byte{})
	})
	if len(p.ClaimCandidates) == 0 {
		progress, err := scopeProgress(c.Project, snapshot)
		if err != nil {
			return empty, "", err
		}
		if progress.Complete {
			return empty, "scope_complete", nil
		}
		if len(excluded) != 0 {
			return empty, "preparation_wait", nil
		}
		return empty, projectAdmissionWait(p), nil
	}
	c.Goal = p.ClaimCandidates[0].Ref.Goal
	// An explicit Project map cannot turn a missing Goal into resource-free authority.
	c.Resources = resources[c.Goal]
	return prepareClaim(ctx, tx, c, c.Resources, &clock)
}

func projectWorkExcluded(excluded map[GoalID]map[WorkID][32]byte, q ExecutionRequest) bool {
	return excluded[q.Goal][q.WorkUnit] != ([32]byte{})
}

func projectAdmissionWait(p ExecutionScopePreview) string {
	for _, code := range []string{"resource_wait", "integration_wait", "parked", "failed", "retry_wait"} {
		for _, node := range p.Units {
			for _, reason := range node.Reasons {
				if reason.Code == code {
					return code
				}
			}
		}
	}
	return "waiting_dependency"
}

func cloneExpectedWork(source map[GoalID]map[WorkID][32]byte) map[GoalID]map[WorkID][32]byte {
	if source == nil {
		return nil
	}
	out := make(map[GoalID]map[WorkID][32]byte, len(source))
	for goal, nodes := range source {
		out[goal] = make(map[WorkID][32]byte, len(nodes))
		for node, digest := range nodes {
			out[goal][node] = digest
		}
	}
	return out
}
