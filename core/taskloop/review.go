package taskloop

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/session"
)

// A gate round identifies the verdict whose finding numbers were assigned.
type pieceReview struct {
	reviewEvidence
	Preflight      bool   `json:"preflight,omitzero"`
	GateRound      int    `json:"gate_round,omitzero"`
	ReplaceSession int64  `json:"replace_session,omitzero"`
	Status         string `json:"status,omitempty"`
	Summary        string `json:"summary,omitempty"`
	Command        string `json:"command,omitempty"`
}

type reviewEvidence struct {
	Findings     []session.Finding     `json:"findings"`
	Dispositions []session.Disposition `json:"dispositions,omitempty"`
	Checks       []session.CauseCheck  `json:"checks,omitempty"`
}

func (report *pieceReport) latest() *pieceReview {
	if len(report.Reviews) == 0 {
		return nil
	}
	return &report.Reviews[len(report.Reviews)-1]
}

// A passing review does not generate another completion for wait.
func (report *pieceReport) generation() int {
	for i, rev := range slices.Backward(report.Reviews) {
		if len(rev.Findings) > 0 {
			return i + 1
		}
	}
	return 0
}

func (r *run) review(ctx context.Context, id, focus string) toolResult {
	r.mu.Lock()
	p := r.findLocked(id)
	if p != nil && p.Acceptance {
		r.mu.Unlock()
		return reject(acceptanceReviewOwned)
	}
	if p == nil || p.Report == nil {
		r.mu.Unlock()
		return reject("review requires a finished piece")
	}
	if r.mustPinAloneLocked(p.Acceptance) {
		r.mu.Unlock()
		return reject(unpinnedPiece)
	}
	report := p.Report
	r.mu.Unlock()
	res, err := r.pieceReviewer(ctx, p, report, focus)
	if err != nil {
		return output("", err)
	}
	if res.Report == nil {
		return reject("reviewer returned no findings report: " + string(res.Reason))
	}
	r.mu.Lock()
	result := r.applyReviewLocked(p, pieceReview{reviewEvidence: reviewEvidence{Findings: res.Report.Findings}})
	r.mu.Unlock()
	if len(res.Report.Findings) == 0 {
		result.err = errors.Join(result.err, r.closeReviewer(p))
	}
	return result
}

const acceptanceReviewOwned = "인수 조각의 실행 확인과 리뷰는 하네스가 맡습니다. wait로 결과를 받고, 고정 뒤에는 구현을 맡은 일반 조각에 수정을 배정하세요."

func (r *run) pieceReviewer(ctx context.Context, p *piece, report *pieceReport, focus string) (session.Result, error) {
	var previous []session.Finding
	if rev := report.latest(); rev != nil {
		previous = rev.Findings
	}
	turn := "findings"
	if !p.Acceptance {
		turn = fmt.Sprintf("findings/%x", sha256.Sum256([]byte(focus)))
	}
	return r.inspectPiece(ctx, p, report, session.Tools{PieceReview: true, Review: true, Findings: previous}, turn, "지정된 검토 사항을 확인하고 findings로 보고한다.\n"+focus)
}

const pieceReviewContract = `이 조각의 읽기 전용 리뷰어다. 앞선 지적과 판단 근거를 이어서 사용한다. 설계서가 있으면 각 항목과 조각의 diff를 대조한다.
하네스 메시지가 요청한 차례에 맞춰 report를 부른다. 전체 리뷰에서는 findings를, 원인 확인에서는 지정된 fixed 지적마다 원인과 검색·수정 범위를 확인해 checks를 보고한다.` + "\n" + gate.FindingContract

func (r *run) inspectPiece(ctx context.Context, p *piece, report *pieceReport, tools session.Tools, kind, prompt string) (res session.Result, err error) {
	diff, err := r.store.Diff(ctx, p.Start, report.End, math.MaxInt)
	if err != nil {
		return res, err
	}
	contract := pieceReviewContract
	if p.Acceptance {
		contract += "\n" + acceptanceReviewContract
	}
	if len(report.Reviews) > 0 {
		prompt += "\n\n# 이전 지적과 처리 보고\n" + jsonText(report.Reviews)
	}
	turn := fmt.Sprintf("%s/%d", kind, len(report.Reviews))
	if tools.CauseFindings == nil {
		turn += "/" + report.End
	}
	tools.OpenExecutor = func() (session.Executor, error) {
		w, err := r.reviewWorker(p)
		if err != nil {
			return nil, fmt.Errorf("조각 검토 샌드박스 시작 실패: %w", err)
		}
		return w, nil
	}
	s := session.Session{Role: "reviewer", Provider: r.opts.roles.Reviewer, Contract: contract,
		TaskBrief: r.task.brief(), AgentsMD: r.agents, ClaudeMD: r.claude, Brief: "# Piece " + p.ID + "\n" + p.Description,
		ReviewTurn:   turn,
		ReviewPrompt: prompt + "\n\n# Diff\n" + string(diff.Patch), Tools: tools}
	return r.readSession(ctx, p.ID, s)
}

