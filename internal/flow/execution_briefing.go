package flow

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// ExecutionEvidenceReference points to owner evidence without copying private
// checkpoint, claim or artifact bytes into the public execution projection.
type ExecutionEvidenceReference struct {
	Owner, Kind, Reference, Excerpt string
	Digest                          [32]byte
	Available                       bool
}

// ExecutionWake is an observable re-evaluation condition, not a retry command.
type ExecutionWake struct {
	Kind, Condition string
	Automatic       bool
	RetryAfter      time.Duration `json:",omitzero"`
}

// ExecutionInterruption is Flow's explanation of a nonterminal obstruction.
// Reported is untrusted worker text and remains distinct from owner facts.
type ExecutionInterruption struct {
	Stage, Cause, Title, Detail, Impact, Owner, NextAction, Surface string
	Wake                                                            ExecutionWake
	Evidence                                                        []ExecutionEvidenceReference
	InvestigationRequired                                           bool
	Reported                                                        *PublicWorkStop `json:",omitempty"`
}

type PublicWorkStop struct {
	Reason, ResumeCondition, NextAction string
	Completed, Remaining, Evidence      []string
}

type TaskExecutionBriefing struct {
	Task             TaskID
	State            TaskState
	CurrentRun       string
	CurrentRuns      []string
	Interruptions    []ExecutionInterruption
	RunInterruptions map[string][]ExecutionInterruption
}

type RunExecutionLineage struct {
	ContinuationRun string
	ReplacedRuns    []string
	BudgetReference string
}

func executionArtifactReference(kind string, artifact ClaimArtifact) ExecutionEvidenceReference {
	ref := ExecutionEvidenceReference{Owner: "flow", Kind: kind, Reference: "flow-run:" + artifact.Binding.ProducerRun + "/artifact:" + artifact.Binding.ID, Digest: artifact.Digest}
	if artifact.Binding.Type == "flow.development.task_specification" {
		var specification string
		if json.Unmarshal(artifact.Payload, &specification) == nil {
			ref.Excerpt = boundedEvidenceText(specification, 1200)
		}
	}
	if public, err := publicArtifactEvidence(artifact.Binding.Type, artifact.Payload); err == nil && public != nil {
		if raw, err := json.Marshal(public); err == nil {
			ref.Excerpt, ref.Available = boundedEvidenceText(string(raw), 1200), true
		}
	}
	if ref.Excerpt == "" {
		ref.Excerpt = "원본은 Flow가 허가한 실행 입력으로 보존됩니다. 이 공개 surface에서는 source redaction을 유지합니다."
	}
	return ref
}

func boundedEvidenceText(value string, limit int) string {
	value = strings.TrimSpace(value)
	if len(value) <= limit {
		return value
	}
	for limit > 0 && !utf8.RuneStart(value[limit]) {
		limit--
	}
	return value[:limit] + "…"
}

func executionTaskBriefings(runtime RuntimeQuery, runs []RunHistory, admission map[TaskID][]DecisionReason, scope ExecutionScopeReceipt, control ExecutionControlReceipt) map[TaskID]TaskExecutionBriefing {
	out := make(map[TaskID]TaskExecutionBriefing)
	for _, task := range runtime.Snapshot.Bundle.Tasks {
		out[task.ID] = taskExecutionBriefing(runtime, task, runs, admission[task.ID], scope, control)
	}
	return out
}

func taskExecutionBriefing(runtime RuntimeQuery, task Task, runs []RunHistory, admission []DecisionReason, scope ExecutionScopeReceipt, control ExecutionControlReceipt) TaskExecutionBriefing {
	brief := TaskExecutionBriefing{Task: task.ID, State: runtime.Tasks[task.ID], RunInterruptions: make(map[string][]ExecutionInterruption)}
	brief.CurrentRun, brief.CurrentRuns = currentTaskRuns(runtime, task, runs)
	projectNodeInterruptions(&brief, runtime, task)
	projectRunInterruptions(&brief, task.ID, runs)
	for _, reason := range admission {
		brief.Interruptions = appendInterruption(brief.Interruptions, flowInterruption("admission", reason.Code, runtime.RetryAfter))
	}
	projectAdmissionInterruption(&brief, runtime.Snapshot.Bundle.ID, scope, control)
	return brief
}

