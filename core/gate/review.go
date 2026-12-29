package gate

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
)

const FindingContract = `실제 입력과 상태에서 재현되는 결함, 완료 기준이나 작업 범위 위반을 지적한다. 보안·자료 손실·신뢰 경계 문제는 입력 출처와 무관하게 확인한다. 사실과 추론을 구분하고 취향이나 근거 없는 제안은 제외한다.
findings에는 한 원인당 고유한 양의 정수 number, 위치 location, 재현 방법과 관찰 결과 observation, 기대 결과 expected를 적는다. 같은 미해결 지적에만 reraises로 지정된 직전 목록의 번호를 연결한다. 통과하면 빈 목록을 낸다.`

const finalReviewPrompt = `# 최종 리뷰
독립된 후보 사본에서 base부터 후보까지의 전체 변경을 Task와 설계서의 각 항목에 대조한다. 조각 간 연결, 의도한 변경과 보존할 동작, 범위 밖의 변경을 확인한다.
Task 원문·제약·제외 범위가 변경을 금지한 파일이나 기존 테스트 기대값을 바꿨다면 일반 갱신 지침이나 조율자 승인과 관계없이 지적한다. 필수 검사 누락이나 완화도 지적한다.
이번 판정에 check_conflict가 있으면 조율자의 주장을 그대로 믿지 말고 실패한 checks의 모든 명령과 그 안의 실패 항목 하나하나를 실제 테스트 파일을 열어 Task 원문·제약·제외 범위와 직접 대조한다. 명령 단위로만 실패가 표시된 경우에도 모든 원인을 확인한다. 단 하나라도 구현 결함, 의도치 않은 회귀, 환경 오류, 변경 금지가 명시되지 않은 일반 테스트의 미갱신이거나 근거가 부족해 확인할 수 없으면 반드시 findings로 거부한다. 모든 실패가 명시적으로 변경이 금지된 기존 검사와 새 요구 사이의 직접 충돌이고 다른 결함이나 범위 위반도 없을 때만 빈 findings를 낸다.
각 auto 기준마다 구현자가 추가·갱신한 실행 가능한 자동 테스트가 실제 사용 경로의 입력과 관찰 가능한 결과를 검증하는지 확인한다. checks에서 이미 통과한 회귀 검사는 파일 이름을 추측해 중복 실행하지 말고, checks에서 실행되지 않은 새 대상 테스트만 깨끗한 후보 사본에서 직접 실행해 실제 통과를 확인한다. 누락·미실행·실패, 약해진 검증, 테스트 전용 우회나 내부 단계만 확인하는 검사는 지적한다.
구현자가 작성한 테스트가 통과해도 변경된 핵심 동작의 경계를 직접 확인한다. Task의 요구와 실제 사용 경로, 전체 변경 내역을 바탕으로 ① 새 동작이 성립하는 조건의 경계와 ② 변경 뒤에도 유지되어야 하는 동작에서 각각 반례 후보를 한 건 이상 고른다. 실행 전에 각 입력과 상태에서 기대하는 결과를 정한다. 읽기 전용 셸에서 짧은 일회성 스크립트로 직접 실행해 관찰한 결과와 대조한다. 여러 줄 스크립트는 command "python -" 등과 stdin을 사용한다. 실제 입력과 상태에서 재현한 결함만 findings로 보고한다.
추가 실행은 checks에 포함되지 않은 새로 추가·수정된 대상 테스트와 짧고 집중된 반례 검사로만 제한한다. checks 밖의 관련 없는 테스트 디렉터리 전체, 저장소 전체 테스트, 느린 --doctest-modules 전수 검사를 실행하지 않는다.
review 기준은 직접 검토하고 모든 기준에서 구현의 경계 사례와 보존 동작을 확인한다. 이전 지적은 처리 보고와 이번 변경, 별도 원인 확인 결과가 있으면 그 결과까지 대조해 해결 여부와 거절 근거를 판단한다.
하네스가 제공한 검사 결과와 변경 표시를 살핀다. 생략한 검사(skipped_checks)를 통과로 간주하지 않는다. 검사 경로 밖의 변경(unchecked)이 충분히 검증됐는지 확인한다. 검사 시간 증가는 조사 단서로만 사용한다.
의존성·빌드 스크립트 변경과 외부 접속은 Task나 결정 기록의 근거를 확인한다. 근거 없는 변경과 접속, 데이터 유출·악성 동작을 지적한다.
findings로 보고한다. 중간에 검사만 실패한 회차가 있어도 같은 미해결 지적은 reraises로 직전 최종 리뷰 목록(previous_findings)의 번호에 연결한다.`

func (d Deps) reviewFacts(in Input, v Verdict) ([]byte, error) {
	times := struct {
		Current  CheckTimes `json:"current_check_times"`
		Previous any        `json:"previous_pass_check_times"`
	}{v.Times, lang.Say("이전 통과 없음")}
	if in.PreviousTimes != nil {
		times.Previous = in.PreviousTimes
	}
	return json.Marshal(struct {
		CheckConflict string     `json:"check_conflict,omitempty"`
		Decisions     []Decision `json:"decisions"`
		Checks        []CheckResult
		Skipped       []string `json:"skipped_checks"`
		Flags         []Flag
		CheckTimes    any               `json:"check_times"`
		PriorFindings []session.Finding `json:"previous_findings,omitempty"`
		Network       json.RawMessage   `json:"network,omitempty"`
		PieceReports  json.RawMessage   `json:"piece_reports,omitempty"`
	}{
		Network: d.Network(), Decisions: in.Decisions, Checks: v.Checks, Skipped: v.Skipped, Flags: v.Flags, CheckTimes: times,
		CheckConflict: in.CheckConflict, PriorFindings: in.PreviousFindings, PieceReports: json.RawMessage(in.PieceReports),
	})
}

func (d Deps) review(ctx context.Context, dir string, in Input, patch []byte, v Verdict) (ReviewResult, error) {
	facts, err := d.reviewFacts(in, v)
	if err != nil {
		return ReviewResult{}, err
	}
	turn := in.Base + "/" + in.Candidate
	if in.CheckConflict != "" {
		// Never replay a verdict for a different claim or a fresh set of failures.
		turn += fmt.Sprintf("/%x", sha256.Sum256(facts))
	}
	inline := session.InlineReviewPatch(patch)
	s := session.Session{WorkDir: dir, TaskBrief: in.TaskBrief,
		ReviewTurn: turn, ReviewPatchBytes: len(inline),
		ReviewPrompt: finalReviewPrompt + "\n\n# Task and gate evidence\n" + string(facts) + "\n\n# Base to candidate diff\n" + inline,
		Tools:        session.Tools{Findings: in.PreviousFindings}}
	var w Worker
	var cache string
	s.Tools.OpenExecutor = func() (session.Executor, error) {
		var err error
		w, cache, err = d.Start(ctx, dir, true)
		return w, err
	}
	res, err := d.Session(ctx, s)
	if w != nil {
		err = errors.Join(err, w.Close(), fileio.RemoveAll(cache))
	}
	if err != nil {
		return ReviewResult{}, err
	}
	if res.Report == nil {
		return ReviewResult{Reason: lang.Say("reviewer returned no verdict (%s)", res.Reason)}, nil
	}
	return ReviewResult{Findings: res.Report.Findings}, nil
}
