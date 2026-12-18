package taskloop

import (
	"fmt"
	"slices"

	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

// Each accepted submission advances the durable phase before another model
// is started. Replaying a cause reply never schedules a second cause check.
func (r *run) revisePiece(p *piece, report *pieceReport) (session.Result, error) {
	for {
		result, err := r.submission(p, report)
		if err != nil || result.Report == nil || result.Report.Status != "done" {
			return result, err
		}
		var rev pieceReview
		if latest := report.latest(); latest != nil {
			rev.Findings = latest.openFindings()
		}
		if len(rev.Findings) == 0 {
			if !p.Acceptance {
				return result, nil
			}
			rev, err = r.inspectAcceptance(p, report, result.Report.Command)
			if err != nil || len(rev.Findings) == 0 {
				return result, err
			}
		}
		report.Submitted = nil
		if err := r.appendReview(p, report, rev); err != nil {
			return result, err
		}
		if err := r.opts.Store.SavePieceReview(r.task.ID, p.ID, "running", report); err != nil {
			return result, err
		}
	}
}

func (r *run) submission(p *piece, report *pieceReport) (session.Result, error) {
	review := report.latest()
	if review == nil || len(review.Findings) == 0 {
		return r.firstSubmission(p, report)
	}
	if review.Dispositions == nil {
		res, err := r.workPiece(p, report, review.Findings, report.notice())
		if err != nil || res.Report == nil {
			return res, err
		}
		review.Dispositions = res.Report.Dispositions
		review.Status, review.Summary, review.Command = res.Report.Status, res.Report.Summary, res.Report.Command
		if err := r.saveSubmission(p, report); err != nil {
			return res, err
		}
	}
	if review.Status == "done" && !review.Preflight && review.Checks == nil && len(review.fixed()) > 0 {
		if err := r.checkCauses(p, report); err != nil {
			return session.Result{}, err
		}
	}
	return session.Result{Reason: session.Reported, Report: &session.Report{Status: review.Status, Summary: review.Summary, Command: review.Command}}, nil
}

// Persist the first acceptance submission before asking a reviewer. If the
// harness stops after the reply, it can recover the same review turn.
func (r *run) firstSubmission(p *piece, report *pieceReport) (session.Result, error) {
	if sub := report.Submitted; sub != nil {
		return session.Result{Reason: session.Reported, Report: &session.Report{Status: "done", Summary: sub.Summary, Command: sub.Command}}, nil
	}
	res, err := r.workPiece(p, report, nil, session.Message{})
	if err == nil && p.Acceptance && res.Report != nil && res.Report.Status == "done" {
		report.Submitted = &acceptanceSubmission{Command: res.Report.Command, Summary: res.Report.Summary}
		err = r.saveSubmission(p, report)
	}
	return res, err
}

func (r *run) checkCauses(p *piece, report *pieceReport) error {
	review := report.latest()
	fixed := review.fixed()
	prompt := `# 원인 확인
아래 fixed 번호만 확인한다. 처리 보고와 실제 변경을 대조해 원인이 맞는지, 같은 원인을 작업 영역 전체에서 찾았는지, 찾은 곳과 바뀐 동작을 모두 처리·검증했는지 판단한다.
checks에 각 number를 한 번씩 적는다. closed가 true면 reason에 해결을 확인한 근거를, false면 남은 위치와 재현 조건 또는 부족한 확인을 적는다. 새 검토 항목을 끼워 넣지 않는다.
` + jsonText(fixed)
	res, err := r.inspectPiece(r.ctx, p, report, session.Tools{CauseFindings: fixed}, "checks", prompt)
	if err != nil {
		return err
	}
	if res.Report == nil {
		return fmt.Errorf("원인 확인 결과가 없음 (%s)", res.Reason)
	}
	review.Checks = res.Report.Checks
	return r.opts.Store.SavePieceReview(r.task.ID, p.ID, "running", report)
}

func (r *run) saveSubmission(p *piece, report *pieceReport) error {
	end, err := r.store.Snapshot(r.ctx)
	if err != nil {
		return err
	}
	diff, err := r.store.Diff(r.ctx, p.Start, end, 0)
	if err != nil {
		return err
	}
	report.End, report.Changes = end, summarize(diff.Changes)
	return r.opts.Store.SavePieceReview(r.task.ID, p.ID, "running", report)
}

func (review *pieceReview) fixed() []session.Finding {
	fixed := map[int]bool{}
	for _, d := range review.Dispositions {
		fixed[d.Number] = d.Action == "fixed"
	}
	return slices.DeleteFunc(slices.Clone(review.Findings), func(f session.Finding) bool { return !fixed[f.Number] })
}

func (review *pieceReview) openFindings() []session.Finding {
	unclosed := map[int]bool{}
	for _, c := range review.Checks {
		unclosed[c.Number] = !c.Closed
	}
	var open []session.Finding
	for _, f := range review.Findings {
		if unclosed[f.Number] {
			f.Reraises = f.Number
			open = append(open, f)
		}
	}
	return open
}

func (report *pieceReport) notice() session.Message {
	n := len(report.Reviews)
	rev := report.latest()
	m := session.Message{From: "harness", Instruction: true, Seq: n, Text: fmt.Sprintf("# 지적 (리뷰 %d)\n%s", n, jsonText(rev.Findings))}
	if n > 1 && len(report.Reviews[n-2].Checks) > 0 {
		m.Text += "\n\n# 원인 확인\n" + jsonText(report.Reviews[n-2].Checks)
	}
	if rev.ReplaceSession != 0 {
		prior := rev.repeatedParent(report.Reviews[:n-1])
		m.Text += "\n\n# 앞 시도 요약\n" + jsonText(report.Reviews[prior].reviewEvidence) + "\n바뀐 파일 요약\n" + jsonText(report.Changes)
	}
	return m
}

func (r *run) pieceSession(id string, report *pieceReport, notice session.Message, s *session.Session) (store.Checkpoint, error) {
	checkpoint, err := r.checkpoint(id, "implementer")
	if err != nil {
		return checkpoint, err
	}
	if rev := report.latest(); rev != nil && rev.ReplaceSession != 0 && checkpoint.ID == rev.ReplaceSession {
		checkpoint = store.Checkpoint{}
	}
	if notice.Text != "" {
		inbox := make(chan session.Message, 1)
		inbox <- notice
		s.Inbox = inbox
	}
	return checkpoint, nil
}
