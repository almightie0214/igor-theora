package bridge

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type BriefingWork struct {
	Goal, Task, Specification, Stage string
	Completion                       []string
	Inputs                           []flow.ExecutionEvidenceReference
}

type BriefingProgress struct {
	ModelClaims      []string
	Verified         []flow.ExecutionEvidenceReference
	Remaining        []string
	Checkpoint       *flow.ExecutionEvidenceReference   `json:",omitempty"`
	StudioCheckpoint *studio.ExecutionEvidenceReference `json:",omitempty"`
	Source           *studio.ExecutionEvidenceReference `json:",omitempty"`
}

type BriefingHistory struct {
	ContinuationRun string
	ReplacedRuns    []string
	BudgetReference string
	ReplacedTotal   int
	Truncated       bool
	Evidence        flow.ExecutionEvidenceReference
}

type BriefingEvidenceSummary struct {
	Inputs, Verified, Effects, Interruptions                                     int
	InputsTruncated, VerifiedTruncated, EffectsTruncated, InterruptionsTruncated bool
	Evidence                                                                     flow.ExecutionEvidenceReference
}

type BriefingInterruption struct {
	Stage, Cause, Title, Detail, Impact, Owner, NextAction, Surface string
	Run                                                             string
	AgentRun                                                        studio.AgentRunID
	Wake                                                            flow.ExecutionWake
	Evidence                                                        []flow.ExecutionEvidenceReference
	InvestigationRequired                                           bool
	Reported                                                        *flow.PublicWorkStop `json:",omitempty"`
}

type BriefingAccountBlocker struct {
	Name, Reference, Reason, NextAction, Stage string
	Wake                                       flow.ExecutionWake
}

type BriefingRecovery struct {
	Status    string
	Linked    bool
	Runs      []MaestroObservation
	Total     int
	Truncated bool
}

type BriefingSource struct {
	Owner, Status, Error string
	ObservedAt           time.Time
	Revision             [32]byte
	Stale, Retryable     bool
}

type BriefingRevalidation struct {
	ExecutionAuthority                             bool
	FlowRevision, CrewRevision, StudioRevision     [32]byte
	OriginalCrewDigest, CurrentCrewDigest          [32]byte
	WorkspaceDigest                                [32]byte
	GraphRevision                                  uint64
	ScopeRevision, PolicyRevision, ControlRevision uint64
	Checks                                         []string
}

type ExecutionBriefing struct {
	Task             flow.TaskID
	Run              string
	AgentRun         studio.AgentRunID
	Round            uint32
	AttemptReference string
	AttemptState     string
	NodeRetry        int
	State            flow.TaskState
	Work             BriefingWork
	Progress         BriefingProgress
	History          BriefingHistory
	EvidenceSummary  BriefingEvidenceSummary
	Workspace        *studio.ExecutionWorkspaceObservation `json:",omitempty"`
	Effects          []flow.OperationProtection
	Budget           *studio.ExecutionBudgetObservation `json:",omitempty"`
	AccountBlockers  []BriefingAccountBlocker
	AccountDetails   string
	Interruptions    []BriefingInterruption
	Recovery         BriefingRecovery
	Control          *flow.ExecutionTargetQuery `json:",omitempty"`
	Sources          []BriefingSource
	Revalidation     BriefingRevalidation
	Source           *ExecutionBriefing `json:",omitempty"`
}

func composeExecutionBriefings(projection ExecutionProjection) []ExecutionBriefing {
	if projection.Flow.Status != "ok" || projection.Flow.Data == nil {
		return nil
	}
	f := projection.Flow.Data
	var result []ExecutionBriefing
	for _, task := range f.Runtime.Snapshot.Bundle.Tasks {
		owner := f.Tasks[task.ID]
		runs := owner.CurrentRuns
		if len(runs) == 0 {
			runs = []string{""}
		}
		for _, run := range runs {
			result = append(result, composeTaskRunBriefing(projection, f, task, owner, run))
		}
	}
	return result
}

