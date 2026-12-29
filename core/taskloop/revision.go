package taskloop

import (
	"context"
	"slices"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

// Each accepted submission advances the durable phase before another model
// is started. Replaying a cause reply never schedules a second cause check.
func (r *run) revisePiece(ctx context.Context, p *piece, report *pieceReport) (session.Result, error) {
	for {
		result, err := r.submission(ctx, p, report)
		if err != nil || result.Report == nil || result.Report.Status != "done" {
			return result, err
		}
		var rev pieceReview
		if latest := report.latest(); latest != nil {
			rev.Findings = latest.openFindings()
		}
		if len(rev.Findings) == 0 {
			return result, nil
		}
		if err := r.appendReview(p, report, rev); err != nil {
			return result, err
		}
		if err := r.opts.Store.SavePieceReview(r.task.ID, p.ID, "running", report); err != nil {
			return result, err
		}
	}
}

func (r *run) submission(ctx context.Context, p *piece, report *pieceReport) (session.Result, error) {
	review := report.latest()
	if review == nil || len(review.Findings) == 0 {
		return r.workPiece(ctx, p, report, nil, session.Message{})
	}
	if review.Dispositions == nil {
		res, err := r.workPiece(ctx, p, report, review.Findings, report.notice())
		if err != nil || res.Report == nil {
			return res, err
		}
		review.Dispositions = res.Report.Dispositions
		review.Status, review.Summary = res.Report.Status, res.Report.Summary
		if err := r.saveSubmission(ctx, p, report); err != nil {
			return res, err
		}
	}
	// The next final review checks both closure and regressions for a single piece.
	r.mu.Lock()
	separate := review.GateRound == 0 || len(r.pieces) > 1
	r.mu.Unlock()
	if separate && review.Status == "done" && review.Checks == nil && len(review.fixed()) > 0 {
		if err := r.checkCauses(ctx, p, report); err != nil {
			return session.Result{}, err
		}
	}
	return session.Result{Reason: session.Reported, Report: &session.Report{Status: review.Status, Summary: review.Summary}}, nil
}

func (r *run) checkCauses(ctx context.Context, p *piece, report *pieceReport) error {
	review := report.latest()
	fixed := review.fixed()
	prompt := lang.Say("# 원인 확인\n아래 fixed 번호마다 원인, 영향 범위, 수정과 검증 근거를 대조한다. 해당 원인이 해결됐는지 확인하고 별개의 지적을 추가하지 않는다.\nchecks에 각 number를 한 번씩 적는다. closed가 true면 reason에 해결 근거를, false면 남은 문제나 부족한 근거를 적는다.\n") + jsonText(fixed)
	res, err := r.inspectPiece(ctx, p, report, session.Tools{CauseFindings: fixed}, "checks", prompt)
	if err != nil {
		return err
	}
	if res.Report == nil {
		return lang.Errorf("원인 확인 결과가 없음 (%s)", res.Reason)
	}
	review.Checks = res.Report.Checks
	return r.opts.Store.SavePieceReview(r.task.ID, p.ID, "running", report)
}

func (r *run) saveSubmission(ctx context.Context, p *piece, report *pieceReport) error {
	end, err := r.store.Snapshot(ctx)
	if err != nil {
		return err
	}
	diff, err := r.store.Diff(ctx, p.Start, end, 0)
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
	m := session.Message{From: "harness", Instruction: true, Seq: n, Text: lang.Say("# 지적 (리뷰 %d)\n%s", n, jsonText(rev.Findings))}
	if n > 1 && len(report.Reviews[n-2].Checks) > 0 {
		m.Text += lang.Say("\n\n# 원인 확인\n") + jsonText(report.Reviews[n-2].Checks)
	}
	if rev.ReplaceSession != 0 {
		prior := rev.repeatedParent(report.Reviews[:n-1])
		m.Text += lang.Say("\n\n# 앞 시도 요약\n") + jsonText(report.Reviews[prior].reviewEvidence) + lang.Say("\n바뀐 파일 요약\n") + jsonText(report.Changes)
	} else if rev.TrimSession != 0 {
		m.Text += lang.Say("\n\n# 직전 구현 보고 (참고 자료)\n") + briefExcerpt(report.Summary, 1200) + lang.Say("\n바뀐 파일 요약\n") + jsonText(report.Changes)
	}
	return m
}

func (r *run) pieceSession(id string, report *pieceReport, notice session.Message, s *session.Session) (store.Checkpoint, error) {
	checkpoint, err := r.checkpoint(id, "implementer")
	if err != nil {
		return checkpoint, err
	}
	if rev := report.latest(); rev != nil && checkpoint.ID != 0 && (checkpoint.ID == rev.ReplaceSession || checkpoint.ID == rev.TrimSession) {
		checkpoint = store.Checkpoint{}
	}
	if notice.Text != "" {
		inbox := make(chan []session.Message, 1)
		inbox <- []session.Message{notice}
		s.Inbox = inbox
	}
	return checkpoint, nil
}