func currentTaskRuns(runtime RuntimeQuery, task Task, runs []RunHistory) (string, []string) {
	switch runtime.Tasks[task.ID] {
	case TaskSucceeded:
		return completionTaskRuns(runtime, task)
	case TaskFailed:
		if primary, runs := failedTaskRuns(runtime, task); len(runs) != 0 {
			return primary, runs
		}
		return completionTaskRuns(runtime, task)
	case TaskSkipped:
		return "", nil
	}
	var primary string
	var current []string
	for _, node := range task.Graph.Nodes {
		evidence, state := runtime.Nodes[node.ID], runtime.Snapshot.Nodes[node.ID].State
		if evidence.LatestRun == "" {
			continue
		}
		if state == NodeRunning || state == NodeParked || state == NodeFailed {
			primary = evidence.LatestRun
			current = append(current, evidence.LatestRun)
		}
	}
	if len(current) != 0 {
		return primary, current
	}
	if pending := pendingTaskRuns(runtime, task, runs); len(pending) != 0 {
		return pending[len(pending)-1], pending
	}
	return "", nil
}

func pendingTaskRuns(runtime RuntimeQuery, task Task, runs []RunHistory) []string {
	suspended := make(map[string]bool)
	for _, run := range runs {
		if run.State == "suspended" && run.Result != nil {
			suspended[run.Run] = true
		}
	}
	var current []string
	for _, node := range task.Graph.Nodes {
		evidence := runtime.Nodes[node.ID]
		if evidence.LatestRun == "" || runtime.Snapshot.Nodes[node.ID].State != NodePending {
			continue
		}
		if len(currentExecutionReasons(runtime, node.ID)) > 0 || suspended[evidence.LatestRun] {
			current = append(current, evidence.LatestRun)
		}
	}
	return current
}

func failedTaskRuns(runtime RuntimeQuery, task Task) (string, []string) {
	var runs []string
	for _, node := range task.Graph.Nodes {
		if runtime.Snapshot.Nodes[node.ID].State == NodeFailed && runtime.Nodes[node.ID].LatestRun != "" {
			runs = append(runs, runtime.Nodes[node.ID].LatestRun)
		}
	}
	if len(runs) == 0 {
		return "", nil
	}
	return runs[len(runs)-1], runs
}

func completionTaskRuns(runtime RuntimeQuery, task Task) (string, []string) {
	var runs []string
	for _, id := range task.Graph.CompletionNodes {
		if run := runtime.Nodes[id].LatestRun; run != "" {
			runs = append(runs, run)
		}
	}
	if len(runs) == 0 {
		return "", nil
	}
	return runs[len(runs)-1], runs
}

func projectNodeInterruptions(brief *TaskExecutionBriefing, runtime RuntimeQuery, task Task) {
	for _, node := range task.Graph.Nodes {
		run := runtime.Nodes[node.ID].LatestRun
		reasons := currentExecutionReasons(runtime, node.ID)
		if run == "" && len(brief.CurrentRuns) == 0 {
			for _, reason := range reasons {
				brief.Interruptions = appendInterruption(brief.Interruptions, flowInterruption(string(node.Key), reason, runtime.Nodes[node.ID].RetryAfter))
			}
			continue
		}
		if !slices.Contains(brief.CurrentRuns, run) {
			continue
		}
		for _, reason := range reasons {
			brief.RunInterruptions[run] = appendInterruption(brief.RunInterruptions[run], flowInterruption(string(node.Key), reason, runtime.Nodes[node.ID].RetryAfter))
		}
	}
}