func composeTaskRunBriefing(projection ExecutionProjection, f *flow.ExecutionQuery, task flow.Task, owner flow.TaskExecutionBriefing, run string) ExecutionBriefing {
	brief := baseExecutionBriefing(projection, f, task, owner, run)
	if history := briefingRunHistory(f.Runs, task.ID, run); history != nil {
		addFlowRunBriefing(&brief, task, *history)
	}
	brief.Interruptions = append(brief.Interruptions, flowBriefingInterruptions(owner.Interruptions, "")...)
	brief.Interruptions = append(brief.Interruptions, flowBriefingInterruptions(owner.RunInterruptions[run], run)...)
	addStudioRunBriefing(&brief, projection.Studio, string(f.Runtime.Snapshot.Bundle.ID))
	addRecoveryBriefing(&brief, projection.Maestro, f.Runtime.Snapshot.Bundle.ID)
	brief.EvidenceSummary.Interruptions = len(brief.Interruptions)
	brief.Interruptions = boundedSlice(brief.Interruptions, 16)
	brief.EvidenceSummary.InterruptionsTruncated = brief.EvidenceSummary.Interruptions != len(brief.Interruptions)
	return brief
}

func baseExecutionBriefing(projection ExecutionProjection, f *flow.ExecutionQuery, task flow.Task, owner flow.TaskExecutionBriefing, run string) ExecutionBriefing {
	accountDetails := projection.Studio.Status
	if projection.Studio.Stale {
		accountDetails = "stale"
	}
	brief := ExecutionBriefing{Task: task.ID, Run: run, State: owner.State, Recovery: BriefingRecovery{Status: projection.Maestro.Status}, AccountDetails: accountDetails}
	brief.Work.Goal, brief.Work.Task = boundedText(f.Runtime.Snapshot.Bundle.Objective, 400), boundedText(task.Objective, 400)
	brief.Work.Specification = boundedText(task.Description, 1200)
	brief.Revalidation = BriefingRevalidation{
		FlowRevision: projection.Flow.Revision, CrewRevision: projection.Crew.Revision, StudioRevision: projection.Studio.Revision,
		GraphRevision: f.Runtime.Snapshot.Bundle.Graph.Revision, ScopeRevision: f.Scope.Revision, PolicyRevision: f.Policy.Revision, ControlRevision: f.Control.Revision,
		Checks: []string{"current_graph", "current_crew_authority", "current_workspace_ownership", "current_effect_and_budget_admission"},
	}
	if projection.Crew.Data != nil {
		brief.Revalidation.CurrentCrewDigest = [32]byte(projection.Crew.Data.Digest)
	}
	brief.Sources = []BriefingSource{
		briefingSource("flow", projection.Flow), briefingSource("crew", projection.Crew),
		briefingSource("studio", projection.Studio), briefingSource("maestro", projection.Maestro),
	}
	return brief
}

func briefingSource[T any](owner string, part ProjectionPart[T]) BriefingSource {
	return BriefingSource{Owner: owner, Status: part.Status, Error: part.Error, ObservedAt: part.ObservedAt, Revision: part.Revision, Stale: part.Stale, Retryable: part.Retryable}
}

func briefingRunHistory(runs []flow.RunHistory, task flow.TaskID, run string) *flow.RunHistory {
	for i := range runs {
		if runs[i].Run == run && runs[i].Task == task {
			return &runs[i]
		}
	}
	return nil
}

