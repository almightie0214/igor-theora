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
	review := report.latest()
	if review == nil || len(review.Findings) == 0 {
		return r.workPiece(p, report, nil, session.Message{})
	}
	if review.Dispositions == nil {
		res, err := r.workPiece(p, report, review.Findings, report.notice(false))
		if err != nil || res.Report == nil {
			return res, err
		}
		review.Dispositions = res.Report.Dispositions
		review.Status, review.Summary, review.Command = res.Report.Status, res.Report.Summary, res.Report.Command
		if !slices.ContainsFunc(review.Dispositions, func(d session.Disposition) bool { return d.Action == "fixed" }) {
			return res, nil
		}
		if err := r.saveSubmission(p, report); err != nil {
			return res, err
		}
	}
	if review.Checks == nil {
		if err := r.checkCauses(p, report); err != nil {
			return session.Result{}, err
		}
	}
	if open := review.openFindings(); len(open) > 0 {
		res, err := r.workPiece(p, report, open, report.notice(true))
		if err == nil && res.Report != nil {
			review.Revised = res.Report.Dispositions
		}
		return res, err
	}
	return session.Result{Reason: session.Reported, Report: &session.Report{Status: review.Status, Summary: review.Summary, Command: review.Command}}, nil
}

func (r *run) checkCauses(p *piece, report *pieceReport) error {
	review := report.latest()
	fixed := review.fixed()
	s := session.Session{Contract: "읽기 전용으로 각 fixed의 cause가 실제 원인인지, 그 찾기 기준으로 맡은 범위 전체를 검색해 찾은 자리를 빠짐없이 처리했는지 확인한다. 각 번호의 closed와 관찰한 이유를 checks로 보고한다.",
		Brief: "# 원인 확인\n확인할 지적: " + jsonText(fixed), Tools: session.Tools{CauseFindings: fixed}}
	res, err := r.inspectPiece(r.ctx, p, report, s)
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
	open := map[int]bool{}
	for _, c := range review.Checks {
		open[c.Number] = !c.Closed
	}
	return slices.DeleteFunc(slices.Clone(review.Findings), func(f session.Finding) bool { return !open[f.Number] })
}

func (report *pieceReport) notice(cause bool) session.Message {
	n := len(report.Reviews)
	rev := report.latest()
	m := session.Message{From: "harness", Instruction: true, Seq: n * 2, Text: fmt.Sprintf("# 지적 (리뷰 %d)\n%s", n, jsonText(rev.Findings))}
	if cause {
		m.Seq++
		m.Text = fmt.Sprintf("# 원인 확인 (리뷰 %d)\n%s\n아직 닫히지 않은 지적만 다시 처리하고 보고한다.\n%s", n, jsonText(rev.Checks), jsonText(rev.openFindings()))
	} else if rev.ReplaceSession != 0 {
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