func projectRunInterruptions(brief *TaskExecutionBriefing, task TaskID, runs []RunHistory) {
	for _, run := range runs {
		if run.Task != task || !slices.Contains(brief.CurrentRuns, run.Run) {
			continue
		}
		if run.Result != nil {
			if interruption, ok := executionOwnerStop(run.Stage, run.Result.Reason); ok {
				brief.RunInterruptions[run.Run] = removeInterruption(brief.RunInterruptions[run.Run], "parked")
				brief.RunInterruptions[run.Run] = appendInterruption(brief.RunInterruptions[run.Run], interruption)
			}
		}
		if run.Stop != nil {
			brief.RunInterruptions[run.Run] = removeInterruption(brief.RunInterruptions[run.Run], "parked")
			brief.RunInterruptions[run.Run] = appendInterruption(brief.RunInterruptions[run.Run], reportedStopInterruption(run))
		} else if run.Result != nil && run.Result.EffectState == "unknown" {
			brief.RunInterruptions[run.Run] = appendInterruption(brief.RunInterruptions[run.Run], flowInterruption(run.Stage, "effect_unknown", 0))
		}
	}
}

func projectAdmissionInterruption(brief *TaskExecutionBriefing, goal GoalID, scope ExecutionScopeReceipt, control ExecutionControlReceipt) {
	if taskTerminal(brief.State) {
		return
	}
	cause := ""
	if scope.Revision == 0 {
		cause = "execution_scope_required"
	} else if !slices.Contains(scope.Members, ScopeTaskRef{Goal: goal, Task: brief.Task}) {
		cause = "execution_scope_excluded"
	} else if control.Paused {
		cause = "execution_paused"
	}
	if cause != "" {
		brief.Interruptions = appendInterruption(brief.Interruptions, flowInterruption("admission", cause, 0))
	}
}

func removeInterruption(values []ExecutionInterruption, cause string) []ExecutionInterruption {
	out := values[:0]
	for _, value := range values {
		if value.Cause != cause {
			out = append(out, value)
		}
	}
	return out
}

func currentExecutionReasons(runtime RuntimeQuery, node NodeID) []string {
	transition := map[string]bool{"claimed": true, "result_accepted": true, "resumed": true, "parked": true, "ref_confirmed": true, "integration_ready": true, "development_expansion": true, "operator_review_triage": true, "template_replaced": true, "conflict_repaired": true, "integration_reentry": true}
	var out []string
	for _, source := range [][]DecisionReason{runtime.Frontier.Nodes[node].Reasons, runtime.Nodes[node].Reasons} {
		for _, reason := range source {
			if reason.Code != "" && !transition[reason.Code] {
				out = append(out, reason.Code)
			}
		}
	}
	return out
}

func appendInterruption(values []ExecutionInterruption, value ExecutionInterruption) []ExecutionInterruption {
	for _, existing := range values {
		if existing.Stage == value.Stage && existing.Cause == value.Cause {
			return values
		}
	}
	return append(values, value)
}

func reportedStopInterruption(run RunHistory) ExecutionInterruption {
	return ExecutionInterruption{
		Stage: run.Stage, Cause: run.Result.Reason, Title: "중단 근거 확인 필요",
		Detail: "작업자가 중단을 보고했지만 현재 복구 담당과 실행 허가는 아직 owner 근거로 연결되지 않았습니다.",
		Impact: "task_progress", Owner: "unassigned", NextAction: "inspect_owner_evidence", Surface: "run",
		Wake:                  ExecutionWake{Kind: "owner_evidence_changed", Condition: "an owner validates changed recovery evidence"},
		Evidence:              []ExecutionEvidenceReference{{Owner: "flow", Kind: "settled_stop", Reference: "flow-run:" + run.Run + "/result", Digest: run.StopDigest, Available: true}},
		InvestigationRequired: true, Reported: run.Stop,
	}
}

func publicWorkStop(stop *WorkStop) *PublicWorkStop {
	if stop == nil {
		return nil
	}
	return &PublicWorkStop{
		Reason: boundedEvidenceText(stop.Reason, 400), ResumeCondition: boundedEvidenceText(stop.ResumeCondition, 400), NextAction: boundedEvidenceText(stop.NextAction, 400),
		Completed: boundedEvidenceList(stop.Completed), Remaining: boundedEvidenceList(stop.Remaining), Evidence: boundedEvidenceList(stop.Evidence),
	}
}

