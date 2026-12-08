package taskloop

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/store"
)

//go:embed contract.md
var implementerContract string

const acceptanceContract = `완료 기준을 읽고 특히 verify가 auto인 기준을 검증할 인수 테스트만 작성한다. 각 테스트는 사용자가 하는 일 하나 또는 보는 결과 하나를 그 입구(명령, HTTP API, 화면, 파일·프로세스 같은 바깥 결과)에서 확인한다. 기능 구현은 다른 조각이 맡으므로 지금 테스트가 실패해도 된다. done을 보고할 때 report의 command에는 이 조각이 추가·수정한 인수 테스트만 실행하는 명령을 적는다. 테스트 이름이나 파일로 범위를 좁힌다. 선택한 파일에 다른 테스트도 있으면 이름으로 좁힌다. 기존 테스트 묶음 전체를 실행하지 않는다.`

type piece struct {
	ID          string       `json:"piece"`
	Round       int          `json:"round"`
	Description string       `json:"description"`
	Acceptance  bool         `json:"acceptance"`
	Status      string       `json:"status"`
	Start       string       `json:"start_snapshot"`
	Question    string       `json:"question,omitempty"`
	Report      *pieceReport `json:"report,omitempty"`
	prior       pieceReport
	reply       chan string
}
type pieceReport struct {
	Reviews  []pieceReview `json:"reviews,omitempty"`
	Status   string        `json:"status"`
	Start    string        `json:"start_snapshot"`
	End      string        `json:"end_snapshot"`
	Changes  changeSummary `json:"changes"`
	Commands []commandFact `json:"commands"`
	Tokens   int           `json:"tokens"`
	Summary  string        `json:"summary,omitempty"`
	Detail   string        `json:"detail,omitempty"`
}
type commandFact struct {
	Command string `json:"command"`
	Exit    *int   `json:"exit_code"`
	Stopped string `json:"stopped,omitempty"`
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
		return reject("acceptance is already pinned")
	case r.mustPinAloneLocked(acceptance):
		return reject(unpinnedPiece)
	}
	start, err := r.store.Snapshot(ctx)
	if err != nil {
		return output("", err)
	}
	p := &piece{ID: fmt.Sprintf("p%d", len(r.pieces)+1), Round: r.round, Description: desc, Acceptance: acceptance, Status: "running", Start: start}
	if err := r.opts.Store.StartPiece(r.task.ID, p.Round, p.ID, desc, acceptance, start); err != nil {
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
	if errors.Is(err, provider.ErrAllBlocked) {
		r.abort(err)
	}
	report.Status = string(result.Reason)
	var command string
	if result.Report != nil {
		report.Status, report.Summary, command = result.Report.Status, result.Report.Summary, result.Report.Command
	}
	if err != nil {
		report.Status, report.Detail = "error", err.Error()
		if result.Reason == session.Canceled || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, provider.ErrAllBlocked) {
			report.Status = "canceled"
		}
	}
	// A canceled call may have written only part of a file.
	if err := r.finishPiece(context.WithoutCancel(r.ctx), p, &report, command); err != nil {
		r.abort(err)
	}
}

