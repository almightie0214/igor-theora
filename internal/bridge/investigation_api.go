package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"runtime/debug"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (s *LocalAPIServer) investigationRoutes(peer *LocalAPI) {
	owner := s.runtime.root.flow
	peer.routes["/internal/maestro/investigation/replan"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c flow.ReplanInvestigationCommand) (any, error) {
		return s.replanInvestigation(ctx, c)
	})}
	peer.routes["/internal/maestro/investigation/query"] = localRoute{execute: localCommand(func(ctx context.Context, q localQuery) (any, error) {
		return s.queryInvestigationNotifications(ctx, q.Project)
	})}
	peer.routes["/internal/maestro/investigation/request"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c flow.InvestigationRequest) (any, error) {
		return owner.RequestInvestigation(ctx, c)
	})}
	peer.routes["/internal/maestro/investigation/apply"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c flow.InvestigationCommand) (any, error) {
		return s.applyInvestigation(ctx, c)
	})}
}

func (s *LocalAPIServer) queryInvestigationNotifications(ctx context.Context, project flow.ProjectKey) ([]flow.InvestigationQuery, error) {
	items, err := s.runtime.root.flow.QueryInvestigationNotifications(ctx, project)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return items, nil
	}
	runs := make([]string, 0, len(items))
	observeRuns := make(map[string]bool)
	for _, item := range items {
		runs = append(runs, item.Source.Run)
		observeRuns[item.Source.Run] = item.Current && item.Analysis == nil || item.Decision != nil && item.Decision.Action == "observe"
	}
	studioRuns := make(map[string]studio.ExecutionRun)
	if ownerRuns, queryErr := s.runtime.agents.store.QueryExecutionRunOwners(ctx, string(project), runs); queryErr == nil {
		for _, run := range ownerRuns {
			if observeRuns[run.Execution] {
				workspace, source, sourceErr := s.runtime.agents.store.ObserveExecutionSource(ctx, run)
				run.Workspace = workspace
				if sourceErr == nil {
					run.Source = &source
				} else {
					run.Workspace.State, run.Workspace.FailureDigest = "source_evidence_unavailable", sha256.Sum256([]byte(sourceErr.Error()))
				}
			} else if source, sourceErr := s.runtime.agents.store.ExecutionSourceReference(ctx, run); sourceErr == nil {
				run.Source = &source
			}
			studioRuns[run.Execution] = run
		}
	}
	currentCrew, crewErr := s.runtime.root.crew.QueryCurrent(ctx, crew.ProjectKey(project))
	for i := range items {
		items[i] = composeInvestigationOwnerEvidence(items[i], studioRuns[items[i].Source.Run], currentCrew, crewErr)
	}
	return items, nil
}

func (s *LocalAPIServer) replanInvestigation(ctx context.Context, c flow.ReplanInvestigationCommand) (flow.InvestigationReceipt, error) {
	items, err := s.queryInvestigationNotifications(ctx, c.Project)
	if err != nil {
		return flow.InvestigationReceipt{}, err
	}
	for _, item := range items {
		if item.Source.Run != c.Source {
			continue
		}
		if item.Decision != nil && item.Decision.Action == "observe" {
			if c.ExpectedOwnerObservation == ([32]byte{}) || c.ExpectedOwnerObservation != item.OwnerObservation {
				return flow.InvestigationReceipt{}, flow.ErrInvestigation
			}
			c.OwnerChanged = item.Decision.OwnerObservation != item.OwnerObservation
		}
		return s.runtime.root.flow.ReplanInvestigation(ctx, c)
	}
	return flow.InvestigationReceipt{}, flow.ErrNotFound
}