func boundedEvidenceList(values []string) []string {
	const maxEntries = 8
	limit := min(len(values), maxEntries)
	out := make([]string, 0, limit+1)
	for _, value := range values[:limit] {
		out = append(out, boundedEvidenceText(value, 400))
	}
	if len(values) > maxEntries {
		out = append(out, "…")
	}
	return out
}

func flowInterruption(stage, cause string, retryAfter time.Duration) ExecutionInterruption {
	if value, ok := executionOwnerStop(stage, cause); ok {
		return value
	}
	v := ExecutionInterruption{Stage: stage, Cause: cause, Impact: "task_progress", Owner: "flow", NextAction: "inspect_owner_evidence", Surface: "run", Wake: ExecutionWake{Kind: "owner_evidence_changed", Condition: "owner evidence or current conditions change"}, InvestigationRequired: true}
	switch cause {
	case "waiting_dependency":
		v.Title, v.Detail, v.NextAction, v.Wake, v.InvestigationRequired = "선행 작업 대기", "선행 작업의 accepted result가 필요합니다.", "wait_for_dependency", ExecutionWake{Kind: "input_changed", Condition: "required input is accepted", Automatic: true}, false
	case "resource_wait", "integration_wait":
		v.Title, v.Detail, v.NextAction, v.Wake, v.InvestigationRequired = "자원 대기", "Flow가 현재 충돌 또는 실행 용량 해제를 기다립니다.", "reevaluate_current_resources", ExecutionWake{Kind: "resource_changed", Condition: "capacity or protected resource changes", Automatic: true}, false
	case "retry_wait":
		v.Title, v.Detail, v.NextAction, v.Wake, v.InvestigationRequired = "재시도 대기", "Flow가 보존된 retry eligibility를 재평가합니다.", "reevaluate_retry_eligibility", ExecutionWake{Kind: "scheduled_retry", Condition: "retry eligibility becomes current", Automatic: true, RetryAfter: retryAfter}, false
	case "execution_scope_required", "execution_scope_excluded":
		v.Title, v.Detail, v.Owner, v.NextAction, v.Surface, v.Wake, v.InvestigationRequired = "실행 범위 승인 필요", "현재 Graph 범위가 새 실행을 허용하지 않습니다.", "operator", "review_execution_scope", "scope", ExecutionWake{Kind: "scope_changed", Condition: "current scope is approved"}, false
	case "execution_paused":
		v.Title, v.Detail, v.Owner, v.NextAction, v.Surface, v.Wake, v.InvestigationRequired = "사용자 일시정지", "새 실행 admission이 일시정지되었습니다.", "operator", "review_execution_control", "scope", ExecutionWake{Kind: "control_changed", Condition: "execution control is resumed"}, false
	case "execution_policy_required", "execution_budget_exhausted":
		v.Title, v.Detail, v.Owner, v.NextAction, v.Surface, v.Wake, v.InvestigationRequired = "실행 정책 확인 필요", "현재 실행 정책 또는 예산이 새 admission을 허용하지 않습니다.", "operator", "review_execution_policy", "execution", ExecutionWake{Kind: "policy_changed", Condition: "current policy or approved reserve changes"}, false
	case "effect_unknown", "slot_quarantined", "replay_unsafe":
		v.Title, v.Detail, v.Owner, v.NextAction, v.Wake = "실행 효과 확인 필요", "미확정 효과와 충돌하는 새 동작만 보호됩니다.", "studio_effect_owner", "confirm_exact_effect_receipt", ExecutionWake{Kind: "receipt_changed", Condition: "exact effect receipt or owner confirmation arrives"}
	default:
		v.Title, v.Detail = "조사 필요", "분류되지 않은 원인을 보존했습니다. 같은 evidence를 재소비해 실행하지 않습니다."
	}
	return v
}

