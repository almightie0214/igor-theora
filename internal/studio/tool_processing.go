package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	ToolCodeInvalidArgument       ToolProcessingCode = "invalid_argument"
	ToolCodeUnknownTool           ToolProcessingCode = "unknown_tool"
	ToolCodePermissionDenied      ToolProcessingCode = "permission_denied"
	ToolCodeCapabilityUnavailable ToolProcessingCode = "tool_capability_unavailable"
	ToolCodeDefinitionConflict    ToolProcessingCode = "tool_definition_conflict"
	ToolCodeNotExecuted           ToolProcessingCode = "not_executed"
	ToolCodeMalformedBinding      ToolProcessingCode = "malformed_call_binding"
	ToolCodeProcessingUncommitted ToolProcessingCode = "tool_processing_uncommitted"
	EvidenceToolProcessing        EvidenceKind       = "tool_processing"
)

const malformedBindingGuidance = "This model response could not be bound to native Tool calls. Keep the original response. Send valid native function calls using admitted Tool names and JSON arguments that match the exposed schemas. Do not invent call IDs or claim Tool effects."

type ToolProcessingCode string

type ToolFieldIssue struct {
	Name  string `json:"name"`
	Issue string `json:"issue"`
}

type ToolProcessingResult struct {
	Stage       string             `json:"stage"`
	Code        ToolProcessingCode `json:"code"`
	Message     string             `json:"message"`
	Call        string             `json:"call,omitempty"`
	Invocation  string             `json:"invocation,omitempty"`
	Response    string             `json:"response,omitempty"`
	Effect      string             `json:"effect"`
	Correctable bool               `json:"correctable"`
	NextAction  string             `json:"next_action"`
	CauseCall   string             `json:"cause_call,omitempty"`
	Fields      []ToolFieldIssue   `json:"fields,omitempty"`
}

type plannedNativeCall struct {
	Call ToolCall
	Wire InvocationToolCall
	Err  *toolCallError
}

type nativeTurnInspection struct {
	Calls      []plannedNativeCall
	Output     *LoopOutput
	Binding    *toolCallError
	Submission error
	Contract   string
}

type toolCallError struct {
	Code    ToolProcessingCode
	Message string
	Fields  []ToolFieldIssue
	cause   error
}

func (e *toolCallError) Error() string {
	if e == nil {
		return ""
	}
	if e.cause != nil {
		return e.cause.Error()
	}
	if e.Message != "" {
		return e.Message
	}
	return string(e.Code)
}

func (e *toolCallError) Unwrap() error { return e.cause }

type toolWaitError struct {
	Reasons []string
	cause   error
}

func (e *toolWaitError) Error() string {
	if e.cause != nil {
		return e.cause.Error()
	}
	return strings.Join(e.Reasons, ",")
}

func (e *toolWaitError) Unwrap() error { return e.cause }

func toolWaitReasons(err error) []string {
	var wait *toolWaitError
	if errors.As(err, &wait) {
		return append([]string(nil), wait.Reasons...)
	}
	var classified *toolCallError
	if errors.As(err, &classified) && !classified.Code.Correctable() {
		return []string{string(classified.Code)}
	}
	return nil
}

func (c ToolProcessingCode) Correctable() bool {
	switch c {
	case ToolCodeInvalidArgument, ToolCodeUnknownTool, ToolCodePermissionDenied, ToolCodeNotExecuted, ToolCodeMalformedBinding:
		return true
	default:
		return false
	}
}

func (c ToolProcessingCode) NextAction() string {
	switch c {
	case ToolCodeInvalidArgument:
		return "correct_arguments"
	case ToolCodeUnknownTool, ToolCodePermissionDenied:
		return "choose_admitted_tool"
	case ToolCodeNotExecuted:
		return "wait_for_cause_correction"
	case ToolCodeMalformedBinding:
		return "resubmit_native_calls"
	case ToolCodeCapabilityUnavailable, ToolCodeDefinitionConflict:
		return "repair_configuration"
	case ToolCodeProcessingUncommitted:
		return "retry_processing_persist"
	default:
		return "inspect_owner_evidence"
	}
}

