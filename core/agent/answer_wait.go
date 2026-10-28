package agent

import (
	"context"
	"errors"

	"github.com/almightie0214/igor-theora/core/codex"
)

var ErrAnswerRequestAbsent = errors.New("no outstanding answer request")

func (l *loop) submitAfterAnswer(ctx context.Context, value Submit) (bool, string, error) {
	if out, err := l.taskSubmit(ctx); out != "" || err != nil {
		return false, out, err
	}
	if l.spec.SubmitAnswer != nil {
		expired, notice, err := l.spec.SubmitAnswer(ctx)
		if err != nil {
			return false, notice, &RunError{Failure: "internal_error", Cause: err}
		}
		if expired {
			l.result.Kind = "answer_wait"
			return true, "사람 답 기한이 지나 자리를 내준다.", nil
		}
		if notice != "" {
			l.pauseCalls = true
			return false, notice, nil
		}
	}
	l.result.Kind, l.result.Submit = "submit", &value
	return true, "submitted", nil
}

func (l *loop) waitAnswer(ctx context.Context, call codex.Item) (bool, string, error) {
	if l.spec.Lane || l.spec.WaitAnswer == nil {
		l.denials++
		return false, "tool_denied: wait_answer is unavailable", nil
	}
	if err := decodeArguments(call.Arguments, &struct{}{}); err != nil {
		return false, "tool_error: " + err.Error(), nil
	}
	expired, notice, err := l.spec.WaitAnswer(ctx)
	if errors.Is(err, ErrAnswerRequestAbsent) {
		return false, "tool_error: " + err.Error(), nil
	}
	if err != nil {
		return false, notice, &RunError{Failure: "internal_error", Cause: err}
	}
	if notice != "" {
		notice = "\n\n" + notice
	}
	if expired {
		l.result.Kind = "answer_wait"
		return true, "사람 답 기한이 지나 자리를 내준다." + notice, nil
	}
	l.pauseCalls = true
	return false, "답 또는 지시가 도착했다. 다음 요청의 Task 입력을 읽고 계속하라." + notice, nil
}