// Display only the recorded owner disposition. A task execution request can
// re-evaluate it, but cannot clear an unknown effect or issue a Gate pass.
func executionOwnerStop(stage, cause string) (ExecutionInterruption, bool) {
	v := ExecutionInterruption{Stage: stage, Cause: cause, Impact: "task_progress", Owner: "operator", Surface: "run"}
	switch cause {
	case "runtime_source_missing":
		v.Title = "실행 준비 근거 누락"
		v.Detail = "Studio가 현재 Run을 재개하는 데 필요한 source 또는 workspace owner 근거를 찾지 못했습니다. 모델 호출은 시작되지 않았습니다."
		v.Owner = "maestro-conductor"
		v.NextAction = "investigate_runtime_cause"
		v.Wake = ExecutionWake{Kind: "investigation_decision", Condition: "the owner restores the missing source or records a validated replacement"}
	case "execution_investigation_required", "runtime_state_conflict", "runtime_capability_unavailable":
		v.Title = "실행 원인 조사 필요"
		v.Detail = "Studio가 원 단계와 오류 범주를 보존했습니다. 미정산 효과가 있으면 원 receipt를 확인하고, 없으면 현재 설정과 입력을 조사해야 합니다."
		v.Owner = "maestro-conductor"
		v.NextAction = "investigate_runtime_cause"
		v.Wake = ExecutionWake{Kind: "investigation_decision", Condition: "the owner records a validated correction or effect confirmation"}
	case "crew_configuration_required":
		v.Title = "역할 설정 확인 필요"
		v.Detail = "모델 작업은 시작되지 않았습니다. 필요한 역할 경로를 저장한 뒤 이 작업의 실행을 요청하세요."
		v.NextAction = "configure_role_then_request_task_execution"
		v.Surface = "roles"
		v.Wake = ExecutionWake{Kind: "crew_configuration_changed", Condition: "Crew configuration changes and this Task is requested under current scope"}
	case "executor_preflight_failed":
		if stage != string(DevelopmentGate) {
			v.Title = "실행 전 오류 조사 필요"
			v.Detail = "외부 효과가 시작되지 않은 오류를 보존했습니다. 원 입력과 현재 설정을 조사해 다음 작업을 결정해야 합니다."
			v.Owner = "maestro-conductor"
			v.NextAction = "investigate_preflight_cause"
			v.Wake = ExecutionWake{Kind: "investigation_decision", Condition: "the owner records a validated correction or continuation"}
			return v, true
		}
		fallthrough
	case "gate_not_started":
		v.Title = "검사 미착수 · 작업 실행 요청 필요"
		v.Detail = "검사는 시작되지 않았으며 원 중단 근거는 보존됩니다. 현재 실행 조건을 확인하고 이 작업의 실행을 명시적으로 요청하세요."
		v.NextAction = "request_task_execution"
		v.Wake = ExecutionWake{Kind: "operator_action", Condition: "request this stopped Task under current execution scope and control"}
	case "cancelled", "gate_approval":
		v.Title = "중단한 작업의 실행 요청 필요"
		v.Detail = "중단한 시도는 보존됩니다. 현재 승인 범위에서 작업 실행을 명시적으로 요청해야 하며, 미확인 child와 효과의 종료 근거가 필요합니다."
		v.NextAction = "request_task_execution"
		v.Wake = ExecutionWake{Kind: "operator_action", Condition: "request this stopped Task under current execution scope and control"}
	case "structural_gate_operational_failure":
		v.Title = "검사 실행 중단"
		v.Detail = "종료·정산 근거를 확인하고 원인을 수정한 뒤 작업 실행을 요청하세요. 요청이나 process 종료만으로 검사 통과 또는 미정산 보호 해제가 되지 않습니다."
		v.NextAction = "request_task_execution"
		v.Wake = ExecutionWake{Kind: "operator_action", Condition: "correct current execution conditions and explicitly request the stopped Task"}
	case "gate_repair_required":
		v.Title = "검사 지적 확인 필요"
		v.Detail = "검사 결과에 지적이 있습니다. 검증된 수정 배정이 필요하며 작업 실행 요청만으로 지적을 해소하거나 새 Gate pass를 만들지 않습니다."
		v.NextAction = "review_gate_findings"
		v.Wake = ExecutionWake{Kind: "owner_evidence_changed", Condition: "the owner accepts a repair assignment for the recorded Gate findings"}
	default:
		return ExecutionInterruption{}, false
	}
	return v, true
}