func composeInvestigationOwnerEvidence(item flow.InvestigationQuery, run studio.ExecutionRun, current crew.ConfigRevision, crewErr error) flow.InvestigationQuery {
	evidence := append([]flow.InvestigationOwnerEvidence(nil), item.OwnerEvidence...)
	crewEvidence := flow.InvestigationOwnerEvidence{Owner: "crew", State: "owner_evidence_unavailable", Reference: "crew-project:" + string(item.Source.Project), ObservedAt: time.Now().UTC()}
	if crewErr == nil {
		crewEvidence.State = "observed"
		crewEvidence.Digest = [32]byte(current.Digest)
	}
	evidence = append(evidence, crewEvidence)
	studioEvidence := flow.InvestigationOwnerEvidence{Owner: "studio", State: "manifest_missing", Reference: "studio-node-run:" + item.Source.Run, ObservedAt: time.Now().UTC()}
	if run.ID != "" {
		studioEvidence.State = "manifest_observed"
		content := [32]byte{}
		if run.Source != nil {
			studioEvidence.State, studioEvidence.Reference, content = run.Source.State, run.Source.Reference, run.Source.Digest
		} else if run.Workspace.State != "owner_evidence_unavailable" {
			studioEvidence.State = run.Workspace.State
		}
		raw, _ := json.Marshal(struct {
			Content [32]byte
			Budget  *studio.ExecutionBudgetObservation
		}{content, run.Budget})
		studioEvidence.Digest = sha256.Sum256(raw)
	}
	evidence = append(evidence, studioEvidence, flow.InvestigationOwnerEvidence{Owner: "bridge", State: "recovery_executable", Reference: "bridge-recovery-executable", Digest: recoveryExecutableDigest(), ObservedAt: time.Now().UTC()})
	item.OwnerEvidence = evidence
	item.OwnerObservation = ownerEvidenceObservation(evidence)
	item.ApplyObservation = applyEvidenceObservation(item, evidence)
	if item.Decision != nil && item.Decision.Action == "observe" && item.Decision.OwnerObservation != item.OwnerObservation {
		item.WakeReady = true
	}
	return item
}

func ownerEvidenceObservation(evidence []flow.InvestigationOwnerEvidence) [32]byte {
	stable := append([]flow.InvestigationOwnerEvidence(nil), evidence...)
	for i := range stable {
		stable[i].ObservedAt = time.Time{}
		stable[i].Reference = ""
	}
	raw, _ := json.Marshal(stable)
	return sha256.Sum256(raw)
}

func applyEvidenceObservation(item flow.InvestigationQuery, evidence []flow.InvestigationOwnerEvidence) [32]byte {
	stable := append([]flow.InvestigationOwnerEvidence(nil), evidence...)
	for i := range stable {
		stable[i].ObservedAt = time.Time{}
	}
	raw, _ := json.Marshal(struct {
		Run, Incident string
		Result        [32]byte
		Evidence      []flow.InvestigationOwnerEvidence
	}{item.Source.Run, item.Source.Incident, item.Source.ResultDigest, stable})
	return sha256.Sum256(raw)
}

var recoveryExecutableIdentity struct {
	sync.Once
	digest [32]byte
}

func recoveryExecutableDigest() [32]byte {
	recoveryExecutableIdentity.Do(func() {
		if executable, err := os.Executable(); err == nil {
			if raw, err := os.ReadFile(executable); err == nil {
				recoveryExecutableIdentity.digest = sha256.Sum256(raw)
				return
			}
		}
		identity := "devel"
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, setting := range info.Settings {
				if setting.Key == "vcs.revision" || setting.Key == "vcs.modified" {
					identity += "\x00" + setting.Key + "=" + setting.Value
				}
			}
		}
		recoveryExecutableIdentity.digest = sha256.Sum256([]byte(identity))
	})
	return recoveryExecutableIdentity.digest
}

func (s *LocalAPIServer) applyInvestigation(ctx context.Context, c flow.InvestigationCommand) (flow.InvestigationDecision, error) {
	owner := s.runtime.root.flow
	prior, found, err := owner.InvestigationReceiptFor(ctx, c)
	if err != nil || found {
		return prior, err
	}
	if s.projectDevelopment(c.Project) == nil {
		return prior, studio.ErrUnavailable
	}
	items, err := owner.QueryInvestigations(ctx, c.Project)
	if err != nil {
		return prior, err
	}
	for _, item := range items {
		if item.Source.Run != c.Source {
			continue
		}
		currentCrew, crewErr := s.runtime.root.crew.QueryCurrent(ctx, crew.ProjectKey(item.Source.Project))
		current := composeInvestigationOwnerEvidence(item, s.investigationStudioRun(ctx, item), currentCrew, crewErr)
		if c.OwnerObservation == ([32]byte{}) || c.ApplyObservation == ([32]byte{}) || current.ApplyObservation != c.ApplyObservation {
			return owner.RejectInvestigation(ctx, c, "Owner evidence changed before recovery apply")
		}
		if c.Artifact == "" {
			return s.applyDuplicateInvestigation(ctx, c, current)
		}
		return s.applyInvestigationItem(ctx, c, current)
	}
	return prior, flow.ErrNotFound
}