func (r *run) workPiece(p *piece, report *pieceReport, findings []session.Finding, notice session.Message) (res session.Result, err error) {
	w, err := r.startWorker(r.ctx, r.work, r.cache, false)
	if err != nil {
		return res, err
	}
	defer func() { err = errors.Join(err, w.Close()) }()
	contract := implementerContract
	if p.Acceptance {
		contract += "\n\n" + acceptanceContract
	}
	ask := harnessTool("ask", "Ask the orchestrator and wait for an answer.", []string{"question"}, nil, func(ctx context.Context, a toolArgs) toolResult { return r.ask(ctx, p, a.values["question"]) })
	brief := r.task.brief() + "\n\n# Piece " + p.ID + "\n" + p.Description + r.mcpWarnings
	s := session.Session{Role: "implementer", Provider: r.opts.roles.Implementer, Contract: contract, AgentsMD: r.agents, ClaudeMD: r.claude, Brief: brief,
		Tools: session.Tools{Executor: w, Findings: findings, MCPProgress: r.mcpProgress, Acceptance: p.Acceptance, Harness: []session.HarnessTool{ask}}}
	checkpoint, err := r.pieceSession(p.ID, report, notice, &s)
	if err != nil {
		return res, err
	}
	if checkpoint.Reason == string(session.ContextFull) {
		s.Brief = brief + "\n\n# Handoff\n" + jsonText(report)
	}
	for {
		s.Tools.MCP = r.liveMCP()
		res, err = r.session(r.ctx, p.ID, s, report, checkpoint)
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

func (r *run) finishPiece(ctx context.Context, p *piece, report *pieceReport, command string) error {
	status := report.Status

	var end string
	var err error
	if status == "canceled" {
		end, err = r.store.Tip(ctx)
	} else {
		end, err = r.store.Snapshot(ctx)
	}
	if err != nil {
		return err
	}
	diff, err := r.store.Diff(ctx, p.Start, end, 0)
	if err != nil {
		return err
	}
	report.End, report.Changes = end, summarize(diff.Changes)
	r.mu.Lock()
	defer r.mu.Unlock()
	var pin *store.Pin
	if p.Acceptance && status == "done" {
		pin, err = r.acceptancePin(ctx, report, diff.Changes, command)
		if err != nil {
			return err
		}
	}
	if err := r.opts.Store.FinishPiece(r.task.ID, p.ID, status, end, report, pin); err != nil {
		return err
	}
	if pin != nil {
		r.acceptance = nil
		if !pin.Remove {
			r.acceptance = &gate.Acceptance{Command: pin.Command, FileHashes: pin.Hashes}
		}
		d := gate.Decision(pin.Decision)
		r.decisions = append(r.decisions, d)
		r.notifyDecision(d)
	}
	p.Status, p.Report, p.Question = status, report, ""
	r.publishLocked(p.ID, jsonText(p))
	return r.saveLocked()
}

func (r *run) acceptancePin(ctx context.Context, report *pieceReport, changes []snapshot.Change, command string) (*store.Pin, error) {
	var paths []string
	if rev := report.latest(); rev != nil && rev.PinStart != "" {
		revision, err := r.store.Diff(ctx, rev.PinStart, report.End, 0)
		if err != nil {
			return nil, err
		}
		changes = revision.Changes
	}
	if r.acceptance != nil {
		paths = slices.AppendSeq(paths, maps.Keys(r.acceptance.FileHashes))
	}
	for _, c := range changes {
		if c.Status != "D" {
			paths = append(paths, c.Path)
		}
	}
	hashes, err := r.store.FileHashes(ctx, report.End, paths)
	if err != nil {
		return nil, err
	}
	choice, reason := "인수 테스트 고정 ", "완료 보고의 명령과 끝 스냅샷의 파일 내용을 고정함"
	switch {
	case len(hashes) == 0 && r.acceptance == nil:
		report.Detail = "추가·수정된 파일이 없어 인수 테스트를 고정하지 않았습니다."
		return nil, nil
	case len(hashes) == 0:
		choice, reason = "인수 테스트 고정 해제 ", "다시 완료한 조각에 고정할 인수 테스트 파일이 남지 않음"
		report.Detail = reason
	case r.acceptance != nil:
		choice, reason = "인수 테스트 재고정 ", "지적 처리 후 다시 완료한 인수 테스트의 실행 명령과 끝 스냅샷의 파일 해시를 갱신함"
	}
	d := r.newDecision("decision", "harness", "인수 테스트 조각 완료", choice+report.End, reason)
	return &store.Pin{Remove: len(hashes) == 0, Command: command, Hashes: hashes, Decision: store.Decision(d)}, nil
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