// reviewWorker returns the read-only session a piece's reviews share. It reads
// the live work folder, so each review sees the implementer's latest files.
// It lives until the piece's review passes or the piece stops (closeReviewer),
// and at the latest until the run ends.
func (r *run) reviewWorker(p *piece) (Worker, error) {
	if p.reviewer != nil {
		return p.reviewer, nil
	}
	cache, err := os.MkdirTemp(filepath.Dir(r.work), "review-cache-")
	if err != nil {
		return nil, err
	}
	w, err := r.startWorker(r.ctx, r.work, cache, true)
	if err != nil {
		return nil, errors.Join(err, fileio.RemoveAll(cache))
	}
	p.reviewer = &reviewWorker{Worker: w, cache: cache}
	return p.reviewer, nil
}

type reviewWorker struct {
	Worker
	cache string
}

func (r *run) closeReviewer(p *piece) error {
	w := p.reviewer
	if w == nil {
		return nil
	}
	p.reviewer = nil
	return errors.Join(w.Close(), fileio.RemoveAll(w.cache))
}

func (r *run) applyReviewLocked(p *piece, rev pieceReview) toolResult {
	if len(rev.Findings) > 0 && r.mustPinAloneLocked(false) {
		return reject(unpinnedPiece)
	}
	report := *p.Report
	if err := r.appendReview(p, &report, rev); err != nil {
		return output("", err)
	}
	status := p.Status
	if len(rev.Findings) > 0 {
		status = "running"
	}
	if err := r.opts.Store.SavePieceReview(r.task.ID, p.ID, status, &report); err != nil {
		return output("", err)
	}
	p.Status = status
	p.Report = &report
	if len(rev.Findings) > 0 {
		p.addRound(r.round)
		p.Report, p.prior = nil, report
		r.pending = slices.DeleteFunc(r.pending, func(e pieceEvent) bool { return e.piece == p.ID })
		r.workers.Go(func() { r.implement(p) })
	}
	return output(jsonText(map[string]any{"piece": p.ID, "status": status, "pass": len(rev.Findings) == 0, "review": len(report.Reviews), "findings": rev.Findings}), r.saveLocked())
}

func (r *run) appendReview(p *piece, report *pieceReport, rev pieceReview) error {
	if rev.repeatedParent(report.Reviews) >= 0 {
		last, err := r.opts.Store.LastSession(r.task.ID, p.ID, "implementer")
		if err != nil {
			return err
		}
		rev.ReplaceSession = last.ID
	}
	report.Reviews = append(slices.Clip(report.Reviews), rev)
	return nil
}

// Two successive unsuccessful fixes form three linked reviews. After a
// replacement, count the next two attempts starting in the new session.
func (review pieceReview) repeatedParent(history []pieceReview) int {
	start := 0
	for i, rev := range slices.Backward(history) {
		if rev.ReplaceSession != 0 {
			start = i
			break
		}
	}
	for _, f := range review.Findings {
		i, parent := review.parent(history[start:], f)
		if i < 0 {
			continue
		}
		if j, _ := history[start+i].parent(history[start:start+i], parent); j >= 0 {
			return start + i
		}
	}
	return -1
}

// Piece reviewers cite the preceding piece review. A final reviewer cites the
// preceding gate verdict, even if a local review took place between gates.
func (review pieceReview) parent(history []pieceReview, f session.Finding) (int, session.Finding) {
	for i, old := range slices.Backward(history) {
		if review.GateRound != 0 && (old.GateRound == 0 || old.GateRound != review.GateRound-1) {
			continue
		}
		for _, prior := range old.Findings {
			if f.FailureKey != "" && f.FailureKey == prior.FailureKey || f.FailureKey == "" && f.Reraises == prior.Number {
				return i, prior
			}
		}
		if review.GateRound == 0 {
			break
		}
	}
	return -1, session.Finding{}
}

func (r *run) fix(id string, numbers []int) toolResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.findLocked(id)
	if p != nil && p.Acceptance {
		return reject(acceptanceReviewOwned)
	}
	if p == nil || p.Report == nil {
		return reject("fix requires a finished piece")
	}
	if len(r.verdicts) == 0 {
		return reject("select finding numbers from the latest gate verdict")
	}
	v := r.verdicts[len(r.verdicts)-1]
	assigned := map[int]bool{}
	for _, piece := range r.pieces {
		report := piece.Report
		if report == nil {
			report = &piece.prior
		}
		for _, review := range report.Reviews {
			if review.GateRound == v.Round {
				for _, f := range review.Findings {
					assigned[f.Number] = true
				}
			}
		}
	}
	rev := pieceReview{GateRound: v.Round}
	for _, n := range numbers {
		i := slices.IndexFunc(v.Findings, func(f session.Finding) bool { return f.Number == n })
		if i < 0 || assigned[n] {
			return reject(fmt.Sprintf("unknown or already assigned gate finding %d", n))
		}
		assigned[n] = true
		rev.Findings = append(rev.Findings, v.Findings[i])
	}
	return r.applyReviewLocked(p, rev)
}