func (s *LocalAPIServer) applyDuplicateInvestigation(ctx context.Context, c flow.InvestigationCommand, item flow.InvestigationQuery) (flow.InvestigationDecision, error) {
	if c.Disposition == "user_decision" {
		return s.runtime.root.flow.RecordInvestigationRecovery(ctx, c, "user_decision", "equivalent incident retains the existing user decision", flow.TaskCompletionRecoveryReceipt{})
	}
	if c.Disposition == "observe" {
		return s.runtime.root.flow.RecordInvestigationRecovery(ctx, c, "observe", "equivalent incident is waiting for owner evidence change", flow.TaskCompletionRecoveryReceipt{})
	}
	command, err := s.runtime.root.flow.PlanTaskCompletionRecovery(ctx, c.Project, item.Source.Goal, item.Source.Task)
	if err != nil || command.SourceRun != c.Source {
		command, err = s.runtime.root.flow.PlanInvestigationTaskCompletionRecovery(ctx, item.Source)
		if err == nil {
			if receipt, found, lookupErr := s.runtime.root.flow.LookupTaskCompletionRecovery(ctx, command); lookupErr != nil {
				return flow.InvestigationDecision{}, lookupErr
			} else if found {
				return s.recordDuplicateRecovery(ctx, c, receipt)
			}
		}
		return s.runtime.root.flow.RecordInvestigationRecovery(ctx, c, "observe", "equivalent incident requires current completion recovery evidence", flow.TaskCompletionRecoveryReceipt{})
	}
	if receipt, found, lookupErr := s.runtime.root.flow.LookupTaskCompletionRecovery(ctx, command); lookupErr != nil {
		return flow.InvestigationDecision{}, lookupErr
	} else if found {
		return s.recordDuplicateRecovery(ctx, c, receipt)
	}
	evidence, owner, err := s.projectDevelopment(c.Project).taskCompletionOwnerEvidence(ctx, command)
	if err != nil {
		return s.runtime.root.flow.RecordInvestigationRecovery(ctx, c, "observe", owner+"_owner_evidence_unavailable", flow.TaskCompletionRecoveryReceipt{})
	}
	command.OwnerEvidence = &evidence
	receipt, err := s.runtime.root.flow.RecoverTaskCompletion(ctx, command)
	if err != nil {
		return s.runtime.root.flow.RecordInvestigationRecovery(ctx, c, "observe", "flow_recovery_revalidation_required", flow.TaskCompletionRecoveryReceipt{})
	}
	return s.recordDuplicateRecovery(ctx, c, receipt)
}

func (s *LocalAPIServer) recordDuplicateRecovery(ctx context.Context, c flow.InvestigationCommand, receipt flow.TaskCompletionRecoveryReceipt) (flow.InvestigationDecision, error) {
	action, reason := "fresh_work", "equivalent incident selected owner-validated fresh Task execution"
	if receipt.Continued {
		action, reason = "continue_work", "equivalent incident selected owner-validated continuation"
	}
	return s.runtime.root.flow.RecordInvestigationRecovery(ctx, c, action, reason, receipt)
}

func (s *LocalAPIServer) investigationStudioRun(ctx context.Context, item flow.InvestigationQuery) studio.ExecutionRun {
	page, err := s.runtime.agents.store.QueryExecutionRuns(ctx, string(item.Source.Project), []string{item.Source.Run}, 0, studio.MaxQueryEntries)
	if err != nil || len(page.Runs) == 0 {
		return studio.ExecutionRun{}
	}
	run := page.Runs[len(page.Runs)-1]
	workspace, source, sourceErr := s.runtime.agents.store.ObserveExecutionSource(ctx, run)
	if sourceErr == nil {
		run.Workspace, run.Source = workspace, &source
	}
	return run
}

