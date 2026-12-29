package taskloop

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

var implementerContract = lang.Load("contract.md")

func (r *run) projectChecks() string {
	checks := jsonText(r.definition.Checks)
	if len(checks) > 4096 {
		return lang.Say("\n\n# 프로젝트 검사\n%s에서 변경 경로에 해당하는 기존 검사와 경로 제한이 없는 검사를 확인한다.", gate.Filename)
	}
	return lang.Say("\n\n# 프로젝트 검사 (참고 자료)\n후보 검사 때 하네스가 변경 경로에 해당하는 검사와 paths가 없는 검사를 실행한다.\n%s", checks)
}

type piece struct {
	ID          string       `json:"piece"`
	Rounds      []int        `json:"rounds"`
	Description string       `json:"description"`
	Status      string       `json:"status"`
	Start       string       `json:"start_snapshot"`
	Question    string       `json:"question,omitempty"`
	Report      *pieceReport `json:"report,omitempty"`
	prior       pieceReport
	reply       chan string
	cancel      context.CancelFunc
	stopped     string // why the orchestrator stopped it
}

func (p *piece) addRound(round int) {
	if p.Rounds[len(p.Rounds)-1] != round {
		p.Rounds = append(p.Rounds, round)
	}
}

type pieceReport struct {
	Reviews    []pieceReview `json:"reviews,omitempty"`
	Status     string        `json:"status"`
	Start      string        `json:"start_snapshot"`
	End        string        `json:"end_snapshot"`
	Changes    changeSummary `json:"changes"`
	ReadRanges []sourceRange `json:"read_ranges,omitempty"`
	Commands   []commandFact `json:"commands"`
	Tokens     int           `json:"tokens"`
	LastInput  int           `json:"last_input,omitzero"`
	Summary    string        `json:"summary,omitempty"`
	Detail     string        `json:"detail,omitempty"`
}
type commandFact struct {
	Command string `json:"command"`
	Verify  bool   `json:"verify,omitempty"`
	Dir     string `json:"dir,omitempty"`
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
func (r *run) runningLocked() []string {
	var ids []string
	for _, p := range r.pieces {
		if p.Report == nil {
			ids = append(ids, p.ID)
		}
	}
	return ids
}
func (r *run) activeLocked() bool { return len(r.runningLocked()) > 0 }

func (r *run) spawn(ctx context.Context, desc, reason string) toolResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	start, err := r.store.Snapshot(ctx)
	if err != nil {
		return output("", err)
	}
	p := &piece{ID: fmt.Sprintf("p%d", len(r.pieces)+1), Rounds: []int{r.round}, Description: desc, Status: "running", Start: start}
	var decision *store.Decision
	if reason != "" {
		decision = new(store.Decision(r.newDecision("decision", "orchestrator", lang.Say("%s 작업 범위", p.ID), desc, reason)))
	}
	if err := r.opts.Store.StartPiece(r.task.ID, p.ID, desc, start, decision); err != nil {
		return output("", err)
	}
	if decision != nil {
		d := gate.Decision(*decision)
		r.decisions = append(r.decisions, d)
		r.notifyDecision(d)
	}
	r.pieces = append(r.pieces, p)
	if err := r.saveLocked(); err != nil {
		return output("", err)
	}
	r.startLocked(p)
	return output(p.ID, nil)
}

func (r *run) startLocked(p *piece) {
	ctx, cancel := context.WithCancel(r.ctx)
	p.cancel, p.stopped = cancel, ""
	r.workers.Go(func() {
		defer cancel()
		r.implement(ctx, p)
	})
}

// stopPiece ends a piece at work and gives back what it left. The files it changed stay as they are.
func (r *run) stopPiece(ctx context.Context, id, reason string) toolResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.findLocked(id)
	if p == nil || p.Report != nil {
		return reject(lang.Say("piece is not running"))
	}
	if err := r.decideLocked("decision", "orchestrator", lang.Say("%s 멈춤", p.ID), lang.Say("조각을 멈춤"), reason); err != nil {
		return output("", err)
	}
	p.stopped = reason
	p.cancel()
	for p.Report == nil {
		changed := r.changed
		r.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-changed:
		}
		r.mu.Lock()
		if err := ctx.Err(); err != nil {
			return output("", err)
		}
	}
	// This result says it, and nobody waits for the answer to its question any more.
	r.pending = slices.DeleteFunc(r.pending, func(e pieceEvent) bool { return e.piece == p.ID })
	return output(p.completion(), nil)
}

