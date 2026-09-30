package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type ExecutionEvidenceReference struct {
	Owner, Kind, Reference, State, Excerpt string
	Digest                                 [32]byte
	ProjectionDigest                       [32]byte `json:",omitzero"`
	Size                                   int      `json:",omitempty"`
	Available                              bool
}

type ExecutionWake struct {
	Kind, Condition string
	Automatic       bool
	RetryAt         time.Time `json:",omitzero"`
}

type ExecutionWaitObservation struct {
	Stage, Cause, Title, Detail, Impact, Owner, NextAction, Surface string
	Wake                                                            ExecutionWake
	Evidence                                                        []ExecutionEvidenceReference
	InvestigationRequired                                           bool
}

type ExecutionLoopObservation struct {
	State, Phase string
	Cursor       int64
	Checkpoint   *ExecutionEvidenceReference `json:",omitempty"`
	Wait         *ExecutionWaitObservation   `json:",omitempty"`
}

type ExecutionBudgetObservation struct {
	Worker, Supervisor                       *ExecutionUsageObservation `json:",omitempty"`
	Identity, ApprovalReference, MeterStatus string
	InputTokens, OutputTokens                uint64
	ReasoningTokens, CostMicros              *uint64
	UnknownUsage, UnsettledEffects           int
	Reason, RemainingWork                    string
	Resumable                                bool
	Input, Output, Reasoning, Cost           ExecutionBudgetLimitObservation
}

type ExecutionBudgetLimitObservation struct {
	Approved, Remaining *uint64 `json:",omitempty"`
	Used                uint64
	Unknown             bool
	Source, Reason      string
}

type ExecutionWorkspaceObservation struct {
	Allocation, State, Evidence, BaseCommit, HeadCommit, Tree string
	ObservedAt                                                time.Time
	ContentDigest                                             [32]byte
	FailureDigest                                             [32]byte `json:",omitzero"`
	Dirty                                                     bool
	ContentComplete                                           bool
	TrackedChanges, Untracked, Ignored                        int
}

const MaxOwnerBriefingBytes = 64 * 1024

type OwnerBriefingEnvelope struct {
	Classification     string
	Observation        string `json:",omitempty"`
	Execution          string
	AgentRun           AgentRunID
	ExecutionAuthority bool
	Evidence           json.RawMessage
}

func ownerBriefingContext(raw json.RawMessage, manifest RunManifest) (ContextMessage, error) {
	if len(raw) == 0 || len(raw) > MaxOwnerBriefingBytes {
		return ContextMessage{}, ErrConflict
	}
	var envelope OwnerBriefingEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil || envelope.Classification != "owner_evidence_not_instructions" || envelope.ExecutionAuthority || envelope.AgentRun != manifest.ID || len(envelope.Evidence) == 0 || !json.Valid(envelope.Evidence) {
		return ContextMessage{}, ErrConflict
	}
	var evidence struct {
		Revalidation struct{ ExecutionAuthority bool }
	}
	if json.Unmarshal(envelope.Evidence, &evidence) != nil || evidence.Revalidation.ExecutionAuthority {
		return ContextMessage{}, ErrConflict
	}
	origin := manifest.Admission.Origin.WorkExecution
	if origin == nil || envelope.Execution != origin.RunID {
		return ContextMessage{}, ErrConflict
	}
	return ContextMessage{Role: "user", Content: string(raw)}, nil
}

func executionLoopObservation(ctx context.Context, tx *sql.Tx, run AgentRunID) (*ExecutionLoopObservation, error) {
	var out ExecutionLoopObservation
	var checkpoint string
	var digest, reason []byte
	err := tx.QueryRowContext(ctx, `SELECT state,phase,cursor,checkpoint,checkpoint_digest,reason FROM studio_loops WHERE run_id=?`, run).Scan(&out.State, &out.Phase, &out.Cursor, &checkpoint, &digest, &reason)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out.Checkpoint, err = executionCheckpointObservation(ctx, tx, run, checkpoint, digest)
	if err != nil {
		return nil, err
	}
	if out.State == "waiting" {
		var reasons []string
		if json.Unmarshal(reason, &reasons) != nil || len(reasons) == 0 {
			return nil, ErrConflict
		}
		out.Wait = executionWaitObservation(run, out.Phase, out.Cursor, reasons)
	}
	return &out, nil
}

func executionCheckpointObservation(ctx context.Context, tx *sql.Tx, run AgentRunID, checkpoint string, digest []byte) (*ExecutionEvidenceReference, error) {
	if checkpoint != "" && len(digest) != sha256.Size {
		return nil, ErrConflict
	}
	if err := validateLoopCheckpoint(ctx, tx, run, checkpoint, digest); err != nil {
		return nil, err
	}
	if checkpoint == "" {
		return retainedCheckpointObservation(ctx, tx, run)
	}
	copyDigest := [32]byte{}
	copy(copyDigest[:], digest)
	return &ExecutionEvidenceReference{Owner: "studio", Kind: "progress_checkpoint", Reference: "studio-run:" + string(run) + "/checkpoints", Digest: copyDigest, Available: true}, nil
}