func (s *LocalAPIServer) applyInvestigationItem(ctx context.Context, c flow.InvestigationCommand, item flow.InvestigationQuery) (flow.InvestigationDecision, error) {
	var prior flow.InvestigationDecision
	owner := s.runtime.root.flow
	proposal, err := decodeInvestigationApplyProposal(item)
	if err != nil {
		return prior, flow.ErrInvestigation
	}
	if proposal.Action != "continue_work" {
		return owner.ApplyInvestigation(ctx, c)
	}
	scope, decision, handled, err := s.investigationContinuationScope(ctx, c, item)
	if handled || err != nil {
		return decision, err
	}
	if proposal.Investigation.Conflict != nil {
		return s.applyConflictInvestigation(ctx, c, item, scope, proposal.Investigation.Conflict.Action)
	}
	if item.Source.Stop == nil || item.Source.Stop.MissingPrerequisite == nil {
		if decision, handled, err := s.applyCompletionInvestigation(ctx, c, item, scope); handled || err != nil {
			return decision, err
		}
	}
	return s.applyPrerequisiteInvestigation(ctx, c, item, scope)
}

func (s *LocalAPIServer) applyCompletionInvestigation(ctx context.Context, c flow.InvestigationCommand, item flow.InvestigationQuery, scope studio.ProcessDelegationScope) (flow.InvestigationDecision, bool, error) {
	continuation := flow.PrerequisiteSource{Project: c.Project, Goal: item.Source.Goal, Task: item.Source.Task, WorkUnit: item.Source.WorkUnit, Run: c.Source}
	if err := s.validatePrerequisiteSource(ctx, continuation, scope); err == nil {
		return flow.InvestigationDecision{}, false, nil
	}
	command, err := s.runtime.root.flow.PlanTaskCompletionRecovery(ctx, c.Project, item.Source.Goal, item.Source.Task)
	if errors.Is(err, flow.ErrNotFound) || command.SourceRun != c.Source {
		command, err = s.runtime.root.flow.PlanInvestigationTaskCompletionRecovery(ctx, item.Source)
		if err == nil {
			if receipt, found, lookupErr := s.runtime.root.flow.LookupTaskCompletionRecovery(ctx, command); lookupErr != nil {
				return flow.InvestigationDecision{}, true, lookupErr
			} else if found {
				decision, recordErr := s.runtime.root.flow.RecordInvestigationRecovery(ctx, c, "fresh_work", "replayed owner-validated fresh Task execution", receipt)
				return decision, true, recordErr
			}
		}
		return flow.InvestigationDecision{}, false, nil
	}
	if err != nil {
		return flow.InvestigationDecision{}, true, err
	}
	evidence, owner, err := s.projectDevelopment(c.Project).taskCompletionOwnerEvidence(ctx, command)
	if err != nil {
		decision, recordErr := s.runtime.root.flow.RecordInvestigationRecovery(ctx, c, "observe", owner+"_owner_evidence_unavailable", flow.TaskCompletionRecoveryReceipt{})
		return decision, true, recordErr
	}
	if evidence.ContinuationReady {
		return flow.InvestigationDecision{}, false, nil
	}
	command.OwnerEvidence = &evidence
	receipt, err := s.runtime.root.flow.RecoverTaskCompletion(ctx, command)
	if err != nil {
		decision, recordErr := s.runtime.root.flow.RecordInvestigationRecovery(ctx, c, "observe", "flow_recovery_revalidation_required", flow.TaskCompletionRecoveryReceipt{})
		if recordErr != nil {
			return decision, true, errors.Join(err, recordErr)
		}
		return decision, true, nil
	}
	decision, err := s.runtime.root.flow.RecordInvestigationRecovery(ctx, c, "fresh_work", "owner evidence selected fresh Task execution", receipt)
	return decision, true, err
}

type investigationApplyProposal struct {
	Action        string
	Investigation struct {
		Prerequisite *flow.InvestigationPrerequisite
		Conflict     *flow.InvestigationConflict
	}
}

