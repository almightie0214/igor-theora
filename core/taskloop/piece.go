package taskloop

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/fileio"
	"math"
	"os"
	"path/filepath"
	"slices"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/store"
)

//go:embed contract.md
var implementerContract string

const acceptanceContract = `완료 기준, 특히 verify가 auto인 기준을 꼼꼼히 읽는다. Task가 완성됐을 때 약속한 일을 실제로 하는지 공개 경계에서 확인하는 인수 테스트만 작성한다. 기능 구현은 다른 조각이 맡는다. 지금 테스트가 실패해도 된다. done을 보고할 때 report의 command에 이 테스트를 돌리는 명령을 적는다.`

type piece struct {
	ID          string              `json:"piece"`
	Round       int                 `json:"round"`
	Description string              `json:"description"`
	Acceptance  bool                `json:"acceptance"`
	Status      string              `json:"status"`
	Start       string              `json:"start_snapshot"`
	Question    string              `json:"question,omitempty"`
	Report      *pieceReport        `json:"report,omitempty"`
	Reviews     []gate.ReviewResult `json:"reviews,omitempty"`
	checkpoint  store.Checkpoint
	prior       pieceReport
	reply       chan string
}
type pieceReport struct {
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

func (r *run) spawn(ctx context.Context, desc string, acceptance bool) toolResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case acceptance && !r.task.needsAcceptance():
		return reject("no auto criterion; spawn a regular piece (일반 조각으로 띄우세요)")
	case acceptance && r.acceptance != nil:
		return reject("acceptance is already pinned")
	case r.task.needsAcceptance() && r.acceptance == nil && (!acceptance || r.activeLocked()):
		return reject("an acceptance piece must run alone until its tests are pinned")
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
	report.Start = p.Start
	result, err := r.workPiece(p, &report)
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

func (r *run) workPiece(p *piece, report *pieceReport) (res session.Result, err error) {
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
		Tools: session.Tools{Executor: w, MCPProgress: r.mcpProgress, Acceptance: p.Acceptance, Harness: []session.HarnessTool{ask}}}
	checkpoint := p.checkpoint
	if checkpoint.Reason == string(session.ContextFull) {
		s.Brief = brief + "\n\n# Handoff\n" + jsonText(report)
	}
	for {
		s.Tools.MCP = r.liveMCP()
		res, err = r.session(r.ctx, p.ID, s, report, checkpoint)
		checkpoint = store.Checkpoint{}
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
	if p.Acceptance && report.Status == "done" {
		pin, err = r.acceptancePin(ctx, report, diff.Changes, command)
		if err != nil {
			return err
		}
	}
	if err := r.opts.Store.FinishPiece(r.task.ID, p.ID, status, end, report, pin); err != nil {
		return err
	}
	if pin != nil {
		r.acceptance = &gate.Acceptance{Command: pin.Command, FileHashes: pin.Hashes}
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
	for _, c := range changes {
		if c.Status != "D" {
			paths = append(paths, c.Path)
		}
	}
	hashes, err := r.store.FileHashes(ctx, report.End, paths)
	if err != nil {
		return nil, err
	}
	if len(hashes) == 0 {
		report.Detail = "추가·수정된 파일이 없어 인수 테스트를 고정하지 않았습니다."
		return nil, nil
	}
	d := r.newDecision("decision", "harness", "인수 테스트 조각 완료", "인수 테스트 고정 "+report.End, "완료 보고의 명령과 끝 스냅샷의 파일 내용을 고정함")
	return &store.Pin{Command: command, Hashes: hashes, Decision: store.Decision(d)}, nil
}

func (r *run) review(ctx context.Context, id, focus string) toolResult {
	r.mu.Lock()
	p := r.findLocked(id)
	if p == nil || p.Report == nil {
		r.mu.Unlock()
		return reject("review requires a finished piece")
	}
	end := p.Report.End
	r.mu.Unlock()
	diff, err := r.store.Diff(ctx, p.Start, end, math.MaxInt)
	if err != nil {
		return output("", err)
	}
	res, err := r.reviewPiece(ctx, p, focus, string(diff.Patch))
	if err != nil {
		return output("", err)
	}
	verdict := gate.ReviewResult{Reason: string(res.Reason)}
	if res.Report != nil {
		verdict.Status, verdict.Reason = res.Report.Status, res.Report.Summary
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	p.Reviews = append(p.Reviews, verdict)
	return output(jsonText(map[string]any{"pass": verdict.Status == "done", "reason": verdict.Reason}), r.saveLocked())
}

func (r *run) reviewPiece(ctx context.Context, p *piece, focus, patch string) (res session.Result, err error) {
	cache, err := os.MkdirTemp(filepath.Dir(r.work), "review-cache-")
	if err != nil {
		return res, err
	}
	defer func() { err = errors.Join(err, fileio.RemoveAll(cache)) }()
	w, err := r.startWorker(ctx, r.work, cache, true)
	if err != nil {
		return res, err
	}
	defer func() { err = errors.Join(err, w.Close()) }()
	s := session.Session{Role: "reviewer", Provider: r.opts.roles.Reviewer, Contract: "읽기 전용으로 조각 결과와 지정된 검토 사항을 확인한다. report에 통과면 done, 미달이면 blocked와 그 근거를 적는다.\n" +
		"하네스는 턴마다 마지막 도구 출력 끝에 사용량 줄(`usage:` 입력 토큰/창 크기, 압축 한도 대비 %, 세션 누적 토큰과 캐시 비중, 경과 시간)을 붙인다.",
		AgentsMD: r.agents, ClaudeMD: r.claude, Brief: r.task.brief() + "\n\n" + p.Description + "\n" + focus + "\n\n# Diff\n" + patch, Tools: session.Tools{Executor: w}}
	return r.readSession(ctx, p.ID, s)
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
