package studio

import (
	"errors"
	"github.com/almightie0214/igor-theora/internal/nativeprocess"
	"strings"
)

// A protected effect can be avoided by choosing a nonconflicting Tool. This
// reports an admission denial, never completion of the original operation.
var ErrToolResourceProtected = errors.New("Tool resource protected by an unresolved operation")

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
	if errors.As(err, &classified) && !classified.Code.Correctable() && classified.Code != ToolCodeInvestigationRequired {
		return []string{string(classified.Code)}
	}
	return nil
}

func (c ToolProcessingCode) Correctable() bool {
	switch c {
	case ToolCodeInvalidArgument, ToolCodeUnknownTool, ToolCodePermissionDenied, ToolCodeNotExecuted, ToolCodeMalformedBinding, ToolCodeResourceProtected:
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
	case ToolCodeResourceProtected:
		return "observe_original_effect_or_choose_nonconflicting_tool"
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
	if errors.Is(err, nativeprocess.ErrCleanupIncomplete) {
		return &toolCallError{Code: ToolCodeInvestigationRequired, Message: err.Error(), cause: err}
	}
	if errors.Is(err, ErrToolResourceProtected) {
		return &toolCallError{Code: ToolCodeResourceProtected, Message: ErrToolResourceProtected.Error(), cause: err}
	}
	var classified *toolCallError
	if errors.As(err, &classified) {
		return classified
	}
	var wait *toolWaitError
	if errors.As(err, &wait) && len(wait.Reasons) == 1 {
		code := ToolProcessingCode(wait.Reasons[0])
		switch code {
		case ToolCodeCapabilityUnavailable, ToolCodeDefinitionConflict, ToolCodeProcessingUncommitted:
			return &toolCallError{Code: code, Message: err.Error(), cause: err}
		}
	}
	if errors.Is(err, ErrProcessAuthority) || errors.Is(err, ErrProcessProfileStale) || errors.Is(err, ErrUnavailable) {
		return capabilityUnavailableError(err)
	}
	if strings.Contains(err.Error(), "temporary Tool authority denied") {
		return permissionDeniedError(err)
	}
	switch err.Error() {
	case "Tool denied", "Reviewer Tool denied":
		return permissionDeniedError(err)
	}
	return &toolCallError{Code: ToolCodeInvestigationRequired, Message: err.Error(), cause: err}
}

func toolPersistenceError(err error) error {
	var boundary *transactionBoundaryError
	if errors.As(err, &boundary) {
		return &toolCallError{Code: ToolCodeProcessingUncommitted, Message: err.Error(), cause: err}
	}
	if err == nil || errors.Is(err, ErrConflict) {
		return err
	}
	return &toolCallError{Code: ToolCodeProcessingUncommitted, Message: err.Error(), cause: err}
}

func toolTransactionPersistenceError(err error) error {
	var boundary *transactionBoundaryError
	if errors.As(err, &boundary) {
		return toolPersistenceError(err)
	}
	return err
}