func decodeInvestigationApplyProposal(item flow.InvestigationQuery) (investigationApplyProposal, error) {
	var proposal investigationApplyProposal
	if item.Proposal == nil {
		return proposal, flow.ErrInvestigation
	}
	if err := json.Unmarshal(item.Proposal.Payload, &proposal); err != nil {
		return proposal, flow.ErrInvestigation
	}
	return proposal, nil
}

func (s *LocalAPIServer) investigationContinuationScope(ctx context.Context, c flow.InvestigationCommand, item flow.InvestigationQuery) (studio.ProcessDelegationScope, flow.InvestigationDecision, bool, error) {
	var prior flow.InvestigationDecision
	development := s.projectDevelopment(c.Project)
	scope, err := development.taskProcessScope(ctx, item.Source.Goal, item.Source.Task)
	if err != nil {
		return scope, prior, false, err
	}
	if scope.IntentDigest != item.Source.Intent {
		decision, rejectErr := s.runtime.root.flow.RejectInvestigation(ctx, c, "Current Task intent no longer matches the investigation source")
		return scope, decision, true, rejectErr
	}
	if _, err = s.runtime.agents.store.ValidateTaskDelegation(ctx, string(c.Project), development.config.API.AuthorityRevision, scope); err != nil {
		decision, rejectErr := s.rejectInvestigationAuthority(ctx, c, err)
		return scope, decision, true, rejectErr
	}
	return scope, prior, false, nil
}

func (s *LocalAPIServer) applyConflictInvestigation(ctx context.Context, c flow.InvestigationCommand, item flow.InvestigationQuery, scope studio.ProcessDelegationScope, action flow.ConflictRepairAction) (flow.InvestigationDecision, error) {
	proof, err := s.conflictInvestigationOwnerProof(ctx, item, scope, action)
	if err != nil {
		return s.rejectInvestigationAuthority(ctx, c, err)
	}
	c.Conflict = proof
	return s.runtime.root.flow.ApplyInvestigation(ctx, c)
}

func (s *LocalAPIServer) applyPrerequisiteInvestigation(ctx context.Context, c flow.InvestigationCommand, item flow.InvestigationQuery, scope studio.ProcessDelegationScope) (flow.InvestigationDecision, error) {
	owner := s.runtime.root.flow
	// Same current Crew, budget, effect and actual owned workspace checks as
	// the existing continuation path; model advice cannot replace them.
	n := flow.PrerequisiteSource{Project: c.Project, Goal: item.Source.Goal, Task: item.Source.Task, Run: c.Source}
	if item.Source.Stop != nil && item.Source.Stop.MissingPrerequisite != nil {
		current, found, err := currentInvestigationPrerequisite(ctx, owner, c.Project, c.Source)
		if err != nil {
			return flow.InvestigationDecision{}, err
		}
		if !found {
			return owner.RejectInvestigation(ctx, c, "Current prerequisite owner record is unavailable")
		}
		n = current
	}
	if err := s.validatePrerequisiteSource(ctx, n, scope); err != nil {
		return s.rejectInvestigationAuthority(ctx, c, err)
	}
	return owner.ApplyInvestigation(ctx, c)
}

func currentInvestigationPrerequisite(ctx context.Context, owner flow.Root, project flow.ProjectKey, source string) (flow.PrerequisiteSource, bool, error) {
	prerequisites, err := owner.QueryPrerequisites(ctx, project)
	if err != nil {
		return flow.PrerequisiteSource{}, false, err
	}
	for _, prerequisite := range prerequisites {
		if prerequisite.Source.Run == source {
			return prerequisite.Source, true, nil
		}
	}
	return flow.PrerequisiteSource{}, false, nil
}

func (s *LocalAPIServer) rejectInvestigationAuthority(ctx context.Context, c flow.InvestigationCommand, err error) (flow.InvestigationDecision, error) {
	for _, denied := range []error{studio.ErrConflict, studio.ErrProcessAuthority, studio.ErrDelegationUnavailable, flow.ErrPrerequisite, errRepairCrewUnavailable} {
		if errors.Is(err, denied) {
			return s.runtime.root.flow.RejectInvestigation(ctx, c, "Current continuation owner rejected the plan: "+err.Error())
		}
	}
	return flow.InvestigationDecision{}, err
}
