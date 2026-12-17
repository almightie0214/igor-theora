package taskloop

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"slices"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

//go:embed contract.md
var implementerContract string

const acceptanceContract = `완료 기준을 읽고 특히 verify가 auto인 기준을 검증할 인수 테스트만 작성한다. 각 테스트는 사용자가 하는 일 하나 또는 보는 결과 하나를 그 입구(명령, HTTP API, 화면, 파일·프로세스 같은 바깥 결과)에서 확인한다. 완료 기준과 설계가 바꾸는 기존 동작을 찾고, 그 동작을 확인하는 기존 테스트도 고치거나 지운다. 그 파일도 함께 고정된다. 기능 구현은 다른 조각이 맡는다. base에서 각 auto 기준이 기능 부재 때문에 실패해야 한다. done을 보고할 때 report의 command에는 이 조각이 추가·수정한 인수 테스트만 실행하는 명령을 적는다. 테스트 이름이나 파일로 범위를 좁힌다. 선택한 파일에 다른 테스트도 있으면 이름으로 좁힌다. 기존 테스트 묶음 전체를 실행하지 않는다.`

type piece struct {
	ID          string       `json:"piece"`
	Rounds      []int        `json:"rounds"`
	Description string       `json:"description"`
	Acceptance  bool         `json:"acceptance"`
	Status      string       `json:"status"`
	Start       string       `json:"start_snapshot"`
	Question    string       `json:"question,omitempty"`
	Report      *pieceReport `json:"report,omitempty"`
	prior       pieceReport
	reply       chan string
	reviewer    *reviewWorker
}

func (p *piece) addRound(round int) {
	if p.Rounds[len(p.Rounds)-1] != round {
		p.Rounds = append(p.Rounds, round)
	}
}

type acceptanceSubmission struct {
	Command string `json:"command"`
	Summary string `json:"summary"`
}

type pieceReport struct {
	Submitted *acceptanceSubmission `json:"submitted,omitempty"`
	Pinned    *gate.Acceptance      `json:"pinned,omitempty"`
	Reviews   []pieceReview         `json:"reviews,omitempty"`
	Status    string                `json:"status"`
	Start     string                `json:"start_snapshot"`
	End       string                `json:"end_snapshot"`
	Changes   changeSummary         `json:"changes"`
	Commands  []commandFact         `json:"commands"`
	Tokens    int                   `json:"tokens"`
	Summary   string                `json:"summary,omitempty"`
	Detail    string                `json:"detail,omitempty"`
}
type commandFact struct {
	Command string `json:"command"`
	Exit    *int   `json:"exit_code"`
	Stopped string `json:"stopped,omitempty"`
	Error   string `json:"error,omitempty"` // why the worker could not fully report the command
}

func (r *run) findLocked(id string) *piece {
	i := slices.IndexFunc(r.pieces, func(p *piece) bool { return p.ID == id })
	if i < 0 {
		return nil
	}
	return r.pieces[i]
}
func (r *run) activeLocked() bool {
	return slices.ContainsFunc(r.pieces, func(p *piece) bool { return p.Report == nil })
}

func (r *run) mustPinAloneLocked(acceptance bool) bool {
	if acceptance {
		return r.activeLocked()
	}
	return r.task.needsAcceptance() && r.acceptance == nil || slices.ContainsFunc(r.pieces, func(p *piece) bool { return p.Acceptance && p.Report == nil })
}

const unpinnedPiece = "an acceptance piece must run alone to pin its tests"

func (r *run) spawn(ctx context.Context, desc string, acceptance bool) toolResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case acceptance && !r.task.needsAcceptance():
		return reject("no auto criterion; spawn a regular piece (일반 조각으로 띄우세요)")
	case acceptance && r.acceptance != nil:
		return reject("acceptance is already pinned. 고정한 테스트에 맞춰 구현할 일반 조각을 띄우세요.")
	case r.mustPinAloneLocked(acceptance):
		return reject(unpinnedPiece)
	}
	start, err := r.store.Snapshot(ctx)
	if err != nil {
		return output("", err)
	}
	p := &piece{ID: fmt.Sprintf("p%d", len(r.pieces)+1), Rounds: []int{r.round}, Description: desc, Acceptance: acceptance, Status: "running", Start: start}
	if err := r.opts.Store.StartPiece(r.task.ID, p.ID, desc, acceptance, start); err != nil {
		return output("", err)
	}
	r.pieces = append(r.pieces, p)
	if err := r.saveLocked(); err != nil {
		return output("", err)
	}
	r.workers.Go(func() { r.implement(p) })
	return output(p.ID, nil)
}