func addFlowRunBriefing(brief *ExecutionBriefing, task flow.Task, history flow.RunHistory) {
	brief.Round, brief.AttemptReference, brief.AttemptState, brief.NodeRetry = history.Round, history.AttemptReference, history.AttemptState, history.Ordinal
	brief.Work.Stage = history.Stage
	for _, node := range task.Graph.Nodes {
		if node.ID == history.Node {
			brief.Work.Completion = boundedSlice(node.Outcomes, 16)
		}
	}
	if len(brief.Work.Completion) == 0 {
		for _, id := range task.Graph.CompletionNodes[:min(len(task.Graph.CompletionNodes), 16)] {
			brief.Work.Completion = append(brief.Work.Completion, string(id))
		}
	}
	brief.Work.Inputs = boundedEvidenceReferences(history.Inputs, 16)
	brief.Progress = BriefingProgress{Verified: boundedEvidenceReferences(history.Artifacts, 16), Checkpoint: history.Checkpoint}
	replaced := boundedSlice(history.Lineage.ReplacedRuns, 16)
	brief.History = BriefingHistory{ContinuationRun: history.Lineage.ContinuationRun, ReplacedRuns: replaced, BudgetReference: history.Lineage.BudgetReference, ReplacedTotal: len(history.Lineage.ReplacedRuns), Truncated: len(replaced) != len(history.Lineage.ReplacedRuns), Evidence: flow.ExecutionEvidenceReference{Owner: "flow", Kind: "run_lineage", Reference: "flow-run:" + history.Run + "/lineage", Digest: history.LineageDigest}}
	brief.EvidenceSummary = BriefingEvidenceSummary{Inputs: len(history.Inputs), Verified: len(history.Artifacts), Effects: len(history.Operations), InputsTruncated: len(brief.Work.Inputs) != len(history.Inputs), VerifiedTruncated: len(brief.Progress.Verified) != len(history.Artifacts), EffectsTruncated: min(len(history.Operations), 16) != len(history.Operations), Evidence: flow.ExecutionEvidenceReference{Owner: "flow", Kind: "briefing_evidence", Reference: "flow-run:" + history.Run + "/briefing-evidence", Digest: history.BriefingDigest}}
	if history.Stop != nil {
		brief.Progress.ModelClaims = slices.Clone(history.Stop.Completed)
		brief.Progress.Remaining = slices.Clone(history.Stop.Remaining)
	}
	if len(brief.Progress.Remaining) == 0 && history.RemainingWork != "" {
		brief.Progress.Remaining = []string{boundedText(history.RemainingWork, 400)}
	}
	brief.Effects = boundedSlice(history.Operations, 16)
}

func addStudioRunBriefing(brief *ExecutionBriefing, part ProjectionPart[studio.ExecutionQuery], goal string) {
	if part.Status != "ok" || part.Data == nil || brief.Run == "" {
		return
	}
	for i := range part.Data.Runs {
		run := &part.Data.Runs[i]
		if run.NodeRun != brief.Run || run.Goal != goal || run.Task != string(brief.Task) {
			continue
		}
		brief.AgentRun, brief.Workspace, brief.Budget = run.ID, &run.Workspace, run.Budget
		brief.AccountBlockers = accountSelectionBlockers(run.SelectionFailures)
		if len(brief.AccountBlockers) != 0 && slices.ContainsFunc(brief.Interruptions, func(item BriefingInterruption) bool { return item.Cause == "cancelled" }) {
			brief.Interruptions = append([]BriefingInterruption{{
				Stage: "account_selection", Cause: "account_unavailable", Title: "계정 사용 불가로 작업 취소", Detail: "보존된 작업이 있습니다. 계정 상태를 확인한 뒤 Task 실행을 명시적으로 요청하세요.",
				Impact: "task_progress", Owner: "operator", NextAction: "review_accounts_then_request_task_execution", Surface: "accounts",
				Wake: flow.ExecutionWake{Kind: "operator_action", Condition: "review account state, then request this stopped Task"},
			}}, brief.Interruptions...)
		}
		brief.Revalidation.OriginalCrewDigest, brief.Revalidation.WorkspaceDigest = run.CrewDigest, run.Workspace.ContentDigest
		if run.Loop != nil {
			brief.Progress.StudioCheckpoint = run.Loop.Checkpoint
		}
		brief.Progress.Source = run.Source
		if run.Loop != nil && run.Loop.Wait != nil {
			brief.Interruptions = append([]BriefingInterruption{studioBriefingInterruption(*run.Loop.Wait, brief.Run, run.ID)}, brief.Interruptions...)
		}
		return
	}
}

func accountSelectionBlockers(observations []studio.RunSelectionObservation) []BriefingAccountBlocker {
	seen := make(map[string]bool)
	var out []BriefingAccountBlocker
	for _, observation := range observations {
		key := observation.AccountRef + "\x00" + observation.Reason
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, BriefingAccountBlocker{
			Name: observation.AccountName, Reference: observation.AccountRef, Reason: observation.Reason,
			NextAction: accountBlockerAction(observation.Reason), Stage: "account_selection",
			Wake: flow.ExecutionWake{Kind: "operator_action", Condition: "account state is reviewed"},
		})
	}
	return out
}