func (r *run) implement(ctx context.Context, p *piece) {
	report := p.prior
	report.Reviews = slices.Clone(report.Reviews)
	report.Start = p.Start
	report.Status, report.Detail = "", ""
	result, err := r.revisePiece(ctx, p, &report)
	if errors.Is(err, provider.ErrAllBlocked) {
		r.abort(err)
	}
	report.Status, report.Summary = string(result.Reason), ""
	if result.Report != nil {
		report.Status, report.Summary = result.Report.Status, result.Report.Summary
	}
	if err != nil {
		report.Status, report.Detail = "error", err.Error()
		if result.Reason == session.Canceled || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, provider.ErrAllBlocked) {
			report.Status = "canceled"
		}
	}
	if ctx.Err() != nil && r.ctx.Err() == nil && (report.Status == "canceled" || report.Status == "error") {
		r.mu.Lock()
		report.Status, report.Detail = "stopped", p.stopped
		r.mu.Unlock()
		if err != nil && err != context.Canceled {
			report.Detail += "\n" + err.Error()
		}
	}
	// A canceled call may have written only part of a file.
	if err := r.finishPiece(context.WithoutCancel(r.ctx), p, &report); err != nil {
		r.abort(err)
	}
}

func (r *run) workPiece(ctx context.Context, p *piece, report *pieceReport, findings []session.Finding, notice session.Message) (res session.Result, err error) {
	contract := implementerContract.Text() + "\n" + changeRestrictions() + " " + checkConflict() + " " + conflictReview()
	ask := harnessTool("ask", lang.Say("Ask the orchestrator and wait for an answer."), []string{"question"}, nil, func(ctx context.Context, a toolArgs) toolResult { return r.ask(ctx, p, a.values["question"]) })
	brief := lang.Say("# Piece %s", p.ID) + "\n" + p.Description + r.preparation + r.mcpWarnings + r.projectChecks()
	if notice.Text != "" {
		notice.Text += r.sharedEvidence(p.ID)
	} else {
		brief += r.sharedEvidence(p.ID)
	}
	s := session.Session{Role: "implementer", WorkDir: r.work, Provider: r.opts.roles.Implementer, Contract: contract, TaskBrief: r.task.brief(), AgentsMD: r.agents, ClaudeMD: r.claude, Brief: brief,
		Tools: session.Tools{Findings: findings, MCPProgress: r.mcpProgress, Harness: []session.HarnessTool{ask}}}
	checkpoint, err := r.pieceSession(p.ID, report, notice, &s)
	if err != nil {
		return res, err
	}
	if checkpoint.Reason == string(session.ContextFull) {
		s.Brief = brief + lang.Say("\n\n# Handoff\n") + jsonText(report)
	}
	for {
		s.Tools.MCP, s.Tools.CheckMCP = r.liveMCP(), r.checkMCP
		res, err = r.implementerSession(ctx, p.ID, s, report, checkpoint)
		checkpoint = store.Checkpoint{}
		s.Inbox = nil
		if err != nil || res.Reason != session.ContextFull {
			return res, err
		}
		end, err := r.store.Snapshot(ctx)
		if err != nil {
			return res, err
		}
		diff, err := r.store.Diff(ctx, p.Start, end, 0)
		if err != nil {
			return res, err
		}
		report.End, report.Changes = end, summarize(diff.Changes)
		s.Brief = brief + lang.Say("\n\n# Handoff\n") + jsonText(report)
	}
}

func (r *run) finishPiece(ctx context.Context, p *piece, report *pieceReport) error {
	status := report.Status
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
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.opts.Store.FinishPiece(r.task.ID, p.ID, status, report.End, report); err != nil {
		return err
	}
	p.Status, p.Report, p.Question = status, report, ""
	r.publishLocked(p.ID, p.completion())
	return r.saveLocked()
}

func (r *run) rollback(ctx context.Context, id string) toolResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.activeLocked() {
		return reject(lang.Say("cannot roll back with active pieces"))
	}
	if err := r.store.Restore(ctx, id); err != nil {
		return reject(err.Error())
	}
	current, err := r.store.Snapshot(ctx)
	if err != nil {
		return output("", err)
	}
	r.current = current
	return output(lang.Say("%s 작업 영역의 .git(외부 git)과 어긋날 수 있습니다.", id), nil)
}
