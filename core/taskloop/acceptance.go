package taskloop

import (
	"fmt"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/session"
)

const acceptanceReviewContract = `구현 전에 고정할 테스트를 검토한다. 아직 기능이 없다는 사실 자체는 지적하지 않는다. base에서 호출할 수 없는 새 인터페이스의 직접 검증은 구현 단계에 배정된 경우 그 시점에 확인한다. 각 auto 기준에 대한 실행 근거는 생략하지 않는다.
각 auto 기준을 실제 입력, 기대한 결과, 해당 테스트와 고정 전 실행 결과에 대조한다. 대표 입력으로 기준을 검증할 수 있다면 같은 동작의 세부 경계 사례나 다른 계층의 중복 검사를 고정 조건으로 추가하지 않는다. 실제 사용 경로에서 잘못된 결과도 통과할 수 있는지 확인한다. 기능 부재로 기대한 검증이 실패했는지, 명령·컴파일·환경 오류가 섞였는지 구분한다.
command가 이 조각에서 추가·수정한 테스트를 모두 실행하고 무관한 기존 검사는 제외하는지 확인한다. 함께 실행된 호환성 사례가 base에서 통과해도 된다. 이 조각에서 바꾸지 않은 기존 검사나 일회성 관찰을 고정 명령에 넣으라고 요구하지 않는다. 변경 파일 전체에서 기능 구현이 섞였는지, 바뀌기 전 동작을 요구하는 테스트가 남았는지, 무관한 검증을 약화했는지 살핀다.`

func (r *run) inspectAcceptance(p *piece, report *pieceReport, command string) (pieceReview, error) {
	var rev pieceReview
	end := report.End
	if report.Changes.Files == 0 {
		report.Detail = "바뀐 파일이 없어 인수 테스트를 고정하지 않았습니다."
		return rev, nil
	}
	checks, why, err := gate.CheckAcceptance(r.ctx, r.base, p.Start, end, command, r.definition, r.gateDeps("인수 테스트 고정 전 확인", "검사"))
	if err != nil {
		return rev, err
	}
	evidence := "# 고정 전 실행 확인\n고정할 명령: " + command + "\n" + jsonText(checks)
	if why != "" {
		failed := checks[len(checks)-1].Command
		f := session.Finding{
			Number: 1, Location: failed, Observation: why + "\n" + evidence,
			FailureKey: "acceptance-check:" + why + ":" + failed,
			Expected:   "준비를 마치고 각 자동 기준의 테스트가 기능 부재로 실패해야 한다.",
		}
		rev.Preflight = true
		rev.Findings = []session.Finding{f}
		return rev, nil
	}
	res, err := r.pieceReviewer(r.ctx, p, report, evidence)
	if err != nil {
		return rev, err
	}
	if res.Report == nil {
		return rev, fmt.Errorf("인수 조각 리뷰 결과가 없음 (%s)", res.Reason)
	}
	rev.Findings = res.Report.Findings
	if len(rev.Findings) > 0 {
		return rev, nil
	}
	diff, err := r.store.Diff(r.ctx, p.Start, end, 0)
	if err != nil {
		return rev, err
	}
	var paths []string
	for _, change := range diff.Changes {
		paths = append(paths, change.Path)
		if change.OldPath != "" {
			paths = append(paths, change.OldPath)
		}
	}
	hashes, err := r.store.FileHashes(r.ctx, end, paths)
	if err != nil {
		return rev, err
	}
	report.Pinned = &gate.Acceptance{Command: command, FileHashes: hashes}
	report.Reviews = append(report.Reviews, rev)
	return rev, nil
}