func accountBlockerAction(reason string) string {
	switch reason {
	case "account_authentication_required", "account_credentials_unavailable", "credential_refresh_unknown":
		return "review_account_authentication"
	case "catalog_refresh_required", "model_capability_options_unavailable":
		return "refresh_account_catalog"
	case "quota_unavailable", "rate_limited":
		return "review_account_quota"
	case "quota_observation_required", "quota_reset_required":
		return "refresh_account_quota"
	case "settlement_confirmation_required":
		return "confirm_account_settlement"
	default:
		return "review_account_state"
	}
}

func addRecoveryBriefing(brief *ExecutionBriefing, part ProjectionPart[[]MaestroObservation], goal flow.GoalID) {
	if part.Status != "ok" || part.Data == nil {
		return
	}
	for _, item := range *part.Data {
		if item.Goal == goal && item.Task == brief.Task && (item.Source == "" || item.Source == brief.Run) {
			brief.Recovery.Linked = true
			brief.Recovery.Runs = append(brief.Recovery.Runs, publicMaestroObservation(item))
		}
	}
	brief.Recovery.Total = len(brief.Recovery.Runs)
	brief.Recovery.Runs = boundedSlice(brief.Recovery.Runs, 16)
	brief.Recovery.Truncated = brief.Recovery.Total != len(brief.Recovery.Runs)
}

func flowBriefingInterruptions(values []flow.ExecutionInterruption, run string) []BriefingInterruption {
	out := make([]BriefingInterruption, 0, len(values))
	for _, value := range values {
		out = append(out, BriefingInterruption{Stage: value.Stage, Cause: value.Cause, Title: value.Title, Detail: value.Detail, Impact: value.Impact, Owner: value.Owner, NextAction: value.NextAction, Surface: value.Surface, Run: run, Wake: value.Wake, Evidence: value.Evidence, InvestigationRequired: value.InvestigationRequired, Reported: value.Reported})
	}
	return out
}

func studioBriefingInterruption(value studio.ExecutionWaitObservation, run string, agent studio.AgentRunID) BriefingInterruption {
	evidence := make([]flow.ExecutionEvidenceReference, len(value.Evidence))
	for i, item := range value.Evidence {
		evidence[i] = flow.ExecutionEvidenceReference{Owner: item.Owner, Kind: item.Kind, Reference: item.Reference, Digest: item.Digest, Available: item.Available}
	}
	wake := flow.ExecutionWake{Kind: value.Wake.Kind, Condition: value.Wake.Condition, Automatic: value.Wake.Automatic}
	return BriefingInterruption{Stage: value.Stage, Cause: value.Cause, Title: value.Title, Detail: value.Detail, Impact: value.Impact, Owner: value.Owner, NextAction: value.NextAction, Surface: value.Surface, Run: run, AgentRun: agent, Wake: wake, Evidence: evidence, InvestigationRequired: value.InvestigationRequired}
}

func boundedText(value string, limit int) string {
	value = strings.TrimSpace(value)
	if len(value) <= limit {
		return value
	}
	for limit > 0 && !utf8.RuneStart(value[limit]) {
		limit--
	}
	return value[:limit] + "…"
}

func boundedSlice[T any](values []T, limit int) []T {
	return slices.Clone(values[:min(len(values), limit)])
}

func boundedEvidenceReferences(values []flow.ExecutionEvidenceReference, limit int) []flow.ExecutionEvidenceReference {
	out := boundedSlice(values, limit)
	for i := range out {
		out[i].Excerpt = boundedText(out[i].Excerpt, 400)
	}
	return out
}

func publicMaestroObservation(value MaestroObservation) MaestroObservation {
	value.Kind, value.WakeCondition = boundedText(value.Kind, 80), boundedText(value.WakeCondition, 400)
	value.Identity, value.Source, value.State = boundedText(value.Identity, 200), boundedText(value.Source, 200), boundedText(value.State, 200)
	value.DecisionAction, value.DecisionState, value.DecisionReason = boundedText(value.DecisionAction, 400), boundedText(value.DecisionState, 400), boundedText(value.DecisionReason, 400)
	return value
}