func invalidArgument(message string, fields []ToolFieldIssue) *toolCallError {
	return &toolCallError{Code: ToolCodeInvalidArgument, Message: message, Fields: fields}
}

func unknownToolError(name string) *toolCallError {
	return &toolCallError{Code: ToolCodeUnknownTool, Message: "unknown Tool " + name}
}

func permissionDeniedError(cause error) *toolCallError {
	if cause == nil {
		cause = errors.New("Tool denied")
	}
	return &toolCallError{Code: ToolCodePermissionDenied, Message: cause.Error(), cause: cause}
}

func capabilityUnavailableError(cause error) *toolCallError {
	if cause == nil {
		cause = ErrUnavailable
	}
	return &toolCallError{Code: ToolCodeCapabilityUnavailable, Message: "Studio Tool capability is unavailable", cause: cause}
}

func classifyToolError(err error) *toolCallError {
	if err == nil {
		return nil
	}
	var classified *toolCallError
	if errors.As(err, &classified) {
		return classified
	}
	if errors.Is(err, ErrProcessAuthority) {
		return capabilityUnavailableError(err)
	}
	if errors.Is(err, ErrUnavailable) {
		return capabilityUnavailableError(err)
	}
	if strings.Contains(err.Error(), "temporary Tool authority denied") {
		return permissionDeniedError(err)
	}
	switch err.Error() {
	case "Tool denied", "Reviewer Tool denied":
		return permissionDeniedError(err)
	}
	return &toolCallError{Code: ToolCodeProcessingUncommitted, Message: err.Error(), cause: err}
}

func processingOutcome(code ToolProcessingCode, call ToolCall, dispatch, message, cause string, fields []ToolFieldIssue) ToolProcessingResult {
	if message == "" {
		message = string(code)
	}
	action := code.NextAction()
	if code == ToolCodeNotExecuted && cause != "" {
		message = "not executed because " + cause + " was rejected"
	}
	return ToolProcessingResult{
		Stage: "preflight", Code: code, Message: message, Call: call.ID, Invocation: call.Invocation,
		Response: dispatch, Effect: "none", Correctable: code.Correctable(), NextAction: action, CauseCall: cause, Fields: fields,
	}
}

func inspectNativeTurn(request InvocationRequest, events []InvocationEvent) (nativeTurnInspection, error) {
	ins := nativeTurnInspection{Contract: request.OutputContract}
	salvaged, damaged := salvageNativeCalls(events)
	result, err := AssembleInvocation(request, events)
	if err != nil {
		if incompleteNativeTerminal(events) {
			return ins, err
		}
		if damaged {
			ins.Binding = &toolCallError{Code: ToolCodeMalformedBinding, Message: malformedBindingGuidance}
			return ins, nil
		}
		if len(salvaged) > 0 {
			ins.Calls = salvaged
			return ins, nil
		}
		return ins, err
	}
	if result.Terminal.Delivery != "received" || result.Terminal.Effect != "ended" {
		return ins, ErrConflict
	}
	ins.Calls = plannedCallsFromResult(result)
	if len(ins.Calls) > 0 {
		if result.Terminal.Reason != "tool_calls" {
			return ins, ErrConflict
		}
		return ins, nil
	}
	if result.Terminal.Reason != "completed" {
		return ins, ErrConflict
	}
	var text strings.Builder
	for _, item := range result.Content {
		text.WriteString(item.Text)
	}
	output, err := decodeRoleSubmission([]byte(text.String()), request.OutputContract)
	if err != nil {
		ins.Submission = err
		return ins, nil
	}
	if err := validateLoopOutput(output, request.OutputContract); err != nil {
		ins.Submission = err
		return ins, nil
	}
	ins.Output = output
	return ins, nil
}

