package taskloop

import (
	"fmt"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/session"
)

const acceptanceReviewContract = "조각이 바꾼 파일 전체가 완료 기준과 설계에 맞는지, 바뀌는 기존 동작을 요구하는 테스트가 남았는지 확인한다. 각 auto 기준을 사용자의 입구에서 검증하는지, command가 이 조각에서 추가·수정한 테스트만 실행하는지 확인한다. 고정 전 실행 결과를 읽고 각 기준이 기능 부재 때문에 실패했는지, 환경·컴파일·명령 오류가 섞였는지 판단한다."

func (r *run) inspectAcceptance(p *piece, report *pieceReport, command string) (pieceReview, error) {
	var rev pieceReview
	end := report.End
	// A submitted revision already has a durable snapshot from the implementer.
	if report.latest() == nil {
		var err error
		end, err = r.store.Snapshot(r.ctx)
		if err != nil {
			return rev, err
		}
	}
	diff, err := r.store.Diff(r.ctx, p.Start, end, 0)
	if err != nil {
		return rev, err
	}
	report.End, report.Changes = end, summarize(diff.Changes)
	if len(diff.Changes) == 0 {
		report.Detail = "바뀐 파일이 없어 인수 테스트를 고정하지 않았습니다."
		return rev, nil
	}
	checks, why, err := gate.CheckAcceptance(r.ctx, r.base, p.Start, end, command, r.definition, r.gateDeps("인수 테스트 고정 전 확인"))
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
	res, err := r.pieceReviewer(r.ctx, p, report, evidence, acceptanceReviewContract)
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
