package store

import (
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
)

// StateText labels machine values only at their point of display.
func StateText(code string) string {
	// Preserve the original Korean output for unrelated states.
	if lang.Current() == lang.Korean {
		switch code {
		case "landing", "landing_failed", "passed", Unchanged, "prepared", "sending", "rejected", "pushed", "no_origin":
		default:
			return code
		}
	}
	if text := states[code]; text != nil {
		return text.Error()
	}
	return code
}

// EndText distinguishes a completed Task with no changes from one that applied them.
func EndText(reason string, unchanged bool) string {
	if reason == "passed" && unchanged {
		return StateText(Unchanged)
	}
	return StateText(reason)
}

var states = map[string]error{
	"decision":          lang.Errorf("결정"),
	"intervention":      lang.Errorf("개입"),
	"judge":             lang.Errorf("판정"),
	"stalled":           lang.Errorf("무진전"),
	"timeout":           lang.Errorf("시간 초과"),
	"closed":            lang.Errorf("세션이 끝나 멈춤"),
	"failed":            lang.Errorf("실패"),
	"pushed":            lang.Errorf("전송 성공"),
	"no_origin":         lang.Errorf("origin 없음"),
	"unchanged":         lang.Errorf("바꿀 것이 없었음"),
	"completed":         lang.Errorf("완료"),
	"incomplete":        lang.Errorf("미완료"),
	"checks":            lang.Errorf("검사"),
	"prepare":           lang.Errorf("준비"),
	"landing":           lang.Errorf("반영 중"),
	"harness":           lang.Errorf("하네스"),
	"orchestrator":      lang.Errorf("조율자"),
	"implementer":       lang.Errorf("구현자"),
	"reviewer":          lang.Errorf("리뷰어"),
	"provider":          lang.Errorf("모델 제공자"),
	"user":              lang.Errorf("사람"),
	"rejected":          lang.Errorf("전송 거절"),
	"prepared":          lang.Errorf("전송 준비"),
	"sending":           lang.Errorf("전송 중"),
	"waiting":           lang.Errorf("대기 중"),
	"running":           lang.Errorf("진행 중"),
	"done":              lang.Errorf("완료"),
	"blocked":           lang.Errorf("막힘"),
	"error":             lang.Errorf("오류"),
	"canceled":          lang.Errorf("취소됨"),
	"stopped":           lang.Errorf("멈춤"),
	"asking":            lang.Errorf("질문 중"),
	"review_ready":      lang.Errorf("검토 후 반영 대기"),
	"review_stale":      lang.Errorf("기준 변경 · 재검증 필요"),
	"discarded":         lang.Errorf("후보 폐기"),
	"token_limit":       lang.Errorf("토큰 상한 도달"),
	"cost_limit":        lang.Errorf("비용 상한 도달"),
	"time_limit":        lang.Errorf("실행 시간 상한 도달"),
	"price_missing":     lang.Errorf("모델 단가 필요"),
	"usage_pending":     lang.Errorf("사용량 확인 대기"),
	"usage_unknown":     lang.Errorf("사용량 복구 불가"),
	"interrupted":       lang.Errorf("끊김"),
	"passed":            lang.Errorf("반영됨"),
	"no_progress":       lang.Errorf("진전이 없어 멈춤"),
	"all_blocked":       lang.Errorf("사용할 계정이 없어 멈춤"),
	"landing_failed":    lang.Errorf("반영 실패"),
	"feedback":          lang.Errorf("피드백 강화"),
	"new_session":       lang.Errorf("새 세션"),
	"piece_fix":         lang.Errorf("담당 조각 재수정"),
	"split":             lang.Errorf("분할"),
	"stop":              lang.Errorf("멈춤"),
	"reset":             lang.Errorf("초기화"),
	"context_full":      lang.Errorf("모델 창 초과"),
	"report":            lang.Errorf("보고"),
	"round_handoff":     lang.Errorf("회차 인계"),
	"round_no_progress": lang.Errorf("진전이 없어 멈춤"),
}

func applyFailure(kind, choice string) (string, bool) {
	if kind != "landing" {
		return "", false
	}
	return strings.CutPrefix(choice, "landing_failed ")
}

// The stored failure code precedes the JSON record. The situation already names
// the failure when both fields are shown together.
func (d Decision) ChoiceAfterSituation() string {
	if details, failed := applyFailure(d.Kind, d.Choice); failed {
		return details
	}
	return ChoiceText(d.Kind, d.Choice)
}

func ChoiceText(kind, choice string) string {
	if details, failed := applyFailure(kind, choice); failed {
		return StateText("landing_failed") + " " + details
	}
	if kind == "stop" || kind == "intervention" {
		return StateText(choice)
	}
	return choice
}