func incompleteNativeTerminal(events []InvocationEvent) bool {
	if len(events) == 0 || events[len(events)-1].Terminal == nil {
		return false
	}
	terminal := *events[len(events)-1].Terminal
	return terminal.Delivery != "received" || terminal.Effect != "ended"
}

func salvageNativeCalls(events []InvocationEvent) ([]plannedNativeCall, bool) {
	var calls []plannedNativeCall
	damaged := false
	for _, event := range events {
		if event.Content == nil || event.Content.Call == nil {
			continue
		}
		wire := *event.Content.Call
		if wire.ID == "" || wire.Invocation == "" || wire.Name == "" {
			damaged = true
			continue
		}
		calls = append(calls, decodePlannedCall(wire))
	}
	return calls, damaged
}

func plannedCallsFromResult(result InvocationResult) []plannedNativeCall {
	var calls []plannedNativeCall
	for _, item := range result.Content {
		if item.Call == nil {
			continue
		}
		calls = append(calls, decodePlannedCall(*item.Call))
	}
	return calls
}

func decodePlannedCall(wire InvocationToolCall) plannedNativeCall {
	call, err := decodeNativeTool(wire)
	planned := plannedNativeCall{Call: call, Wire: wire}
	if err != nil {
		planned.Err = classifyToolError(err)
	}
	return planned
}

func appendInvocationToolResult(turn *InvocationTurn, call ToolCall, result ToolResult) error {
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	receipt := fmt.Sprintf("tool/%s/%x", call.ID, sha256.Sum256(raw))
	output, encoding := toolResultText(result.Output)
	value := InvocationToolResult{Call: call.ID, Invocation: call.Invocation, Status: result.Status, Output: output, OutputEncoding: encoding, Source: call.ID, EffectReceipt: receipt, Size: uint64(result.Size), Truncated: result.Truncated}
	turn.Content = append(turn.Content, InvocationContent{ID: call.ID + "-result", Kind: "tool_result", Role: "tool", Result: &value})
	return nil
}

type processingWrite struct {
	Call    ToolCall
	Outcome ToolProcessingResult
}

func (s *Store) recordToolProcessing(ctx context.Context, c ToolCall, dispatch string, outcome ToolProcessingResult) (ToolResult, error) {
	out, err := s.recordToolProcessingBatch(ctx, dispatch, []processingWrite{{Call: c, Outcome: outcome}})
	if err != nil {
		return ToolResult{}, err
	}
	return out[0], nil
}

func (s *Store) recordToolProcessingBatch(ctx context.Context, dispatch string, writes []processingWrite) (out []ToolResult, err error) {
	if len(writes) == 0 {
		return nil, nil
	}
	out = make([]ToolResult, len(writes))
	err = s.loopTransaction(ctx, func(tx *sql.Tx) error {
		for i, write := range writes {
			result, e := insertToolProcessingTx(ctx, tx, dispatch, write)
			if e != nil {
				return e
			}
			out[i] = result
		}
		return nil
	})
	if err != nil {
		return nil, &toolWaitError{Reasons: []string{string(ToolCodeProcessingUncommitted)}, cause: err}
	}
	return out, nil
}

