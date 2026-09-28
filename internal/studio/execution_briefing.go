package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type ExecutionEvidenceReference struct {
	Owner, Kind, Reference string
	Digest                 [32]byte
	Available              bool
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
	Dirty                                                     bool
	ContentComplete                                           bool
	TrackedChanges, Untracked, Ignored                        int
}

const MaxOwnerBriefingBytes = 64 * 1024

type OwnerBriefingEnvelope struct {
	Classification     string
	Observation        string `json:",omitempty"`
	NodeRun            string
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
	origin := manifest.Admission.Origin.NodeRun
	if origin == nil || envelope.NodeRun != origin.RunID {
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
	if checkpoint != "" {
		if len(digest) != sha256.Size {
			return nil, ErrConflict
		}
		if err := validateLoopCheckpoint(ctx, tx, run, checkpoint, digest); err != nil {
			return nil, err
		}
		copyDigest := [32]byte{}
		copy(copyDigest[:], digest)
		out.Checkpoint = &ExecutionEvidenceReference{Owner: "studio", Kind: "progress_checkpoint", Reference: "studio-run:" + string(run) + "/checkpoints", Digest: copyDigest, Available: true}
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
	case "quota_unavailable", "quota_observation_required", "quota_reset_required", "rate_limited", "capacity_wait", "settlement_confirmation_required":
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
	unknown := len(b.Unsettled) + len(b.CostUnsettled) + len(b.ReasoningUnsettled) + len(b.SettlementUnsettled)
	out := &ExecutionBudgetObservation{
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
	if b.CostMicros != nil {
		cost = *b.CostMicros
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

func observeExecutionWorkspace(ctx context.Context, run ExecutionRun, observed time.Time) ExecutionWorkspaceObservation {
	out := executionWorkspaceIdentity(run, observed)
	w, err := ReadWorktreeReceipt(ctx, run.workspace)
	if err != nil {
		return out
	}
	return observeOwnedExecutionWorkspace(ctx, out, w)
}

// ObserveExecutionWorkspace performs the live owned-worktree read only for a
// Run selected by trusted composition. Project-wide history queries stay cheap.
func (s *Store) ObserveExecutionWorkspace(ctx context.Context, run ExecutionRun) ExecutionWorkspaceObservation {
	return observeExecutionWorkspace(ctx, run, time.Now().UTC())
}

func executionWorkspaceIdentity(run ExecutionRun, observed time.Time) ExecutionWorkspaceObservation {
	identity := sha256.Sum256(append([]byte(run.workspace+"\x00"), run.scopeDigest[:]...))
	return ExecutionWorkspaceObservation{Allocation: "allocation:" + formatDigest(identity), State: "owner_evidence_unavailable", Evidence: "studio-run:" + string(run.ID) + "/allocation", ObservedAt: observed}
}

func observeOwnedExecutionWorkspace(ctx context.Context, out ExecutionWorkspaceObservation, w WorktreeReceipt) ExecutionWorkspaceObservation {
	state, err := readExecutionWorkspaceState(ctx, w.Path)
	if err != nil {
		return out
	}
	untrackedContent, contentComplete, err := hashUntrackedWorkspaceContent(w.Path, state.untracked)
	if err != nil {
		return out
	}
	applyWorkspaceStatusCounts(&out, state.status)
	out.State, out.BaseCommit, out.HeadCommit, out.Tree = "observed_non_atomic", w.BaseCommit, state.head, state.tree
	out.ContentComplete = state.complete && contentComplete
	if !out.ContentComplete {
		out.State = "observed_bounded"
	}
	out.Dirty = len(state.status) != 0
	content := sha256.New()
	_, _ = content.Write([]byte(w.BaseCommit + "\x00" + state.head + "\x00" + state.tree + "\x00" + string(state.status) + "\x00"))
	_, _ = content.Write(state.diff)
	_, _ = content.Write(state.staged)
	_, _ = content.Write([]byte("\x00" + untrackedContent))
	copy(out.ContentDigest[:], content.Sum(nil))
	return out
}

type executionWorkspaceState struct {
	head, tree           string
	status, diff, staged []byte
	untracked            []byte
	complete             bool
}

func readExecutionWorkspaceState(ctx context.Context, path string) (executionWorkspaceState, error) {
	out := executionWorkspaceState{complete: true}
	var err error
	if out.head, err = worktreeCommand(ctx, path, "rev-parse", "--verify", "HEAD"); err != nil {
		return out, err
	}
	if out.tree, err = worktreeCommand(ctx, path, "rev-parse", "--verify", "HEAD^{tree}"); err != nil {
		return out, err
	}
	if out.status, out.complete, err = runWorkspaceObservationGit(ctx, path, "--no-optional-locks", "-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false", "status", "--porcelain=v1", "-z", "--untracked-files=all", "--ignored=matching", "--ignore-submodules=none"); err != nil {
		return out, err
	}
	var complete bool
	if out.diff, complete, err = runWorkspaceObservationGit(ctx, path, "--no-optional-locks", "diff", "--binary", "--no-ext-diff", "--no-textconv"); err != nil {
		return out, err
	}
	out.complete = out.complete && complete
	if out.staged, complete, err = runWorkspaceObservationGit(ctx, path, "--no-optional-locks", "diff", "--cached", "--binary", "--no-ext-diff", "--no-textconv"); err != nil {
		return out, err
	}
	out.complete = out.complete && complete
	out.untracked, complete, err = runWorkspaceObservationGit(ctx, path, "--no-optional-locks", "ls-files", "--others", "--exclude-standard", "-z")
	if !complete {
		if end := bytes.LastIndexByte(out.untracked, 0); end >= 0 {
			out.untracked = out.untracked[:end+1]
		} else {
			out.untracked = nil
		}
	}
	out.complete = out.complete && complete
	return out, err
}

func runWorkspaceObservationGit(ctx context.Context, path string, args ...string) ([]byte, bool, error) {
	const maxOutput = 4 << 20
	return runWorktreeGitBounded(newWorktreeGitCommand(ctx, path, args...), maxOutput)
}

func hashUntrackedWorkspaceContent(root string, paths []byte) (string, bool, error) {
	if len(paths) == 0 {
		return "", true, nil
	}
	const maxFiles, maxBytes = 256, int64(4 << 20)
	digest := sha256.New()
	complete, files, copied := true, 0, int64(0)
	for path := range strings.SplitSeq(string(paths), "\x00") {
		if path == "" {
			continue
		}
		files++
		if files > maxFiles {
			complete = false
			continue
		}
		fileComplete, n, err := hashWorkspaceFile(digest, root, path, maxBytes-copied)
		if err != nil {
			return "", false, err
		}
		copied += n
		if !fileComplete {
			complete = false
		}
	}
	return hex.EncodeToString(digest.Sum(nil)), complete, nil
}

func hashWorkspaceFile(digest io.Writer, root, path string, remaining int64) (bool, int64, error) {
	name := filepath.Join(root, filepath.FromSlash(path))
	relative, err := filepath.Rel(root, name)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return false, 0, ErrConflict
	}
	info, err := os.Lstat(name)
	if err != nil {
		return false, 0, err
	}
	_, _ = digest.Write([]byte(path + "\x00" + info.Mode().String() + "\x00"))
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(name)
		if err == nil {
			_, _ = digest.Write([]byte(target))
		}
		return err == nil, 0, err
	}
	if !info.Mode().IsRegular() || remaining <= 0 {
		return false, 0, nil
	}
	file, err := os.Open(name)
	if err != nil {
		return false, 0, err
	}
	n, copyErr := io.CopyN(digest, file, min(info.Size(), remaining))
	closeErr := file.Close()
	if errors.Is(copyErr, io.EOF) {
		copyErr = nil
	}
	err = errors.Join(copyErr, closeErr)
	return n == info.Size(), n, err
}

func applyWorkspaceStatusCounts(out *ExecutionWorkspaceObservation, status []byte) {
	for entry := range strings.SplitSeq(string(status), "\x00") {
		if len(entry) < 2 {
			continue
		}
		switch entry[:2] {
		case "??":
			out.Untracked++
		case "!!":
			out.Ignored++
		default:
			out.TrackedChanges++
		}
	}
}

func formatDigest(digest [32]byte) string { return hex.EncodeToString(digest[:8]) }
