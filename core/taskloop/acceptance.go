package taskloop

import (
	"fmt"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/session"
)

const acceptanceReviewContract = `각 auto 기준을 실제 사용 경로, 테스트의 기대 결과, base 실행 결과와 대조한다. 기준마다 기능 부재로 실패한 근거가 있어야 한다. 테스트가 실행되지 않았거나 환경·컴파일·명령 오류로 실패한 경우를 구분한다.
정상 결과가 주어져도 실패할 조건을 찾는다. 실제 사용자가 보는 값과 효과를 기준으로, 요구하지 않은 내부 표현이나 객체 전체의 일치까지 강제하면 고정 전에 지적한다. 앞선 실패 뒤 실행되지 않은 단언도 살핀다.
고정 전에 ` + checkConflict + ` 변경 금지 위반이나 인수 테스트 자체의 결함은 지적한다. 기존 checks와 새 요구만 충돌하면 근거를 확인하고 독립된 인수 테스트를 검토한다. 충돌의 최종 판단은 구현 뒤 최종 리뷰에서 한다. 허용된 기대값 갱신이 필요하면 이 조각에서 갱신했거나 일반 조각이 맡을 위치와 이유가 분명해야 한다.
고정 명령은 이 조각에서 추가·수정한 테스트를 모두 포함하고 무관한 검사는 제외해야 한다. 함께 실행한 호환성 사례의 통과는 허용한다. 변경 파일 전체에서 구현이 섞였거나 기존 검증이 부당하게 약해졌는지 확인한다. 구현 단계에 배정된 추가 검증은 그때 확인한다.`

func (r *run) projectChecks() string {
	checks := jsonText(r.definition.Checks)
	if len(checks) > 4096 {
		return "\n\n# 프로젝트 검사\n" + gate.Filename + "에서 변경 경로에 해당하는 기존 검사와 경로 제한이 없는 검사를 확인한다."
	}
	return "\n\n# 프로젝트 검사 (참고 자료)\n변경 경로에 해당하는 기존 검사를 확인한다. paths가 없으면 항상 실행한다.\n" + checks
}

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
			Expected:   changeRestrictions + " " + checkConflict + " 준비를 마치고 각 자동 기준의 테스트가 기능 부재로 실패해야 한다.",
		}
		rev.Preflight = true
		rev.Findings = []session.Finding{f}
		return rev, nil
	}
	res, err := r.pieceReviewer(r.ctx, p, report, evidence+r.projectChecks())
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