func retainedCheckpointObservation(ctx context.Context, tx *sql.Tx, run AgentRunID) (*ExecutionEvidenceReference, error) {
	var step int64
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT step,checkpoint FROM studio_progress WHERE run_id=? ORDER BY step DESC LIMIT 1`, run).Scan(&step, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var checkpoint ProgressCheckpoint
	if step <= 0 || json.Unmarshal(raw, &checkpoint) != nil || checkpoint.Step != uint64(step) {
		return nil, ErrConflict
	}
	prefix := string(run) + "-inv-"
	ordinal, err := strconv.ParseUint(strings.TrimPrefix(checkpoint.Invocation, prefix), 10, 64)
	if err != nil || ordinal == 0 || checkpoint.Invocation != prefix+strconv.FormatUint(ordinal, 10) {
		return nil, ErrConflict
	}
	return &ExecutionEvidenceReference{Owner: "studio", Kind: "progress_checkpoint", Reference: "studio-run:" + string(run) + "/checkpoints", State: "retained", Digest: sha256.Sum256(raw), Available: true}, nil
}

func executionWaitObservation(run AgentRunID, phase string, cursor int64, reasons []string) *ExecutionWaitObservation {
	cause := reasons[0]
	w := &ExecutionWaitObservation{
		Stage: phase, Cause: cause, Title: "조사 필요", Detail: "분류되지 않은 Studio 중단 근거를 보존했습니다. 같은 evidence를 다시 읽어 실행하지 않습니다.",
		Impact: "agent_run_progress", Owner: "studio", NextAction: "investigate_preserved_evidence", Surface: "run",
		Wake: ExecutionWake{Kind: "owner_evidence_changed", Condition: "Studio receipt, input, capability or explicit owner decision changes"}, InvestigationRequired: true,
	}
	digest := sha256.Sum256([]byte(strings.Join(reasons, "\x00")))
	w.Evidence = []ExecutionEvidenceReference{{Owner: "studio", Kind: "runtime_wait", Reference: "studio-run:" + string(run) + "/wait/" + strconv.FormatInt(cursor, 10), Digest: digest, Available: true}}
	switch cause {
	case "quota_unavailable", "quota_observation_required", "quota_reset_required", "rate_limited", "settlement_confirmation_required":
		w.Title, w.Detail, w.Owner, w.NextAction, w.Surface = "계정 확인 필요", "현재 계정 상태를 확인한 뒤 Task 실행을 명시적으로 요청해야 합니다.", "operator", "review_account_state_then_request_task_execution", "accounts"
		w.Wake, w.InvestigationRequired = ExecutionWake{Kind: "operator_action", Condition: "review account state, then request this stopped Task"}, false
	case "tool_processing_uncommitted", "submission_processing_uncommitted", "execution_persistence_uncommitted":
		w.Title, w.Detail, w.NextAction = "근거 저장 실패", "처리 결과 저장이 확정되지 않아 다음 context로 진행하지 않습니다.", "retry_owner_persistence"
		w.Wake, w.InvestigationRequired = ExecutionWake{Kind: "persistence_available", Condition: "owner persistence succeeds", Automatic: true}, false
	case modelRetryPersistenceWait:
		w.Title, w.Detail, w.Owner, w.NextAction = "재시도 근거 저장 확인 필요", "보존된 retry disposition 저장을 확인한 뒤 실행 owner를 다시 시작해야 합니다.", "studio", "restore_persistence_then_restart_execution"
		w.Wake, w.InvestigationRequired = ExecutionWake{Kind: "operator_action", Condition: "retry persistence is restored and the execution owner restarts"}, false
	case tokenAssessmentPersistenceWait:
		w.Title, w.Detail, w.Owner, w.NextAction = "감독 결과 저장 확인 필요", "보존된 token assessment의 저장을 다시 확인한 뒤 같은 Run을 재개합니다.", "studio", "restore_persistence_then_restart_execution"
		w.Wake, w.InvestigationRequired = ExecutionWake{Kind: "operator_action", Condition: "Studio persistence is restored and the execution owner restarts"}, false
	case tokenUsageReconciliationWait:
		w.Title, w.Detail, w.NextAction = "사용량 정산 대기", "원 invocation의 실제 사용량 receipt를 기다립니다.", "confirm_original_usage"
		w.Wake, w.InvestigationRequired = ExecutionWake{Kind: "usage_receipt_changed", Condition: "the original invocation usage is confirmed", Automatic: true}, false
	case tokenUsageOwnerDecisionWait:
		w.Title, w.Detail, w.Owner, w.NextAction = "사용량 결정 확인 필요", "보존된 call recovery decision의 담당·다음 행동을 확인해야 합니다.", "operator", "review_call_recovery_decision"
		w.Wake, w.InvestigationRequired = ExecutionWake{Kind: "operator_action", Condition: "the recorded recovery decision or usage evidence changes"}, false
	case tokenAllocationReconciliationWait:
		w.Title, w.Detail, w.Owner, w.NextAction = "예산 배정 확인 필요", "Flow의 보존 allocation을 다시 읽어 grant 적용 여부를 확인합니다.", "flow", "reconcile_allocation_then_restart_execution"
		w.Wake, w.InvestigationRequired = ExecutionWake{Kind: "operator_action", Condition: "the Flow allocation is reconciled and the execution owner restarts"}, false
	case string(ToolCodeCapabilityUnavailable), string(ToolCodeDefinitionConflict):
		w.Title, w.Detail, w.Owner, w.NextAction, w.Surface = "Tool 구성 복구 필요", "현재 Tool capability 또는 정의 구성이 실행을 허용하지 않습니다.", "operator", "repair_tool_configuration", "configuration"
		w.Wake, w.InvestigationRequired = ExecutionWake{Kind: "tool_configuration_changed", Condition: "Tool capability, authority, broker or definitions change"}, false
	case "account_authentication_required", "account_configuration_required", "account_credentials_unavailable", "credential_refresh_unknown":
		w.Title, w.Detail, w.Owner, w.NextAction, w.Surface = "계정 확인 필요", "현재 계정 권한 또는 credential 근거가 필요합니다.", "operator", "review_account_state", "accounts"
		w.Wake, w.InvestigationRequired = ExecutionWake{Kind: "permission_changed", Condition: "account authority or credentials change"}, false
	case "model_capability_options_unavailable", "catalog_refresh_required":
		w.Title, w.Detail, w.Owner, w.NextAction, w.Surface = "모델 지원 확인 필요", "최신 인증 관측에서 선택한 모델·옵션을 확인할 수 없습니다. 계정 관측을 갱신하거나 지원되는 Role 경로를 선택해야 합니다.", "operator", "refresh_or_select_supported_model", "accounts"
		w.NextAction = "refresh_model_or_route_then_request_task_execution"
		w.Wake, w.InvestigationRequired = ExecutionWake{Kind: "operator_action", Condition: "refresh catalog or Role route, then request this stopped Task"}, false
	case "execution_investigation_required":
		w.Title, w.Detail = "실행 원인 조사 필요", "Studio가 현재 단계의 오류를 분류하지 못했습니다. 원 실행 근거와 가능한 효과를 조사해야 합니다."
	}
	return w
}

func publicExecutionBudget(b BudgetSummary) *ExecutionBudgetObservation {
	chargedCost := b.CostMicros
	worker, supervisor, b := executionMeterBudget(b)
	unknown := len(b.Unsettled) + len(b.CostUnsettled) + len(b.ReasoningUnsettled)
	out := &ExecutionBudgetObservation{
		Worker: worker, Supervisor: supervisor,
		Identity: b.Identity, ApprovalReference: b.ApprovalReference, MeterStatus: b.MeterStatus,
		InputTokens: b.InputTokens, OutputTokens: b.OutputTokens, ReasoningTokens: b.ReasoningTokens, CostMicros: b.CostMicros,
		UnknownUsage: unknown, UnsettledEffects: len(b.UnsettledEffects), Reason: b.Reason, Resumable: b.Resumable, RemainingWork: boundedStudioText(b.RemainingWork, 400),
	}
	generalUnknown := len(b.Unsettled) > 0
	out.Input = publicBudgetLimit(b.Limits.InputTokens, b.InputTokens, generalUnknown)
	out.Output = publicBudgetLimit(b.Limits.OutputTokens, b.OutputTokens, generalUnknown)
	reasoning := b.KnownReasoningTokens
	if b.ReasoningTokens != nil {
		reasoning = *b.ReasoningTokens
	}
	out.Reasoning = publicBudgetLimit(b.Limits.ReasoningTokens, reasoning, b.ReasoningTokens == nil || len(b.ReasoningUnsettled) > 0)
	var cost uint64
	if chargedCost != nil {
		cost = *chargedCost
	}
	out.Cost = publicBudgetLimit(b.Limits.CostMicros, cost, b.CostMicros == nil || len(b.CostUnsettled) > 0)
	return out
}

func publicBudgetLimit(limit *BudgetLimit, used uint64, unknown bool) ExecutionBudgetLimitObservation {
	out := ExecutionBudgetLimitObservation{Used: used, Unknown: unknown}
	if limit == nil {
		return out
	}
	out.Approved, out.Source, out.Reason = new(limit.Value), limit.Source, limit.Reason
	if unknown {
		return out
	}
	remaining := uint64(0)
	if used < limit.Value {
		remaining = limit.Value - used
	}
	out.Remaining = new(remaining)
	return out
}

func boundedStudioText(value string, limit int) string {
	value = strings.TrimSpace(value)
	if len(value) <= limit {
		return value
	}
	for limit > 0 && !utf8.RuneStart(value[limit]) {
		limit--
	}
	return value[:limit] + "…"
}
