package gate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/session"
)

const FindingContract = `실제 입력과 상태에서 재현되는 결함, 완료 기준이나 작업 범위 위반을 지적한다. 보안·자료 손실·신뢰 경계 문제는 입력 출처와 무관하게 확인한다. 사실과 추론을 구분하고 취향이나 근거 없는 제안은 제외한다.
findings에는 한 원인당 고유한 양의 정수 number, 위치 location, 재현 방법과 관찰 결과 observation, 기대 결과 expected를 적는다. 같은 미해결 지적에만 reraises로 지정된 직전 목록의 번호를 연결한다. 통과하면 빈 목록을 낸다.`

const finalReviewPrompt = `# 최종 리뷰
독립된 후보 사본에서 base부터 후보까지의 전체 변경을 Task와 설계서의 각 항목에 대조한다. 조각 간 연결, 의도한 변경과 보존할 동작, 범위 밖의 변경을 확인한다.
Task 원문·제약·제외 범위가 변경을 금지한 파일이나 기존 테스트 기대값을 바꿨다면 일반 갱신 지침이나 조율자 승인과 관계없이 지적한다. 필수 검사를 누락하거나 완화했는지 확인하고 변경 금지와 양립하지 않는 조건은 근거와 함께 보고한다.
auto 기준은 실제 실행한 테스트와 결과로, review 기준은 구현과 관찰 근거로 확인한다. 고정한 인수 테스트를 우회하지 않았는지, 구현 단계에 맡긴 검증을 마쳤는지 확인한다. 이전 지적은 처리 보고와 원인 확인 결과를 대조해 해결 여부와 거절 근거를 판단한다.
하네스가 제공한 검사 결과와 변경 표시를 살핀다. 생략한 검사(skipped_checks)를 통과로 간주하지 않는다. 검사 경로 밖의 변경(unchecked)이 충분히 검증됐는지 확인한다. 검사 시간 증가는 조사 단서로만 사용한다.
의존성·빌드 스크립트 변경과 외부 접속은 Task나 결정 기록의 근거를 확인한다. 근거 없는 변경과 접속, 데이터 유출·악성 동작을 지적한다.
findings로 보고한다. 중간에 검사만 실패한 회차가 있어도 같은 미해결 지적은 reraises로 직전 최종 리뷰 목록(previous_findings)의 번호에 연결한다.`

func (d Deps) review(ctx context.Context, dir string, in Input, patch []byte, v Verdict) (ReviewResult, error) {
	type acceptanceTest struct {
		Command string   `json:"command"`
		Files   []string `json:"files"`
	}
	var acceptance *acceptanceTest
	if in.Acceptance != nil {
		acceptance = &acceptanceTest{in.Acceptance.Command, slices.Sorted(maps.Keys(in.Acceptance.FileHashes))}
	}
	times := struct {
		Current  CheckTimes `json:"current_check_times"`
		Previous any        `json:"previous_pass_check_times"`
	}{v.Times, "이전 통과 없음"}
	if in.PreviousTimes != nil {
		times.Previous = in.PreviousTimes
	}
	facts, err := json.Marshal(struct {
		Acceptance    *acceptanceTest `json:"acceptance,omitempty"`
		Decisions     []Decision      `json:"decisions"`
		Checks        []CheckResult
		Skipped       []string `json:"skipped_checks"`
		Flags         []Flag
		CheckTimes    any               `json:"check_times"`
		PriorFindings []session.Finding `json:"previous_findings,omitempty"`
		Network       json.RawMessage   `json:"network,omitempty"`
		PieceReports  json.RawMessage   `json:"piece_reports,omitempty"`
	}{
		Network: d.Network(), Acceptance: acceptance, Decisions: in.Decisions, Checks: v.Checks, Skipped: v.Skipped, Flags: v.Flags, CheckTimes: times,
		PriorFindings: in.PreviousFindings, PieceReports: json.RawMessage(in.PieceReports),
	})
	if err != nil {
		return ReviewResult{}, err
	}
	s := session.Session{TaskBrief: in.TaskBrief,
		ReviewTurn: in.Base + "/" + in.Candidate, ReviewPatchBytes: len(patch),
		ReviewPrompt: finalReviewPrompt + "\n\n# Task and gate evidence\n" + string(facts) + "\n\n# Base to candidate diff\n" + string(patch),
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
		return ReviewResult{Reason: fmt.Sprintf("reviewer returned no verdict (%s)", res.Reason)}, nil
	}
	return ReviewResult{Findings: res.Report.Findings}, nil
}
