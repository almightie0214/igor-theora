package codex

import (
	"cmp"
	"errors"
	"net/http"
)

type FailureDetail struct {
	Kind    string `json:"error_kind"`
	Raw     string `json:"raw"`
	Meaning string `json:"meaning"`
}

// ResponseFailure retains the classified provider error across session and Task shutdown.
type ResponseFailure struct {
	FailureDetail
	cause error
}

func (f *ResponseFailure) Error() string { return f.cause.Error() }
func (f *ResponseFailure) Unwrap() error { return f.cause }

// ErrTargetSetting identifies a target unusable with the current catalog.
// A call skips it for the role's next target without asking the provider.
type ErrTargetSetting struct {
	Role, Target string
	Reason       error
}

func (e *ErrTargetSetting) Error() string {
	return "roles." + e.Role + ": " + e.Target + ": " + e.Reason.Error()
}
func (e *ErrTargetSetting) Unwrap() error { return e.Reason }

func DescribeFailure(err error) *ResponseFailure {
	if failure, ok := errors.AsType[*ResponseFailure](err); ok {
		return failure
	}
	kind, meaning, raw := classifyFailure(err)
	return &ResponseFailure{FailureDetail{Kind: kind, Meaning: meaning, Raw: cmp.Or(raw, err.Error())}, err}
}

func classifyFailure(err error) (kind, meaning, raw string) {
	if e, ok := errors.AsType[*ErrTargetSetting](err); ok {
		// An attempt already names its target.
		return "setting", "건너뜀 · roles." + e.Role + ": " + e.Reason.Error(), ""
	}
	if e, ok := errors.AsType[*ErrQuotaReached](err); ok {
		return "quota", "계정 한도에 도달함", e.Body
	}
	if e, ok := errors.AsType[*ErrProviderRejected](err); ok {
		switch e.Status {
		case http.StatusTooManyRequests, http.StatusForbidden:
			return "access", "계정의 모델 사용 권한을 확인하세요", e.Body
		default:
			return "auth", "인증 거부 · 다시 로그인 필요", e.Body
		}
	}
	if e, ok := errors.AsType[*ErrCreditExhausted](err); ok {
		return "credit", "계정 잔액과 결제 한도를 확인하세요", e.Body
	}
	if e, ok := errors.AsType[*ErrModelUnsupported](err); ok {
		return "model", "지원하지 않는 모델 · 역할 설정을 확인하세요", e.Body
	}
	if e, ok := errors.AsType[*ErrRequestRejected](err); ok {
		return "request", "모델이 요청을 거부함", e.Body
	}
	switch {
	case errors.Is(err, ErrClientVersion):
		return "client_version", ErrClientVersion.Error(), ""
	case errors.Is(err, ErrContextOverflow):
		return "context", "모델 창 초과", ""
	case errors.Is(err, ErrNotLoggedIn), errors.Is(err, ErrAuthFileInvalid), errors.Is(err, ErrAccountIDMissing):
		return "auth", "계정 인증 필요 · 다시 로그인 필요", ""
	case errors.Is(err, ErrProviderUnavailable):
		return "unavailable", "모델 제공자에 연결할 수 없음", ""
	default:
		return "provider", "모델 요청 실패", ""
	}
}
