package bridge

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type taskDelegationPreviewRequest struct {
	Project flow.ProjectKey
	Goal    flow.GoalID
	Task    flow.TaskID
	Hours   int
}
type delegationRevokeRequest struct {
	Project                                  flow.ProjectKey
	Command, DelegationID, DelegationCommand string
}
type delegationTargetsRequest struct {
	Project flow.ProjectKey
	Tasks   []flow.ScopeTaskRef
}

func (h *LocalAPI) delegationCaller() studio.ProcessCaller {
	return studio.ProcessCaller{Project: string(h.config.Project), Principal: h.config.Principal, PolicyRevision: h.config.AuthorityRevision, Operator: h.config.Mutations}
}

// This preview is available before a Task starts. Host paths and owner intent
// are resolved here, never accepted from client JSON or a model's recommendation.
func (h *LocalAPI) taskDelegationPreview(ctx context.Context, s *developmentSession, goal flow.GoalID, task flow.TaskID, hours int, target permissionTarget) (permissionPreview, error) {
	if hours != 1 && hours != 4 && hours != 8 {
		return permissionPreview{}, errLocalJSON
	}
	scope, err := s.taskProcessScope(ctx, goal, task)
	if err != nil {
		return permissionPreview{}, err
	}
	var profile studio.ProcessProfile
	for _, p := range studio.ProcessProfiles() {
		if p.Platform == runtime.GOOS+"/"+runtime.GOARCH {
			profile = p
		}
	}
	if profile.ID == "" {
		return permissionPreview{}, studio.ErrProcessProfileStale
	}
	prior, err := s.rt.agents.store.CurrentProcessDelegation(ctx, string(h.config.Project), string(goal), string(task))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return permissionPreview{}, err
	}
	now := time.Now().UTC()
	approval := studio.ApprovalCommand{Project: string(h.config.Project), Command: sessionCommand(), Approver: h.config.Principal, PolicyRevision: h.config.AuthorityRevision, Profile: profile.ID, ProfileRevision: profile.Revision, Platform: profile.Platform, RiskRevision: profile.RiskRevision, RiskDigest: profile.RiskDigest, ScopeDigest: studio.ProcessDelegationScopeDigest(scope), ApprovedAt: now, ExpiresAt: now.Add(time.Duration(hours) * time.Hour)}
	v := permissionPreview{ID: approval.Command, Target: target, Approval: studio.ProcessDelegationCommand{ApprovalCommand: approval, Expected: prior.ID, Scope: scope}, ValidUntil: now.Add(5 * time.Minute)}
	h.permissions.previews[v.ID] = v
	return v, nil
}

func (h *LocalAPI) sessionDelegationRoutes(s *developmentSession) {
	h.routes["/api/development/delegation/targets"] = localRoute{execute: localCommand(func(ctx context.Context, c delegationTargetsRequest) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		out := []permissionTarget{}
		for _, ref := range c.Tasks {
			target, err := h.taskPermissionTarget(ctx, s, ref.Goal, ref.Task)
			if errors.Is(err, studio.ErrConflict) {
				continue
			}
			if err != nil {
				return nil, err
			}
			out = append(out, target)
		}
		return out, nil
	})}
	h.routes["/api/development/delegation/preview"] = localRoute{execute: localCommand(func(ctx context.Context, c taskDelegationPreviewRequest) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		target, err := h.taskPermissionTarget(ctx, s, c.Goal, c.Task)
		if err != nil {
			return nil, err
		}
		return h.taskDelegationPreview(ctx, s, c.Goal, c.Task, c.Hours, target)
	})}
	h.routes["/api/development/delegation/query"] = localRoute{execute: localCommand(func(ctx context.Context, c localQuery) (any, error) {
		return s.rt.agents.store.ProcessDelegationByCommand(ctx, h.delegationCaller(), string(c.Project), c.Command)
	})}
	h.routes["/api/development/delegation/revoke"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c delegationRevokeRequest) (any, error) {
		status, err := s.rt.agents.store.ProcessDelegationByCommand(ctx, h.delegationCaller(), string(c.Project), c.DelegationCommand)
		if err != nil {
			return nil, err
		}
		if status.Delegation.ID != c.DelegationID {
			return nil, studio.ErrConflict
		}
		if err = s.rt.agents.store.RevokeProcessDelegation(ctx, h.delegationCaller(), string(c.Project), c.DelegationID, c.Command); err != nil {
			return nil, err
		}
		return s.rt.agents.store.ProcessDelegationByCommand(ctx, h.delegationCaller(), string(c.Project), c.DelegationCommand)
	})}
}

func (h *LocalAPI) taskPermissionTarget(ctx context.Context, s *developmentSession, goal flow.GoalID, task flow.TaskID) (permissionTarget, error) {
	scope, err := s.taskProcessScope(ctx, goal, task)
	if err != nil {
		return permissionTarget{}, err
	}
	identity, _ := json.Marshal([]string{string(goal), string(task)})
	t := permissionTarget{Kind: "task", Run: fmt.Sprintf("task-%x", sha256.Sum256(identity)), Goal: goal, Task: task, Workspace: scope.WorktreeRoot, Scratch: scope.ScratchRoot, ScopeDigest: studio.ProcessDelegationScopeDigest(scope), Commands: []string{"Task 범위의 구조 검증과 승인된 Crew 도구 실행"}}
	for _, p := range studio.ProcessProfiles() {
		if p.Platform == runtime.GOOS+"/"+runtime.GOARCH {
			t.Profile = p
		}
	}
	d, err := s.rt.agents.store.CurrentProcessDelegation(ctx, string(h.config.Project), string(goal), string(task))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return t, err
	}
	t.DelegationID, t.DelegationCommand = d.ID, d.Payload.Command
	return t, nil
}