func (r *run) implement(p *piece) {
	report := p.prior
	report.Reviews = slices.Clone(report.Reviews)
	report.Start = p.Start
	report.Status, report.Summary, report.Detail = "", "", ""
	result, err := r.revisePiece(p, &report)
	// Only a done piece waits for the orchestrator's review; an acceptance piece was reviewed here.
	if err != nil || result.Report == nil || result.Report.Status != "done" || p.Acceptance {
		err = errors.Join(err, r.closeReviewer(p))
	}
	if errors.Is(err, provider.ErrAllBlocked) {
		r.abort(err)
	}
	report.Status = string(result.Reason)
	if result.Report != nil {
		report.Status, report.Summary = result.Report.Status, result.Report.Summary
	}
	if err != nil {
		report.Status, report.Detail = "error", err.Error()
		if result.Reason == session.Canceled || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, provider.ErrAllBlocked) {
			report.Status = "canceled"
		}
	}
	// A canceled call may have written only part of a file.
	if err := r.finishPiece(context.WithoutCancel(r.ctx), p, &report); err != nil {
		r.abort(err)
	}
}

func (r *run) workPiece(p *piece, report *pieceReport, findings []session.Finding, notice session.Message) (res session.Result, err error) {
	contract := implementerContract
	if p.Acceptance {
		contract += "\n\n" + acceptanceContract
	}
	ask := harnessTool("ask", "Ask the orchestrator and wait for an answer.", []string{"question"}, nil, func(ctx context.Context, a toolArgs) toolResult { return r.ask(ctx, p, a.values["question"]) })
	brief := "# Piece " + p.ID + "\n" + p.Description + r.preparation + r.mcpWarnings
	s := session.Session{Role: "implementer", WorkDir: r.work, Provider: r.opts.roles.Implementer, Contract: contract, TaskBrief: r.task.brief(), AgentsMD: r.agents, ClaudeMD: r.claude, Brief: brief,
		Tools: session.Tools{Findings: findings, MCPProgress: r.mcpProgress, Acceptance: p.Acceptance, Harness: []session.HarnessTool{ask}}}
	checkpoint, err := r.pieceSession(p.ID, report, notice, &s)
	if err != nil {
		return res, err
	}
	if checkpoint.Reason == string(session.ContextFull) {
		s.Brief = brief + "\n\n# Handoff\n" + jsonText(report)
	}
	for {
		s.Tools.MCP = r.liveMCP()
		res, err = r.implementerSession(p.ID, s, report, checkpoint)
		checkpoint = store.Checkpoint{}
		s.Inbox = nil
		if err != nil || res.Reason != session.ContextFull {
			return res, err
		}
		end, err := r.store.Snapshot(r.ctx)
		if err != nil {
			return res, err
		}
		diff, err := r.store.Diff(r.ctx, p.Start, end, 0)
		if err != nil {
			return res, err
		}
		report.End, report.Changes = end, summarize(diff.Changes)
		s.Brief = brief + "\n\n# Handoff\n" + jsonText(report)
	}
}

func (r *run) finishPiece(ctx context.Context, p *piece, report *pieceReport) error {
	status := report.Status
	if status != "canceled" {
		report.Submitted = nil
	}
	// Acceptance must pin exactly the tree inspected by the reviewer.
	if !p.Acceptance || status != "done" {
		var err error
		if status == "canceled" {
			report.End, err = r.store.Tip(ctx)
		} else {
			report.End, err = r.store.Snapshot(ctx)
		}
		if err != nil {
			return err
		}
		diff, err := r.store.Diff(ctx, p.Start, report.End, 0)
		if err != nil {
			return err
		}
		report.Changes = summarize(diff.Changes)
		report.Pinned = nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var pin *store.Pin
	if a := report.Pinned; a != nil {
		d := r.newDecision("decision", "harness", "인수 테스트 조각 완료", "인수 테스트 고정 "+report.End, "base 실행 확인과 전체 리뷰를 통과한 명령과 파일을 고정함")
		pin = &store.Pin{Command: a.Command, Hashes: a.FileHashes, Decision: store.Decision(d)}
	}
	if err := r.opts.Store.FinishPiece(r.task.ID, p.ID, status, report.End, report, pin); err != nil {
		return err
	}
	if pin != nil {
		r.acceptance = report.Pinned
		d := gate.Decision(pin.Decision)
		r.decisions = append(r.decisions, d)
		r.notifyDecision(d)
	}
	p.Status, p.Report, p.Question = status, report, ""
	r.publishLocked(p.ID, jsonText(p))
	return r.saveLocked()
}

func (r *run) rollback(ctx context.Context, id string) toolResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.activeLocked() {
		return reject("cannot roll back with active pieces")
	}
	if err := r.store.Restore(ctx, id); err != nil {
		return reject(err.Error())
	}
	current, err := r.store.Snapshot(ctx)
	if err != nil {
		return output("", err)
	}
	r.current = current
	return output(id+" 작업 영역의 .git(외부 git)과 어긋날 수 있습니다.", nil)
}