func insertToolProcessingTx(ctx context.Context, tx *sql.Tx, dispatch string, write processingWrite) (out ToolResult, err error) {
	raw, err := json.Marshal(write.Outcome)
	if err != nil {
		return out, err
	}
	request, err := json.Marshal(write.Call)
	if err != nil {
		return out, err
	}
	digest := sha256.Sum256(request)
	out = ToolResult{Run: write.Call.Run, Invocation: write.Call.Invocation, Call: write.Call.ID, Status: ToolFailed, Output: raw, Error: string(write.Outcome.Code), Digest: sha256.Sum256(raw), Size: len(raw)}
	receipt, err := json.Marshal(out)
	if err != nil {
		return ToolResult{}, err
	}
	if err = fenceToolExecutor(ctx, tx, write.Call.Run, write.Call.ID, false); err != nil {
		return ToolResult{}, err
	}
	var old, stored []byte
	e := tx.QueryRowContext(ctx, `SELECT request_digest,receipt FROM studio_tool_calls WHERE run_id=? AND call_id=?`, write.Call.Run, write.Call.ID).Scan(&old, &stored)
	if e == nil {
		if string(old) != string(digest[:]) {
			return ToolResult{}, ErrConflict
		}
		return out, json.Unmarshal(stored, &out)
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return ToolResult{}, e
	}
	if _, e = appendEvidenceTx(ctx, tx, processingEvidence(write.Call, dispatch, write.Outcome, raw)); e != nil {
		return ToolResult{}, e
	}
	_, e = tx.ExecContext(ctx, `INSERT INTO studio_tool_calls(run_id,call_id,request_digest,receipt,source) VALUES(?,?,?,?,?)`, write.Call.Run, write.Call.ID, digest[:], receipt, raw)
	return out, e
}

func processingEvidence(c ToolCall, dispatch string, outcome ToolProcessingResult, raw []byte) EvidenceCommand {
	reference := string(outcome.Code)
	if !validKey(reference) {
		reference = "tool_processing"
	}
	return EvidenceCommand{Lane: c.Lane, Run: c.Run, Command: "tool-processing-" + dispatch + "-" + c.ID, Kind: EvidenceToolProcessing, Invocation: c.Invocation, Reference: reference, Digest: sha256.Sum256(raw)}
}

func (s *Store) recordResponseProcessing(ctx context.Context, lane LaneRef, run AgentRunID, dispatch, invocation string) error {
	raw := []byte(malformedBindingGuidance)
	err := s.loopTransaction(ctx, func(tx *sql.Tx) error {
		_, e := appendEvidenceTx(ctx, tx, EvidenceCommand{Lane: lane, Run: run, Command: "tool-processing-" + dispatch, Kind: EvidenceToolProcessing, Invocation: invocation, Reference: string(ToolCodeMalformedBinding), Digest: sha256.Sum256(raw)})
		return e
	})
	if err != nil {
		return &toolWaitError{Reasons: []string{string(ToolCodeProcessingUncommitted)}, cause: err}
	}
	return nil
}

func (s *Store) responseProcessingRecorded(ctx context.Context, run AgentRunID, dispatch string) (code string, found bool, err error) {
	var kind, reference string
	err = s.db.QueryRowContext(ctx, `SELECT kind,reference FROM studio_run_evidence WHERE run_id=? AND command=?`, run, "tool-processing-"+dispatch).Scan(&kind, &reference)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if kind != string(EvidenceToolProcessing) {
		return "", false, nil
	}
	return reference, true, nil
}

func (s *Store) toolReceiptByCall(ctx context.Context, run AgentRunID, call ToolCall) (out ToolResult, err error) {
	var raw []byte
	err = s.db.QueryRowContext(ctx, `SELECT receipt FROM studio_tool_calls WHERE run_id=? AND call_id=?`, run, call.ID).Scan(&raw)
	if err == nil {
		return out, json.Unmarshal(raw, &out)
	}
	if !errors.Is(err, sql.ErrNoRows) || call.Tool != "process.run" {
		return out, err
	}
	return s.nativeToolReceipt(ctx, run, call)
}

func (s *Store) lookupToolReceipt(ctx context.Context, run AgentRunID, call ToolCall) (ToolResult, error) {
	result, err := s.exactFileToolReceipt(ctx, call)
	if err == nil || !errors.Is(err, sql.ErrNoRows) {
		return result, err
	}
	if call.Tool != "process.run" {
		return ToolResult{}, err
	}
	return s.nativeToolReceipt(ctx, run, call)
}
